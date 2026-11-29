package runner

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"coco-launcher/internal/config"
	"coco-launcher/internal/sandbox"
)

const maxLogLines = 1500

// Runner manages running game processes, captures live logs, and tracks session duration.
type Runner struct {
	mu       sync.Mutex
	running  map[string]*activeProcess
	logs     map[string][]string
	onChange func()
	onExit   func(gameID string, elapsedSeconds int64)
}

type activeProcess struct {
	cmd       *exec.Cmd
	pgid      int
	startedAt time.Time
	isGame    bool
	stopping  bool
}

// New creates a Runner.
// onChange is invoked from background goroutines whenever process state or logs update.
// onExit is invoked when a main game session finishes, reporting elapsed seconds.
func New(onChange func(), onExit func(gameID string, elapsedSeconds int64)) *Runner {
	return &Runner{
		running:  make(map[string]*activeProcess),
		logs:     make(map[string][]string),
		onChange: onChange,
		onExit:   onExit,
	}
}

// IsRunning reports whether a game (or its auxiliary tool) is currently running.
func (r *Runner) IsRunning(gameID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.running[gameID]
	return ok
}

// SessionElapsed returns how long the current session has been running, or 0 if idle.
func (r *Runner) SessionElapsed(gameID string) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	proc, ok := r.running[gameID]
	if !ok || !proc.isGame {
		return 0
	}
	return time.Since(proc.startedAt)
}

// Logs returns a snapshot copy of the captured log lines for gameID.
func (r *Runner) Logs(gameID string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	src := r.logs[gameID]
	out := make([]string, len(src))
	copy(out, src)
	return out
}

// ClearLogs removes captured logs for gameID.
func (r *Runner) ClearLogs(gameID string) {
	r.mu.Lock()
	delete(r.logs, gameID)
	r.mu.Unlock()
	r.notify()
}

// Launch starts the game (or auxiliary command if targetArgs is non-empty) asynchronously.
func (r *Runner) Launch(game config.Game, targetArgs ...string) error {
	r.mu.Lock()
	if _, busy := r.running[game.ID]; busy {
		r.mu.Unlock()
		return fmt.Errorf("game %q is already running", game.Name)
	}
	r.mu.Unlock()

	ctx, err := sandbox.ResolveHostContext(sandbox.HostContext{})
	if err != nil {
		return err
	}
	if err := sandbox.PrepareHostDirs(game, ctx); err != nil {
		return err
	}
	spec, err := sandbox.BuildCommand(game, ctx, targetArgs...)
	if err != nil {
		return err
	}

	cmd := exec.Command(spec.Binary, spec.Args...)
	if spec.WorkDir != "" {
		cmd.Dir = spec.WorkDir
	}
	if len(spec.Env) > 0 {
		cmd.Env = append(os.Environ(), spec.Env...)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("create stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("create stderr pipe: %w", err)
	}

	r.appendLog(game.ID, fmt.Sprintf("[%s] $ %s", time.Now().Format("15:04:05"), sandbox.FormatShellCommand(spec)))

	if err := cmd.Start(); err != nil {
		r.appendLog(game.ID, fmt.Sprintf("[error] failed to start: %v", err))
		return fmt.Errorf("start %s: %w", spec.Binary, err)
	}

	startedAt := time.Now()
	isGame := len(targetArgs) == 0
	proc := &activeProcess{
		cmd:       cmd,
		pgid:      cmd.Process.Pid,
		startedAt: startedAt,
		isGame:    isGame,
	}
	r.mu.Lock()
	r.running[game.ID] = proc
	r.mu.Unlock()
	r.notify()

	var wg sync.WaitGroup
	wg.Add(2)
	go r.streamPipe(game.ID, stdout, &wg)
	go r.streamPipe(game.ID, stderr, &wg)

	go func() {
		wg.Wait()
		waitErr := cmd.Wait()
		elapsed := int64(time.Since(startedAt).Seconds())

		r.mu.Lock()
		delete(r.running, game.ID)
		r.mu.Unlock()

		if waitErr != nil {
			r.appendLog(game.ID, fmt.Sprintf("[%s] exited with error: %v", time.Now().Format("15:04:05"), waitErr))
		} else {
			r.appendLog(game.ID, fmt.Sprintf("[%s] process exited cleanly (0)", time.Now().Format("15:04:05")))
		}
		if isGame && r.onExit != nil {
			r.onExit(game.ID, elapsed)
		}
	}()

	return nil
}

// Stop terminates a running game's process group (SIGTERM, escalating to SIGKILL after 3s).
func (r *Runner) Stop(gameID string) error {
	r.mu.Lock()
	proc, ok := r.running[gameID]
	if !ok {
		r.mu.Unlock()
		return fmt.Errorf("process is not running")
	}
	if proc.stopping {
		r.mu.Unlock()
		return nil
	}
	proc.stopping = true
	pgid := proc.pgid
	r.mu.Unlock()

	r.appendLog(gameID, fmt.Sprintf("[%s] sending SIGTERM to process group %d...", time.Now().Format("15:04:05"), pgid))
	if err := syscall.Kill(-pgid, syscall.SIGTERM); err != nil {
		return fmt.Errorf("kill process group: %w", err)
	}

	go func() {
		time.Sleep(3 * time.Second)
		if r.IsRunning(gameID) {
			r.appendLog(gameID, fmt.Sprintf("[%s] process still alive, sending SIGKILL...", time.Now().Format("15:04:05")))
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
	}()
	return nil
}

// RunForeground executes a game synchronously in the foreground, returning exit code and elapsed seconds.
// Used by the `coco-launcher run` CLI command and exported .desktop shortcuts.
func RunForeground(game config.Game) (int, int64, error) {
	ctx, err := sandbox.ResolveHostContext(sandbox.HostContext{})
	if err != nil {
		return 1, 0, err
	}
	if err := sandbox.PrepareHostDirs(game, ctx); err != nil {
		return 1, 0, err
	}
	spec, err := sandbox.BuildCommand(game, ctx)
	if err != nil {
		return 1, 0, err
	}

	cmd := exec.Command(spec.Binary, spec.Args...)
	if spec.WorkDir != "" {
		cmd.Dir = spec.WorkDir
	}
	if len(spec.Env) > 0 {
		cmd.Env = append(os.Environ(), spec.Env...)
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	startedAt := time.Now()
	err = cmd.Run()
	elapsed := int64(time.Since(startedAt).Seconds())
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return exitErr.ExitCode(), elapsed, err
		}
		return 1, elapsed, err
	}
	return 0, elapsed, nil
}

func (r *Runner) streamPipe(gameID string, pipe io.Reader, wg *sync.WaitGroup) {
	defer wg.Done()
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line != "" {
			r.appendLog(gameID, line)
		}
	}
}

func (r *Runner) appendLog(gameID, line string) {
	r.mu.Lock()
	lines := append(r.logs[gameID], line)
	if len(lines) > maxLogLines {
		lines = append([]string(nil), lines[len(lines)-maxLogLines:]...)
	}
	r.logs[gameID] = lines
	r.mu.Unlock()
	r.notify()
}

func (r *Runner) notify() {
	if r.onChange != nil {
		r.onChange()
	}
}

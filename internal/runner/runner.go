package runner

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"coco-launcher/internal/applog"
	"coco-launcher/internal/config"
	"coco-launcher/internal/sandbox"
)

const (
	maxLogLines = 1500
	maxLogBytes = 1024 * 1024
	drainGrace  = 300 * time.Millisecond
)

// Runner manages running game processes, captures live logs, and tracks session duration.
type Runner struct {
	mu       sync.Mutex
	running  map[string]*activeProcess
	starting map[string]bool
	logs     map[string][]string
	logBytes map[string]int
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
		starting: make(map[string]bool),
		logs:     make(map[string][]string),
		logBytes: make(map[string]int),
		onChange: onChange,
		onExit:   onExit,
	}
}

// IsRunning reports whether a game (or its auxiliary tool) is currently running.
func (r *Runner) IsRunning(gameID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.running[gameID]
	return ok || r.starting[gameID]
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
	delete(r.logBytes, gameID)
	r.mu.Unlock()
	r.notify()
}

// Launch starts the game (or auxiliary command if targetArgs is non-empty) asynchronously.
func (r *Runner) Launch(game config.Game, targetArgs ...string) error {
	r.mu.Lock()
	if _, busy := r.running[game.ID]; busy || r.starting[game.ID] {
		r.mu.Unlock()
		return fmt.Errorf("game %q is already running", game.Name)
	}
	r.starting[game.ID] = true
	r.mu.Unlock()

	clearStarting := true
	defer func() {
		if clearStarting {
			r.mu.Lock()
			delete(r.starting, game.ID)
			r.mu.Unlock()
		}
	}()

	ctx, err := sandbox.ResolveHostContext(sandbox.HostContext{})
	if err != nil {
		return err
	}
	target := game.SandboxTarget()
	if err := sandbox.PrepareHostDirs(target, ctx); err != nil {
		return err
	}
	spec, err := sandbox.BuildCommand(target, ctx, targetArgs...)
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

	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("create stdout pipe: %w", err)
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return fmt.Errorf("create stderr pipe: %w", err)
	}
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW

	r.appendLog(game.ID, fmt.Sprintf("[%s] $ %s", time.Now().Format("15:04:05"), sandbox.FormatShellCommand(spec)))

	if err := cmd.Start(); err != nil {
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		_ = stderrR.Close()
		_ = stderrW.Close()
		r.appendLog(game.ID, fmt.Sprintf("[error] failed to start: %v", err))
		return fmt.Errorf("start %s: %w", spec.Binary, err)
	}
	_ = stdoutW.Close()
	_ = stderrW.Close()

	startedAt := time.Now()
	isGame := len(targetArgs) == 0
	proc := &activeProcess{
		cmd:       cmd,
		pgid:      cmd.Process.Pid,
		startedAt: startedAt,
		isGame:    isGame,
	}
	r.mu.Lock()
	delete(r.starting, game.ID)
	r.running[game.ID] = proc
	clearStarting = false
	r.mu.Unlock()
	r.notify()

	var wg sync.WaitGroup
	var pipesClosing atomic.Bool
	wg.Add(2)
	go r.streamPipe(game.ID, stdoutR, &pipesClosing, &wg)
	go r.streamPipe(game.ID, stderrR, &pipesClosing, &wg)

	go func() {
		waitErr := cmd.Wait()
		elapsed := int64(time.Since(startedAt).Seconds())

		r.mu.Lock()
		stopping := proc.stopping
		if !stopping && r.running[game.ID] == proc {
			delete(r.running, game.ID)
		}
		r.mu.Unlock()
		if !stopping {
			r.notify()
		} else {
			// Wait for the whole process group to exit (allowing Stop's 3s SIGKILL escalation
			// to fire if a child ignored SIGTERM) before clearing the running state.
			waitForProcessGroupExit(proc.pgid, 5*time.Second)
			r.mu.Lock()
			if r.running[game.ID] == proc {
				delete(r.running, game.ID)
			}
			r.mu.Unlock()
			r.notify()
		}

		drainDone := make(chan struct{})
		go func() {
			wg.Wait()
			close(drainDone)
		}()
		select {
		case <-drainDone:
		case <-time.After(drainGrace):
			pipesClosing.Store(true)
			_ = stdoutR.Close()
			_ = stderrR.Close()
			<-drainDone
		}
		_ = stdoutR.Close()
		_ = stderrR.Close()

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
		r.mu.Lock()
		stillSame := r.running[gameID] == proc
		r.mu.Unlock()
		if stillSame {
			r.appendLog(gameID, fmt.Sprintf("[%s] process still alive, sending SIGKILL...", time.Now().Format("15:04:05")))
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
	}()
	return nil
}

func (r *Runner) streamPipe(gameID string, pipe io.Reader, closing *atomic.Bool, wg *sync.WaitGroup) {
	defer wg.Done()
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line != "" {
			r.appendLog(gameID, line)
		}
	}
	if err := scanner.Err(); err != nil && !closing.Load() {
		r.appendLog(gameID, fmt.Sprintf("[warn] log stream interrupted: %v", err))
		_, _ = io.Copy(io.Discard, pipe)
	}
}

func (r *Runner) appendLog(gameID, line string) {
	r.mu.Lock()
	lines := append(r.logs[gameID], line)
	totalBytes := r.logBytes[gameID] + len(line)
	drop := 0
	for len(lines)-drop > maxLogLines || (len(lines)-drop > 1 && totalBytes > maxLogBytes) {
		totalBytes -= len(lines[drop])
		drop++
	}
	if drop > 0 {
		lines = append([]string(nil), lines[drop:]...)
	}
	r.logs[gameID] = lines
	r.logBytes[gameID] = totalBytes
	r.mu.Unlock()
	applog.Line("runner:"+gameID, line)
	r.notify()
}

func (r *Runner) notify() {
	if r.onChange != nil {
		r.onChange()
	}
}

func waitForProcessGroupExit(pgid int, maxWait time.Duration) {
	deadline := time.Now().Add(maxWait)
	for {
		err := syscall.Kill(-pgid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		if err != nil && !errors.Is(err, syscall.EPERM) {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"coco-launcher/internal/mangohud"
)

// Target describes the game launch parameters consumed by the sandbox command builder.
type Target struct {
	ExePath       string
	Args          string
	LaunchOptions string
	WorkDir       string
	GameID        string
	ProtonPath    string
	PrefixPath    string
	MangoHud      mangohud.Config
	Sandbox       Config
}

// HostContext supplies host environment paths used when building launch commands.
type HostContext struct {
	Home           string
	XDGDataHome    string
	XDGCacheHome   string
	CocoCacheDir   string
	XDGRuntimeDir  string
	WaylandDisplay string
	XAuthority     string
	BwrapBin       string
	UmuBin         string
	MangoHudBin    string
}

// CommandSpec describes the final command ready to be passed to os/exec.
type CommandSpec struct {
	Binary  string
	Args    []string
	Env     []string
	WorkDir string
}

type envPair struct {
	Key   string
	Value string
}

// ResolveHostContext populates empty fields from the current process environment.
func ResolveHostContext(ctx HostContext) (HostContext, error) {
	if ctx.Home == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ctx, fmt.Errorf("resolve home directory: %w", err)
		}
		ctx.Home = home
	}
	if ctx.XDGDataHome == "" {
		if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
			ctx.XDGDataHome = xdg
		} else {
			ctx.XDGDataHome = filepath.Join(ctx.Home, ".local", "share")
		}
	}
	if ctx.XDGCacheHome == "" {
		if xdg := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); xdg != "" {
			ctx.XDGCacheHome = xdg
		} else {
			ctx.XDGCacheHome = filepath.Join(ctx.Home, ".cache")
		}
	}
	if ctx.CocoCacheDir == "" && ctx.Home != "" {
		ctx.CocoCacheDir = filepath.Join(ctx.Home, ".coco-launcher", "cache")
	}
	if ctx.XDGRuntimeDir == "" {
		ctx.XDGRuntimeDir = strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR"))
	}
	if ctx.WaylandDisplay == "" {
		ctx.WaylandDisplay = strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY"))
	}
	if ctx.XAuthority == "" {
		ctx.XAuthority = strings.TrimSpace(os.Getenv("XAUTHORITY"))
	}
	if ctx.BwrapBin == "" {
		ctx.BwrapBin = "bwrap"
	}
	if ctx.UmuBin == "" {
		ctx.UmuBin = "umu-run"
	}
	if ctx.MangoHudBin == "" {
		ctx.MangoHudBin = "mangohud"
	}
	return ctx, nil
}

// BuildCommand builds either a sandboxed or direct umu-run command, applying LaunchOptions and Sandbox.ExtraArgs.
func BuildCommand(game Target, ctx HostContext, targetArgs ...string) (CommandSpec, error) {
	ctx, err := ResolveHostContext(ctx)
	if err != nil {
		return CommandSpec{}, err
	}

	if strings.TrimSpace(game.ProtonPath) == "" {
		return CommandSpec{}, fmt.Errorf("proton path is required")
	}
	if strings.TrimSpace(game.PrefixPath) == "" {
		return CommandSpec{}, fmt.Errorf("prefix path is required")
	}

	launchOpts, err := parseLaunchOptions(game.LaunchOptions)
	if err != nil {
		return CommandSpec{}, fmt.Errorf("启动选项格式错误: %w", err)
	}
	isAux := len(targetArgs) > 0

	var runArgs []string
	if isAux {
		runArgs = append(runArgs, targetArgs...)
	} else {
		if strings.TrimSpace(game.ExePath) == "" {
			return CommandSpec{}, fmt.Errorf("executable path is required")
		}
		runArgs = append(runArgs, game.ExePath)
		extra, err := SplitArgs(game.Args)
		if err != nil {
			return CommandSpec{}, fmt.Errorf("游戏参数格式错误: %w", err)
		}
		if len(extra) > 0 {
			runArgs = append(runArgs, extra...)
		}
		if len(launchOpts.TrailingArg) > 0 {
			runArgs = append(runArgs, launchOpts.TrailingArg...)
		}
	}

	workDir := EffectiveWorkDir(game)
	envPairs := buildEnvPairs(game, isAux, launchOpts.Envs)

	var innerBin string
	var innerArgs []string
	var hostEnv []string

	if !game.Sandbox.Enabled {
		for _, kv := range envPairs {
			hostEnv = append(hostEnv, kv.Key+"="+kv.Value)
		}
		if !isAux && game.MangoHud.Enabled {
			innerBin = ctx.MangoHudBin
			innerArgs = append([]string{ctx.UmuBin}, runArgs...)
		} else {
			innerBin = ctx.UmuBin
			innerArgs = runArgs
		}
	} else {
		if err := validateSandboxGameMount(EffectiveGameMountDir(game), ctx.Home); err != nil {
			return CommandSpec{}, err
		}
		extraBwrap, err := SplitArgs(game.Sandbox.ExtraArgs)
		if err != nil {
			return CommandSpec{}, fmt.Errorf("额外沙盒参数格式错误: %w", err)
		}
		innerBin = ctx.BwrapBin
		innerArgs = buildSandboxBwrapArgs(game, ctx, isAux, workDir, envPairs, extraBwrap, runArgs)
	}

	if !isAux && len(launchOpts.WrapperCmd) > 0 {
		wrappedArgs := make([]string, 0, len(launchOpts.WrapperCmd)+len(innerArgs))
		wrappedArgs = append(wrappedArgs, launchOpts.WrapperCmd[1:]...)
		wrappedArgs = append(wrappedArgs, innerBin)
		wrappedArgs = append(wrappedArgs, innerArgs...)
		innerBin = launchOpts.WrapperCmd[0]
		innerArgs = wrappedArgs
	}

	return CommandSpec{
		Binary:  innerBin,
		Args:    innerArgs,
		Env:     hostEnv,
		WorkDir: workDir,
	}, nil
}

// EffectiveGameMountDir returns the directory mounted RW for the game.
func EffectiveGameMountDir(game Target) string {
	if d := strings.TrimSpace(game.Sandbox.GameDir); d != "" {
		return filepath.Clean(d)
	}
	if exe := strings.TrimSpace(game.ExePath); exe != "" {
		return filepath.Dir(exe)
	}
	return ""
}

func validateSandboxGameMount(mountDir, home string) error {
	if mountDir == "" {
		return nil
	}
	resolvedMount, err := resolveMountCheckPath(mountDir)
	if err != nil {
		return fmt.Errorf("无法校验沙盒游戏挂载目录 %q: %w", mountDir, err)
	}
	if resolvedMount == string(filepath.Separator) {
		return fmt.Errorf("沙盒游戏挂载目录不能为根目录 %q，请选择专用游戏子目录", mountDir)
	}
	if strings.TrimSpace(home) != "" {
		resolvedHome, err := resolveMountCheckPath(home)
		if err != nil {
			return fmt.Errorf("无法解析用户主目录 %q 以校验沙盒挂载: %w", home, err)
		}
		rel, err := filepath.Rel(resolvedMount, resolvedHome)
		if err != nil {
			return fmt.Errorf("无法校验沙盒游戏挂载目录 %q 与主目录的关系: %w", mountDir, err)
		}
		if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("沙盒游戏挂载目录 %q 会读写暴露整个主目录，请选择专用游戏子目录", mountDir)
		}
	}
	return nil
}

func resolveMountCheckPath(p string) (string, error) {
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) {
		return "", fmt.Errorf("必须为绝对路径")
	}
	real, err := filepath.EvalSymlinks(clean)
	if err == nil {
		return real, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	cur := clean
	var tail []string
	for {
		parent := filepath.Dir(cur)
		tail = append(tail, filepath.Base(cur))
		if parent == cur {
			return clean, nil
		}
		real, err := filepath.EvalSymlinks(parent)
		if err == nil {
			parts := make([]string, 0, len(tail)+1)
			parts = append(parts, real)
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Join(parts...), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		cur = parent
	}
}

// EffectiveWorkDir returns the working directory for launching the game.
func EffectiveWorkDir(game Target) string {
	if d := strings.TrimSpace(game.WorkDir); d != "" {
		return filepath.Clean(d)
	}
	if exe := strings.TrimSpace(game.ExePath); exe != "" {
		return filepath.Dir(exe)
	}
	return ""
}

// WorkDirOutsideGameMount reports whether an explicit WorkDir falls outside
// EffectiveGameMountDir while sandboxing is enabled.
func WorkDirOutsideGameMount(game Target) bool {
	if !game.Sandbox.Enabled {
		return false
	}
	rawWorkDir := strings.TrimSpace(game.WorkDir)
	if rawWorkDir == "" {
		return false
	}
	mountDir := EffectiveGameMountDir(game)
	if mountDir == "" {
		return false
	}
	workDir := filepath.Clean(rawWorkDir)
	rel, err := filepath.Rel(mountDir, workDir)
	if err != nil {
		return true
	}
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func buildEnvPairs(game Target, isAux bool, launchEnvs []envPair) []envPair {
	pairs := []envPair{
		{Key: "WINEPREFIX", Value: game.PrefixPath},
		{Key: "PROTONPATH", Value: game.ProtonPath},
	}
	if gid := strings.TrimSpace(game.GameID); gid != "" {
		pairs = append(pairs, envPair{Key: "GAMEID", Value: gid})
	}
	if !isAux {
		if mhCfg := game.MangoHud.BuildEnvConfig(); mhCfg != "" {
			pairs = append(pairs, envPair{Key: "MANGOHUD_CONFIG", Value: mhCfg})
		}
	}
	pairs = append(pairs, launchEnvs...)
	return pairs
}

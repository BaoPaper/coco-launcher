package sandbox

import (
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

	launchOpts := parseLaunchOptions(game.LaunchOptions)
	isAux := len(targetArgs) > 0

	var runArgs []string
	if isAux {
		runArgs = append(runArgs, targetArgs...)
	} else {
		if strings.TrimSpace(game.ExePath) == "" {
			return CommandSpec{}, fmt.Errorf("executable path is required")
		}
		runArgs = append(runArgs, game.ExePath)
		if extra := SplitArgs(game.Args); len(extra) > 0 {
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
		innerBin = ctx.BwrapBin
		innerArgs = buildSandboxBwrapArgs(game, ctx, isAux, workDir, envPairs, runArgs)
	}

	if !isAux && len(launchOpts.WrapperCmd) > 0 {
		wrappedArgs := make([]string, 0, len(launchOpts.WrapperCmd)+len(innerArgs))
		wrappedArgs = append(wrappedArgs, launchOpts.WrapperCmd[1:]...)
		wrappedArgs = append(wrappedArgs, innerBin)
		wrappedArgs = append(wrappedArgs, innerArgs...)
		return CommandSpec{
			Binary:  launchOpts.WrapperCmd[0],
			Args:    wrappedArgs,
			Env:     hostEnv,
			WorkDir: workDir,
		}, nil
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

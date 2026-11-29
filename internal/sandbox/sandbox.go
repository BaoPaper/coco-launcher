package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"coco-launcher/internal/config"
)

// HostContext supplies host environment paths used when building bwrap arguments.
// Leaving fields empty resolves them from the current OS environment.
type HostContext struct {
	Home        string
	XDGDataHome string
	BwrapBin    string
	UmuBin      string
	MangoHudBin string
}

// CommandSpec describes the final command ready to be passed to os/exec.
type CommandSpec struct {
	Binary  string
	Args    []string
	Env     []string // Extra/override environment variables in KEY=VALUE form
	WorkDir string
}

type envPair struct {
	Key   string
	Value string
}

type parsedLaunchOptions struct {
	Envs        []envPair
	WrapperCmd  []string
	TrailingArg []string
}

// ResolveHostContext populates empty fields from the process environment.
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

// BuildCommand builds either a bubblewrap-wrapped umu-run command or a direct umu-run command,
// applying custom LaunchOptions (KEY=VAL env vars, wrapper %command%, trailing args) and BwrapArgs.
// targetArgs overrides the game's executable and args when non-empty (e.g. ["winecfg"]).
func BuildCommand(game config.Game, ctx HostContext, targetArgs ...string) (CommandSpec, error) {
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
		var args []string
		args = append(args, "--dev-bind", "/", "/")

		if game.Sandbox.IsolateHome && ctx.Home != "" {
			args = append(args, "--tmpfs", ctx.Home)
			for _, sub := range []string{"Desktop", "Documents", "Downloads", "Music", "Pictures", "Videos"} {
				args = append(args, "--dir", filepath.Join(ctx.Home, sub))
			}
		}
		if game.Sandbox.DisableNetwork {
			args = append(args, "--unshare-net")
		}

		gameMountDir := EffectiveGameMountDir(game)
		if gameMountDir != "" {
			args = append(args, "--bind", gameMountDir, gameMountDir)
		}
		args = append(args, "--bind", game.PrefixPath, game.PrefixPath)
		args = append(args, "--ro-bind", game.ProtonPath, game.ProtonPath)

		umuDataDir := filepath.Join(ctx.XDGDataHome, "umu")
		args = append(args, "--bind-try", umuDataDir, umuDataDir)

		if ctx.Home != "" {
			xauth := filepath.Join(ctx.Home, ".Xauthority")
			nixProfile := filepath.Join(ctx.Home, ".nix-profile")
			hmNixProfile := filepath.Join(ctx.Home, ".local", "state", "nix", "profile")
			args = append(args,
				"--ro-bind-try", xauth, xauth,
				"--ro-bind-try", nixProfile, nixProfile,
				"--ro-bind-try", hmNixProfile, hmNixProfile,
			)
			if game.Sandbox.IsolateHome && game.MangoHud.Enabled {
				mangoHudCfg := filepath.Join(ctx.Home, ".config", "MangoHud")
				args = append(args, "--ro-bind-try", mangoHudCfg, mangoHudCfg)
			}
		}

		if extraBwrap := SplitArgs(game.BwrapArgs); len(extraBwrap) > 0 {
			args = append(args, extraBwrap...)
		}

		if workDir != "" {
			args = append(args, "--chdir", workDir)
		}

		for _, kv := range envPairs {
			args = append(args, "--setenv", kv.Key, kv.Value)
		}

		if !isAux && game.MangoHud.Enabled {
			args = append(args, ctx.MangoHudBin)
		}
		args = append(args, ctx.UmuBin)
		args = append(args, runArgs...)

		innerBin = ctx.BwrapBin
		innerArgs = args
	}

	if !isAux && len(launchOpts.WrapperCmd) > 0 {
		wrappedArgs := make([]string, 0, len(launchOpts.WrapperCmd)-1+1+len(innerArgs))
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

// ParseLaunchOptions splits Steam/Faugus-style launch options into env assignments,
// wrapper command tokens (before %command%), and trailing game args (after %command%).
func parseLaunchOptions(raw string) parsedLaunchOptions {
	tokens := SplitArgs(raw)
	if len(tokens) == 0 {
		return parsedLaunchOptions{}
	}

	cmdIdx := -1
	for i, tok := range tokens {
		if tok == "%command%" {
			cmdIdx = i
			break
		}
	}

	var pre, post []string
	if cmdIdx >= 0 {
		pre = tokens[:cmdIdx]
		post = tokens[cmdIdx+1:]
	} else {
		pre = tokens
	}

	var res parsedLaunchOptions
	parsingEnvs := true
	for _, tok := range pre {
		if parsingEnvs {
			if k, v, ok := splitEnvAssign(tok); ok {
				res.Envs = append(res.Envs, envPair{Key: k, Value: v})
				continue
			}
			parsingEnvs = false
		}
		if cmdIdx < 0 && strings.HasPrefix(tok, "-") && len(res.WrapperCmd) == 0 {
			// Without %command%, flag tokens are treated as trailing game arguments.
			res.TrailingArg = append(res.TrailingArg, tok)
			continue
		}
		res.WrapperCmd = append(res.WrapperCmd, tok)
	}
	res.TrailingArg = append(res.TrailingArg, post...)
	return res
}

func splitEnvAssign(tok string) (key, val string, ok bool) {
	eq := strings.IndexByte(tok, '=')
	if eq <= 0 {
		return "", "", false
	}
	k := tok[:eq]
	for i := 0; i < len(k); i++ {
		c := k[i]
		valid := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_' || (i > 0 && c >= '0' && c <= '9')
		if !valid {
			return "", "", false
		}
	}
	return k, tok[eq+1:], true
}

// PrepareHostDirs ensures writable host directories required before bwrap mounts exist.
func PrepareHostDirs(game config.Game, ctx HostContext) error {
	ctx, err := ResolveHostContext(ctx)
	if err != nil {
		return err
	}
	if prefix := strings.TrimSpace(game.PrefixPath); prefix != "" {
		if err := os.MkdirAll(prefix, 0o755); err != nil {
			return fmt.Errorf("create prefix dir %s: %w", prefix, err)
		}
		if err := EnsurePrefixUserDirs(prefix); err != nil {
			return err
		}
	}
	if ctx.XDGDataHome != "" {
		umuDir := filepath.Join(ctx.XDGDataHome, "umu")
		if err := os.MkdirAll(umuDir, 0o755); err != nil {
			return fmt.Errorf("create umu data dir %s: %w", umuDir, err)
		}
	}
	return nil
}

// EnsurePrefixUserDirs pre-creates standard Windows user profile directories
// (notably AppData/LocalLow, which Unity games require and Wine/Proton may
// omit during fresh prefix initialization inside an isolated $HOME).
// Existing directories or symlinks are never overwritten.
func EnsurePrefixUserDirs(prefixPath string) error {
	usersDir := filepath.Join(prefixPath, "drive_c", "users")
	var profileDirs []string
	if entries, err := os.ReadDir(usersDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.EqualFold(e.Name(), "Public") {
				continue
			}
			profileDirs = append(profileDirs, filepath.Join(usersDir, e.Name()))
		}
	}
	if len(profileDirs) == 0 {
		profileDirs = []string{filepath.Join(usersDir, "steamuser")}
	}

	subdirs := []string{
		filepath.Join("AppData", "Local"),
		filepath.Join("AppData", "LocalLow"),
		filepath.Join("AppData", "Roaming"),
		"Contacts",
		"Desktop",
		"Documents",
		"Downloads",
		"Favorites",
		"Links",
		"Music",
		"Pictures",
		"Saved Games",
		"Searches",
		"Videos",
	}

	for _, profile := range profileDirs {
		for _, sub := range subdirs {
			target := filepath.Join(profile, sub)
			if _, err := os.Lstat(target); err == nil {
				continue
			}
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("create prefix user dir %s: %w", target, err)
			}
		}
	}
	return nil
}

// EffectiveGameMountDir returns the directory mounted RW for the game.
func EffectiveGameMountDir(game config.Game) string {
	if d := strings.TrimSpace(game.Sandbox.GameDir); d != "" {
		return filepath.Clean(d)
	}
	if exe := strings.TrimSpace(game.ExePath); exe != "" {
		return filepath.Dir(exe)
	}
	return ""
}

// EffectiveWorkDir returns the working directory for launching the game.
func EffectiveWorkDir(game config.Game) string {
	if d := strings.TrimSpace(game.WorkDir); d != "" {
		return filepath.Clean(d)
	}
	if exe := strings.TrimSpace(game.ExePath); exe != "" {
		return filepath.Dir(exe)
	}
	return ""
}

func buildEnvPairs(game config.Game, isAux bool, launchEnvs []envPair) []envPair {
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

// FormatShellCommand renders a CommandSpec as a copyable POSIX shell command.
func FormatShellCommand(spec CommandSpec) string {
	var parts []string
	for _, kv := range spec.Env {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			parts = append(parts, kv[:idx]+"="+ShellQuote(kv[idx+1:]))
		}
	}
	parts = append(parts, ShellQuote(spec.Binary))
	for _, a := range spec.Args {
		parts = append(parts, ShellQuote(a))
	}
	return strings.Join(parts, " ")
}

// ShellQuote quotes s for safe POSIX shell copy-paste if it contains special characters.
func ShellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '/' || c == '.' || c == '_' || c == '-' || c == ':' || c == '=' || c == ',') {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// SplitArgs parses a shell-style argument string supporting single/double quotes and backslash escapes.
func SplitArgs(raw string) []string {
	var args []string
	var cur strings.Builder
	inToken := false
	inSingle := false
	inDouble := false
	escaped := false

	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if escaped {
			cur.WriteByte(c)
			escaped = false
			inToken = true
			continue
		}
		if inSingle {
			if c == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(c)
			}
			inToken = true
			continue
		}
		if inDouble {
			switch c {
			case '"':
				inDouble = false
			case '\\':
				escaped = true
			default:
				cur.WriteByte(c)
			}
			inToken = true
			continue
		}
		switch c {
		case ' ', '\t', '\n', '\r':
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		case '\'':
			inSingle = true
			inToken = true
		case '"':
			inDouble = true
			inToken = true
		case '\\':
			escaped = true
			inToken = true
		default:
			cur.WriteByte(c)
			inToken = true
		}
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args
}

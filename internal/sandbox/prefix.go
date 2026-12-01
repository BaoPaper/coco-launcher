package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PrepareHostDirs ensures writable host directories required before bwrap mounts exist.
func PrepareHostDirs(game Target, ctx HostContext) error {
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
	if ctx.CocoCacheDir != "" {
		if err := os.MkdirAll(ctx.CocoCacheDir, 0o755); err != nil {
			return fmt.Errorf("create cache dir %s: %w", ctx.CocoCacheDir, err)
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
func EnsurePrefixUserDirs(prefixPath string) error {
	usersDir := filepath.Join(prefixPath, "drive_c", "users")
	var profileDirs []string
	entries, err := os.ReadDir(usersDir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read prefix users dir %s: %w", usersDir, err)
		}
	} else {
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

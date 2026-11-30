package proton

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Installation describes a discovered local Proton directory.
type Installation struct {
	Name string
	Path string
}

// DefaultManagedDir returns Coco's managed Proton installation directory (~/.coco-launcher/proton).
func DefaultManagedDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".coco-launcher", "proton")
}

// DefaultSearchDirs returns Coco's managed directory and standard Linux compatibility tool directories.
func DefaultSearchDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	var dirs []string
	if managed := DefaultManagedDir(); managed != "" {
		dirs = append(dirs, managed)
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		dirs = append(dirs, filepath.Join(xdg, "Steam", "compatibilitytools.d"))
	}
	dirs = append(dirs,
		filepath.Join(home, ".local", "share", "Steam", "compatibilitytools.d"),
		filepath.Join(home, ".steam", "root", "compatibilitytools.d"),
		filepath.Join(home, ".steam", "steam", "compatibilitytools.d"),
	)
	return dedupePaths(dirs)
}

// AllSearchDirs combines default search directories and user-configured extra directories.
func AllSearchDirs(extraDirs ...string) []string {
	searchDirs := append(DefaultSearchDirs(), extraDirs...)
	return dedupePaths(searchDirs)
}

// IsManagedPath reports whether targetDir is a direct child inside managedDir.
func IsManagedPath(managedDir, targetDir string) bool {
	m := strings.TrimSpace(managedDir)
	t := strings.TrimSpace(targetDir)
	if m == "" || t == "" {
		return false
	}
	cleanM := filepath.Clean(m)
	cleanT := filepath.Clean(t)
	rel, err := filepath.Rel(cleanM, cleanT)
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !strings.ContainsRune(rel, filepath.Separator)
}

// Discover scans default and extra search directories for valid Proton builds.
// Each directory may be either a container of Proton folders or a Proton folder itself.
func Discover(extraDirs ...string) []Installation {
	searchDirs := AllSearchDirs(extraDirs...)

	seen := make(map[string]struct{})
	var out []Installation
	tryAdd := func(name, path string) bool {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			resolved = path
		}
		if _, ok := seen[resolved]; ok {
			return true
		}
		if Validate(path) == nil {
			seen[resolved] = struct{}{}
			out = append(out, Installation{
				Name: name,
				Path: path,
			})
			return true
		}
		return false
	}

	for _, dir := range searchDirs {
		if tryAdd(filepath.Base(dir), dir) {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			tryAdd(entry.Name(), filepath.Join(dir, entry.Name()))
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// Validate verifies that dir points to a Proton installation containing a proton script.
func Validate(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return fmt.Errorf("proton path is empty")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("stat proton dir: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("proton path %q is not a directory", dir)
	}
	protonScript := filepath.Join(dir, "proton")
	sInfo, err := os.Stat(protonScript)
	if err != nil || sInfo.IsDir() {
		return fmt.Errorf("missing 'proton' executable in %q", dir)
	}
	return nil
}

func dedupePaths(paths []string) []string {
	seen := make(map[string]struct{}, len(paths))
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		if _, ok := seen[clean]; ok {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out
}

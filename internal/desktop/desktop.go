package desktop

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"coco-launcher/internal/config"
)

// RenderDesktopEntry generates the XDG .desktop file content for a game.
func RenderDesktopEntry(game config.Game, launcherBin string) string {
	if strings.TrimSpace(launcherBin) == "" {
		launcherBin = "coco-launcher"
	}
	execLine := fmt.Sprintf("%s run %s", quoteExecArg(launcherBin), quoteExecArg(game.ID))
	comment := fmt.Sprintf("Launch %s via Coco", game.Name)
	if game.Sandbox.Enabled {
		comment += " (bubblewrap sandbox)"
	}

	iconVal := "applications-games"
	if p := strings.TrimSpace(game.IconPath); p != "" {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			iconVal = p
		}
	}

	var b strings.Builder
	b.WriteString("[Desktop Entry]\n")
	b.WriteString("Type=Application\n")
	b.WriteString("Version=1.0\n")
	fmt.Fprintf(&b, "Name=%s\n", sanitizeDesktopValue(game.Name))
	fmt.Fprintf(&b, "Comment=%s\n", sanitizeDesktopValue(comment))
	fmt.Fprintf(&b, "Exec=%s\n", execLine)
	fmt.Fprintf(&b, "Icon=%s\n", sanitizeDesktopValue(iconVal))
	b.WriteString("Categories=Game;\n")
	b.WriteString("Terminal=false\n")
	b.WriteString("StartupNotify=true\n")
	return b.String()
}

// DefaultApplicationsDir returns ~/.local/share/applications (or $XDG_DATA_HOME/applications).
func DefaultApplicationsDir() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "applications"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".local", "share", "applications"), nil
}

// DefaultFileName returns the desktop entry filename for a game.
func DefaultFileName(game config.Game) string {
	slug := config.Slugify(game.ID)
	if slug == "" {
		slug = config.Slugify(game.Name)
	}
	if slug == "" {
		slug = "game"
	}
	return "coco-launcher-" + slug + ".desktop"
}

// ExportToApplications writes the .desktop file into ~/.local/share/applications
// and refreshes the desktop database best-effort.
func ExportToApplications(game config.Game, launcherBin string) (string, error) {
	dir, err := DefaultApplicationsDir()
	if err != nil {
		return "", err
	}
	target := filepath.Join(dir, DefaultFileName(game))
	if err := ExportToFile(game, launcherBin, target); err != nil {
		return "", err
	}
	if updater, err := exec.LookPath("update-desktop-database"); err == nil {
		_ = exec.Command(updater, dir).Run()
	}
	return target, nil
}

// ExportToFile writes the .desktop entry to an explicit destination path.
func ExportToFile(game config.Game, launcherBin, destPath string) error {
	if strings.TrimSpace(game.ID) == "" {
		return fmt.Errorf("game ID is required")
	}
	if strings.TrimSpace(game.Name) == "" {
		return fmt.Errorf("game name is required")
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return fmt.Errorf("create destination directory: %w", err)
	}
	content := RenderDesktopEntry(game, launcherBin)
	if err := os.WriteFile(destPath, []byte(content), 0o755); err != nil {
		return fmt.Errorf("write desktop file %s: %w", destPath, err)
	}
	return nil
}

// ResolveLauncherBinary returns the current executable path, falling back to "coco-launcher".
func ResolveLauncherBinary() string {
	if exe, err := os.Executable(); err == nil && exe != "" {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
			return resolved
		}
		return exe
	}
	return "coco-launcher"
}

func sanitizeDesktopValue(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func quoteExecArg(s string) string {
	if s == "" {
		return `""`
	}
	needsQuote := strings.ContainsAny(s, " \t\n\"'\\><~|&;$*?()`")
	if !needsQuote {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '"' || c == '`' || c == '$' || c == '\\' {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	b.WriteByte('"')
	return b.String()
}

package config

import (
	"path/filepath"
	"testing"
)

func TestDefaultPathsCentralizedUnderHomeCocoLauncher(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "custom-xdg-config"))

	dir, err := DefaultDir()
	if err != nil {
		t.Fatalf("DefaultDir() error = %v", err)
	}
	wantDir := filepath.Join(home, ".coco-launcher")
	if dir != wantDir {
		t.Fatalf("DefaultDir() = %q, want %q", dir, wantDir)
	}

	prefixRoot := DefaultPrefixRoot()
	wantPrefixRoot := filepath.Join(home, ".coco-launcher", "prefixes")
	if prefixRoot != wantPrefixRoot {
		t.Fatalf("DefaultPrefixRoot() = %q, want %q", prefixRoot, wantPrefixRoot)
	}

	cfg := DefaultAppConfig()
	if cfg.DefaultPrefixDir != wantPrefixRoot {
		t.Fatalf("DefaultAppConfig().DefaultPrefixDir = %q, want %q", cfg.DefaultPrefixDir, wantPrefixRoot)
	}
}

func TestDefaultGamePrefix(t *testing.T) {
	root := "/home/test/.coco-launcher/prefixes"
	tests := []struct {
		name string
		want string
	}{
		{name: "Elden Ring", want: filepath.Join(root, "elden-ring")},
		{name: "原神", want: filepath.Join(root, "原神")},
		{name: "", want: filepath.Join(root, "未命名游戏")},
		{name: "!!!", want: filepath.Join(root, "game")},
	}
	for _, tc := range tests {
		if got := DefaultGamePrefix(root, tc.name); got != tc.want {
			t.Errorf("DefaultGamePrefix(%q, %q) = %q, want %q", root, tc.name, got, tc.want)
		}
	}
	if got := DefaultGamePrefix("", "Elden Ring"); got != "" {
		t.Errorf("DefaultGamePrefix(\"\", ...) = %q, want empty", got)
	}
}

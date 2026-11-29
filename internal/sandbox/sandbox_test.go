package sandbox

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"coco-launcher/internal/config"
)

func TestBuildCommandMangoHud(t *testing.T) {
	baseGame := config.Game{
		ID:         "test",
		Name:       "Test Game",
		ExePath:    "/games/test/game.exe",
		ProtonPath: "/proton/GE-Proton",
		PrefixPath: "/home/user/.coco-launcher/prefixes/test",
		MangoHud:   true,
		Sandbox: config.SandboxConfig{
			Enabled:     true,
			IsolateHome: true,
		},
	}
	ctx := HostContext{
		Home:        "/home/user",
		XDGDataHome: "/home/user/.local/share",
		BwrapBin:    "bwrap",
		UmuBin:      "umu-run",
		MangoHudBin: "mangohud",
	}

	t.Run("sandbox enabled wraps umu-run with mangohud and mounts MangoHud config", func(t *testing.T) {
		spec, err := BuildCommand(baseGame, ctx)
		if err != nil {
			t.Fatalf("BuildCommand() error = %v", err)
		}
		if spec.Binary != "bwrap" {
			t.Fatalf("Binary = %q, want bwrap", spec.Binary)
		}
		mangoCfg := filepath.Join(ctx.Home, ".config", "MangoHud")
		if !containsSubslice(spec.Args, []string{"--ro-bind-try", mangoCfg, mangoCfg}) {
			t.Fatalf("expected --ro-bind-try for MangoHud config in args: %v", spec.Args)
		}
		if !containsSubslice(spec.Args, []string{"mangohud", "umu-run", baseGame.ExePath}) {
			t.Fatalf("expected [mangohud umu-run exe] in args: %v", spec.Args)
		}
	})

	t.Run("auxiliary targetArgs skips mangohud", func(t *testing.T) {
		spec, err := BuildCommand(baseGame, ctx, "winecfg")
		if err != nil {
			t.Fatalf("BuildCommand() error = %v", err)
		}
		if slices.Contains(spec.Args, "mangohud") {
			t.Fatalf("did not expect mangohud for winecfg: %v", spec.Args)
		}
		if !containsSubslice(spec.Args, []string{"umu-run", "winecfg"}) {
			t.Fatalf("expected [umu-run winecfg] in args: %v", spec.Args)
		}
	})

	t.Run("sandbox disabled uses mangohud as binary wrapping umu-run", func(t *testing.T) {
		g := baseGame
		g.Sandbox.Enabled = false
		spec, err := BuildCommand(g, ctx)
		if err != nil {
			t.Fatalf("BuildCommand() error = %v", err)
		}
		if spec.Binary != "mangohud" {
			t.Fatalf("Binary = %q, want mangohud", spec.Binary)
		}
		wantArgs := []string{"umu-run", baseGame.ExePath}
		if !reflect.DeepEqual(spec.Args, wantArgs) {
			t.Fatalf("Args = %v, want %v", spec.Args, wantArgs)
		}
	})

	t.Run("mangohud disabled omits mangohud", func(t *testing.T) {
		g := baseGame
		g.MangoHud = false
		spec, err := BuildCommand(g, ctx)
		if err != nil {
			t.Fatalf("BuildCommand() error = %v", err)
		}
		if slices.Contains(spec.Args, "mangohud") {
			t.Fatalf("did not expect mangohud when disabled: %v", spec.Args)
		}
	})
}

func containsSubslice(haystack, needle []string) bool {
	if len(needle) == 0 {
		return true
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if reflect.DeepEqual(haystack[i:i+len(needle)], needle) {
			return true
		}
	}
	return false
}

package app

import (
	"path/filepath"
	"testing"

	"coco-launcher/internal/config"
)

func TestAddGamePrefixFollowsNameUnlessManuallyEdited(t *testing.T) {
	storeDir := t.TempDir()
	prefixRoot := filepath.Join(storeDir, "prefixes")
	store, err := config.NewStore(storeDir)
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}
	cfg := config.AppConfig{DefaultPrefixDir: prefixRoot}
	s := New(store, cfg, nil)

	s.openAddGame()
	if !s.draftPrefixAuto {
		t.Fatalf("expected draftPrefixAuto=true on openAddGame")
	}
	if want := filepath.Join(prefixRoot, "新游戏"); s.draft.PrefixPath != want {
		t.Fatalf("initial PrefixPath = %q, want %q", s.draft.PrefixPath, want)
	}

	s.draft.Name = "Black Myth Wukong"
	s.syncDraftPrefixFromName()
	if want := filepath.Join(prefixRoot, "black-myth-wukong"); s.draft.PrefixPath != want {
		t.Fatalf("synced PrefixPath = %q, want %q", s.draft.PrefixPath, want)
	}

	// Simulate manual override of PrefixPath.
	manualPrefix := "/mnt/ssd/prefixes/custom-wukong"
	s.draft.PrefixPath = manualPrefix
	s.draftPrefixAuto = false

	s.draft.Name = "Another Name"
	s.syncDraftPrefixFromName()
	if s.draft.PrefixPath != manualPrefix {
		t.Fatalf("manual PrefixPath overwritten to %q, want %q", s.draft.PrefixPath, manualPrefix)
	}

	// Editing an existing game must never auto-rewrite its prefix.
	existing := config.Game{
		ID:         "existing",
		Name:       "Existing",
		PrefixPath: "/custom/existing-prefix",
	}
	s.openEditGame(&existing)
	if s.draftPrefixAuto {
		t.Fatalf("expected draftPrefixAuto=false on openEditGame")
	}
	s.draft.Name = "Renamed Existing"
	s.syncDraftPrefixFromName()
	if s.draft.PrefixPath != existing.PrefixPath {
		t.Fatalf("existing PrefixPath changed to %q, want %q", s.draft.PrefixPath, existing.PrefixPath)
	}
}

func TestSaveDraftGameRequiresExePath(t *testing.T) {
	storeDir := t.TempDir()
	store, err := config.NewStore(storeDir)
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}
	s := New(store, config.AppConfig{DefaultPrefixDir: filepath.Join(storeDir, "prefixes")}, nil)

	s.openAddGame()
	s.draft.Name = "NoExeGame"
	s.draft.ExePath = "   "
	s.saveDraftGame()

	if !s.editOpen {
		t.Fatalf("expected modal to remain open when ExePath is empty")
	}
	if len(s.games) != 0 {
		t.Fatalf("expected 0 saved games when ExePath is empty, got %d", len(s.games))
	}
	if !s.pendingToastErr {
		t.Fatalf("expected error toast when ExePath is empty")
	}

	s.draft.ExePath = "/games/demo/DemoGame.exe"
	s.saveDraftGame()
	if s.editOpen {
		t.Fatalf("expected modal to close after valid save")
	}
	if len(s.games) != 1 {
		t.Fatalf("expected 1 saved game, got %d", len(s.games))
	}
}

func TestIconDestPathUsesExeName(t *testing.T) {
	iconsDir := "/home/user/.coco-launcher/icons"
	if got := iconDestPath(iconsDir, "/games/MyGame/Binaries/GameLauncher.exe"); got != filepath.Join(iconsDir, "GameLauncher.png") {
		t.Fatalf("iconDestPath() = %q, want %q", got, filepath.Join(iconsDir, "GameLauncher.png"))
	}
	if got := iconDestPath(iconsDir, ""); got != filepath.Join(iconsDir, "icon.png") {
		t.Fatalf("iconDestPath(\"\") = %q, want %q", got, filepath.Join(iconsDir, "icon.png"))
	}
}

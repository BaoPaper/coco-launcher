package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"coco-launcher/internal/mangohud"
	"coco-launcher/internal/sandbox"
)

// Game represents a configured game entry.
type Game struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	ExePath         string          `json:"exe_path"`
	IconPath        string          `json:"icon_path,omitempty"`
	Args            string          `json:"args,omitempty"`
	LaunchOptions   string          `json:"launch_options,omitempty"`
	WorkDir         string          `json:"work_dir,omitempty"`
	GameID          string          `json:"game_id,omitempty"`
	ProtonPath      string          `json:"proton_path"`
	PrefixPath      string          `json:"prefix_path"`
	MangoHud        mangohud.Config `json:"mangohud"`
	Sandbox         sandbox.Config  `json:"sandbox"`
	PlayTimeSeconds int64           `json:"play_time_seconds,omitempty"`
	LastPlayedAt    time.Time       `json:"last_played_at,omitempty"`
}

// SandboxTarget converts the game entry into the parameter struct expected by package sandbox.
func (g Game) SandboxTarget() sandbox.Target {
	return sandbox.Target{
		ExePath:       g.ExePath,
		Args:          g.Args,
		LaunchOptions: g.LaunchOptions,
		WorkDir:       g.WorkDir,
		GameID:        g.GameID,
		ProtonPath:    g.ProtonPath,
		PrefixPath:    g.PrefixPath,
		MangoHud:      g.MangoHud,
		Sandbox:       g.Sandbox,
	}
}

// AppConfig holds global launcher preferences.
type AppConfig struct {
	DefaultProtonPath string         `json:"default_proton_path,omitempty"`
	DefaultPrefixDir  string         `json:"default_prefix_dir"`
	ProtonSearchDirs  []string       `json:"proton_search_dirs,omitempty"`
	AutoUpdateProton  bool           `json:"auto_update_proton"`
	DefaultSandbox    sandbox.Config `json:"default_sandbox"`
}

// Store manages persisted application settings and game entries.
type Store struct {
	Dir string
}

// DefaultDir returns the application data directory for coco-launcher (~/.coco-launcher).
func DefaultDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, ".coco-launcher"), nil
}

// DefaultPrefixRoot returns the default parent directory for new Wine prefixes (~/.coco-launcher/prefixes).
func DefaultPrefixRoot() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".coco-launcher", "prefixes")
}

// DefaultGamePrefix returns the default Wine prefix path for a game name under prefixRoot.
func DefaultGamePrefix(prefixRoot, name string) string {
	root := strings.TrimSpace(prefixRoot)
	if root == "" {
		return ""
	}
	sub := Slugify(name)
	if sub == "" {
		if strings.TrimSpace(name) == "" {
			sub = Slugify("未命名游戏")
		} else {
			sub = "game"
		}
	}
	return filepath.Join(root, sub)
}

// DefaultAppConfig returns sensible defaults for global settings.
func DefaultAppConfig() AppConfig {
	return AppConfig{
		DefaultPrefixDir: DefaultPrefixRoot(),
		AutoUpdateProton: true,
		DefaultSandbox: sandbox.Config{
			Enabled: true,
			Level:   sandbox.LevelBalanced,
		},
	}
}

// NewDefaultGame creates a Game pre-populated with global defaults.
func NewDefaultGame(cfg AppConfig, id, name string) Game {
	prefixKey := id
	if strings.TrimSpace(name) == "" {
		prefixKey = "未命名游戏"
	}
	return Game{
		ID:         id,
		Name:       name,
		GameID:     "umu-default",
		ProtonPath: cfg.DefaultProtonPath,
		PrefixPath: DefaultGamePrefix(cfg.DefaultPrefixDir, prefixKey),
		Sandbox: sandbox.Config{
			Enabled: cfg.DefaultSandbox.Enabled,
			Level:   cfg.DefaultSandbox.EffectiveLevel(),
		},
	}
}

// FormatPlayTime formats total seconds into a compact human-readable duration.
func FormatPlayTime(seconds int64) string {
	if seconds <= 0 {
		return "未游玩"
	}
	if seconds < 60 {
		return "< 1 分钟"
	}
	mins := seconds / 60
	if mins < 60 {
		return fmt.Sprintf("%d 分钟", mins)
	}
	hours := mins / 60
	remMins := mins % 60
	if remMins == 0 {
		return fmt.Sprintf("%d 小时", hours)
	}
	return fmt.Sprintf("%d 小时 %d 分钟", hours, remMins)
}

// FormatPlayTimeShort formats total seconds concisely for sidebar badges.
func FormatPlayTimeShort(seconds int64) string {
	if seconds < 60 {
		return ""
	}
	mins := seconds / 60
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	return fmt.Sprintf("%.1fh", float64(mins)/60.0)
}

// NewStore opens or prepares a Store backed by dir.
func NewStore(dir string) (*Store, error) {
	if dir == "" {
		var err error
		dir, err = DefaultDir()
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create config dir %s: %w", dir, err)
	}
	return &Store{Dir: dir}, nil
}

func (s *Store) configPath() string { return filepath.Join(s.Dir, "config.json") }
func (s *Store) gamesPath() string  { return filepath.Join(s.Dir, "games.json") }

// LoadConfig reads global config, returning defaults if the file does not exist.
func (s *Store) LoadConfig() (AppConfig, error) {
	cfg := DefaultAppConfig()
	data, err := os.ReadFile(s.configPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("read config: %w", err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config: %w", err)
	}
	if cfg.DefaultPrefixDir == "" {
		cfg.DefaultPrefixDir = DefaultPrefixRoot()
	}
	return cfg, nil
}

// SaveConfig atomically writes global config.
func (s *Store) SaveConfig(cfg AppConfig) error {
	return writeJSONAtomic(s.configPath(), cfg)
}

// LoadGames reads all saved games, returning an empty slice if none exist yet.
func (s *Store) LoadGames() ([]Game, error) {
	data, err := os.ReadFile(s.gamesPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read games: %w", err)
	}
	var games []Game
	if err := json.Unmarshal(data, &games); err != nil {
		return nil, fmt.Errorf("parse games: %w", err)
	}
	SortGames(games)
	return games, nil
}

// SortGames sorts game entries alphabetically by display name.
func SortGames(games []Game) {
	sort.SliceStable(games, func(i, j int) bool {
		return strings.ToLower(games[i].Name) < strings.ToLower(games[j].Name)
	})
}

// SaveGames atomically writes all game entries.
func (s *Store) SaveGames(games []Game) error {
	return writeJSONAtomic(s.gamesPath(), games)
}

// FindGame looks up a game by exact ID first, then case-insensitive exact Name.
func FindGame(games []Game, query string) (Game, bool) {
	q := strings.TrimSpace(query)
	if q == "" {
		return Game{}, false
	}
	for _, g := range games {
		if g.ID == q {
			return g, true
		}
	}
	for _, g := range games {
		if strings.EqualFold(g.Name, q) {
			return g, true
		}
	}
	return Game{}, false
}

// NextID returns a unique ID derived from the game name and existing IDs.
func NextID(games []Game, name string) string {
	base := Slugify(name)
	if base == "" {
		base = "game"
	}
	used := make(map[string]struct{}, len(games))
	for _, g := range games {
		used[g.ID] = struct{}{}
	}
	if _, exists := used[base]; !exists {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if _, exists := used[candidate]; !exists {
			return candidate
		}
	}
}

// Slugify converts a display name into a filesystem-safe identifier.
func Slugify(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r == '-' || r == '_' || r == ' ' || r == '.':
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			prevDash = false
		}
	}
	return strings.Trim(b.String(), "-")
}

func writeJSONAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal json: %w", err)
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write temp file %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename %s -> %s: %w", tmp, path, err)
	}
	return nil
}

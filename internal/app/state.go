package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"coco-launcher/assets"
	"coco-launcher/internal/applog"
	"coco-launcher/internal/config"
	"coco-launcher/internal/proton"
	"coco-launcher/internal/runner"
)

type editModalState struct {
	open         bool
	isNew        bool
	showAdvanced bool
	prefixAuto   bool
	exeErr       string
	draft        config.Game
	scroll       ui.ScrollState
}

type settingsModalState struct {
	open       bool
	draft      config.AppConfig
	newScanDir string
	scanHint   string
	scroll     ui.ScrollState
}

type auxModalState struct {
	logsOpen      bool
	previewOpen   bool
	previewCmd    string
	previewErr    string
	confirmDelete bool
	logScroll     ui.ScrollState
}

type protonChoice struct {
	Label string
	Path  string
}

// State holds the native UI application state.
type State struct {
	store *config.Store
	cfg   config.AppConfig
	games []config.Game

	protons       []proton.Installation
	protonIndex   proton.InstalledIndex
	protonChoices []protonChoice
	runner        *runner.Runner
	win           *mygo.Window
	appSVG    *ui.SVG
	icons     appIcons
	iconCache map[string]*ui.Bitmap

	selectedID   string
	searchQuery  string
	sidebarWidth float32
	listState    ui.ListState
	detailScroll ui.ScrollState

	edit      editModalState
	settings  settingsModalState
	aux       auxModalState
	protonMgr protonManagerState

	pendingLaunchID string
	pendingToasts   []ui.Toast
}

// New initializes application state from persisted store and discovered Protons.
func New(store *config.Store, cfg config.AppConfig, games []config.Game, launchGameID string) *State {
	cfg.GameSort = cfg.EffectiveGameSort()
	config.SortGames(games, cfg.GameSort)
	appSVG, _ := ui.ParseSVG(assets.AppIconSVG)
	s := &State{
		store:           store,
		cfg:             cfg,
		games:           games,
		appSVG:          appSVG,
		icons:           loadAppIcons(),
		iconCache:       make(map[string]*ui.Bitmap),
		sidebarWidth:    245,
		pendingLaunchID: strings.TrimSpace(launchGameID),
		protonMgr:       newProtonManagerState(),
	}
	if s.pendingLaunchID != "" {
		s.selectedID = s.pendingLaunchID
	} else if len(games) > 0 {
		s.selectedID = games[0].ID
	}
	s.runner = runner.New(
		func() {
			if s.win != nil {
				s.win.Invalidate()
			}
		},
		func(gameID string, elapsedSeconds int64) {
			if s.win == nil {
				return
			}
			s.win.Update(func() {
				if idx := s.gameIndexByID(gameID); idx >= 0 {
					if elapsedSeconds > 0 {
						s.games[idx].PlayTimeSeconds += elapsedSeconds
						if s.cfg.EffectiveGameSort() == config.SortPlayTime {
							config.SortGames(s.games, s.cfg.GameSort)
						}
					}
					s.saveGames("记录游玩时长失败")
				}
			})
		},
	)
	s.rescanProtons()
	s.preloadIcons()
	return s
}

// Run starts the mygo application event loop and opens the main window.
func (s *State) Run() error {
	mygo.App.SetName("coco-launcher")
	if !mygo.App.RequestSingleInstanceLock() {
		applog.Infof("app", "forwarded arguments to existing instance")
		return nil
	}
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		s.handleSecondInstance(args)
	})
	mygo.App.WhenReady(func() {
		applog.Infof("app", "window ready (games=%d, protons=%d)", len(s.games), len(s.protons))
		s.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "Coco",
			Width:     940,
			Height:    640,
			MinWidth:  760,
			MinHeight: 500,
			Content:   ui.View(s.view),
		})
		_ = s.win.SetIcon(assets.AppIconPNG)
		s.backfillMissingIcons()
		s.startStartupProtonCheck()
		if s.pendingLaunchID != "" {
			id := s.pendingLaunchID
			s.pendingLaunchID = ""
			s.launchGameByQuery(id)
		}
	})
	return mygo.App.Run()
}

func (s *State) handleSecondInstance(args []string) {
	applog.Infof("app", "second instance args=%v", args)
	if s.win != nil {
		s.win.Restore()
		s.win.Show()
		s.win.Focus()
	}
	if len(args) >= 2 && args[0] == "run" {
		s.launchGameByQuery(strings.Join(args[1:], " "))
	}
	if s.win != nil {
		s.win.Invalidate()
	}
}

func (s *State) gameIndexByID(id string) int {
	for i := range s.games {
		if s.games[i].ID == id {
			return i
		}
	}
	return -1
}

func (s *State) gameByID(id string) *config.Game {
	if idx := s.gameIndexByID(id); idx >= 0 {
		return &s.games[idx]
	}
	return nil
}

func (s *State) selectedGame() *config.Game {
	return s.gameByID(s.selectedID)
}

func (s *State) gameByQuery(query string) *config.Game {
	match, ok := config.FindGame(s.games, query)
	if !ok {
		return nil
	}
	return s.gameByID(match.ID)
}

func (s *State) saveGames(errPrefix string) bool {
	return s.saveGamesList(s.games, errPrefix)
}

func (s *State) saveGamesList(games []config.Game, errPrefix string) bool {
	if err := s.store.SaveGames(games); err != nil {
		applog.Errorf("store", "%s: %v", errPrefix, err)
		s.notifyErr(fmt.Sprintf("%s: %v", errPrefix, err))
		return false
	}
	return true
}

func (s *State) saveConfig(errPrefix string) bool {
	return s.saveConfigValue(s.cfg, errPrefix)
}

func (s *State) saveConfigValue(cfg config.AppConfig, errPrefix string) bool {
	if err := s.store.SaveConfig(cfg); err != nil {
		applog.Errorf("store", "%s: %v", errPrefix, err)
		s.notifyErr(fmt.Sprintf("%s: %v", errPrefix, err))
		return false
	}
	return true
}

func (s *State) notify(msg string) {
	s.enqueueToast(ui.Toast{ID: "info:" + msg, Title: msg})
}

func (s *State) notifyErr(msg string) {
	s.enqueueToast(ui.Toast{ID: "error:" + msg, Title: msg, Type: "error"})
}

func (s *State) enqueueToast(toast ui.Toast) {
	for i := range s.pendingToasts {
		if s.pendingToasts[i].ID == toast.ID {
			s.pendingToasts[i] = toast
			if s.win != nil {
				s.win.Invalidate()
			}
			return
		}
	}
	s.pendingToasts = append(s.pendingToasts, toast)
	if s.win != nil {
		s.win.Invalidate()
	}
}

func (s *State) activeProtonSearchDirs() []string {
	if s.settings.open {
		return s.settings.draft.ProtonSearchDirs
	}
	return s.cfg.ProtonSearchDirs
}

func (s *State) rescanProtons() {
	s.rescanProtonsWith(s.activeProtonSearchDirs()...)
	if !s.settings.open && s.cfg.DefaultProtonPath == "" && len(s.protons) > 0 {
		s.cfg.DefaultProtonPath = s.protons[0].Path
	}
}

func (s *State) rescanProtonsWith(extraDirs ...string) {
	s.protons = proton.Discover(extraDirs...)
	s.protonIndex = proton.BuildInstalledIndex(s.protons)
	s.protonChoices = buildProtonChoices(s.protons, s.managedProtonDir())
}

func (s *State) protonOptions() []string {
	opts := make([]string, 0, len(s.protonChoices))
	for _, c := range s.protonChoices {
		opts = append(opts, c.Label)
	}
	return opts
}

func (s *State) protonLabelForPath(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "未选择"
	}
	clean := filepath.Clean(trimmed)
	for _, c := range s.protonChoices {
		if filepath.Clean(c.Path) == clean {
			return c.Label
		}
	}
	return filepath.Base(clean)
}

func (s *State) protonPathForLabel(label string) (string, bool) {
	for _, c := range s.protonChoices {
		if c.Label == label {
			return c.Path, true
		}
	}
	return "", false
}

func buildProtonChoices(protons []proton.Installation, managedDir string) []protonChoice {
	nameCounts := make(map[string]int, len(protons))
	for _, p := range protons {
		nameCounts[p.Name]++
	}

	choices := make([]protonChoice, 0, len(protons))
	labelCounts := make(map[string]int, len(protons))
	for _, p := range protons {
		label := p.Name
		if nameCounts[p.Name] > 1 {
			label = fmt.Sprintf("%s (%s)", p.Name, protonSourceTag(p.Path, managedDir))
		}
		choices = append(choices, protonChoice{Label: label, Path: p.Path})
		labelCounts[label]++
	}
	for i := range choices {
		if labelCounts[choices[i].Label] > 1 {
			choices[i].Label = fmt.Sprintf("%s (%s)", protons[i].Name, filepath.Dir(protons[i].Path))
		}
	}
	return choices
}

func protonSourceTag(path, managedDir string) string {
	if proton.IsManagedPath(managedDir, path) {
		return "Coco"
	}
	slash := filepath.ToSlash(path)
	if strings.Contains(slash, "/Steam/") || strings.Contains(slash, "/.steam/") {
		return "Steam"
	}
	parent := filepath.Base(filepath.Dir(path))
	if parent == "" || parent == "." || parent == string(filepath.Separator) {
		return filepath.Dir(path)
	}
	return parent
}

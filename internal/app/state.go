package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"coco-launcher/assets"
	"coco-launcher/internal/config"
	"coco-launcher/internal/desktop"
	"coco-launcher/internal/icon"
	"coco-launcher/internal/proton"
	"coco-launcher/internal/runner"
	"coco-launcher/internal/sandbox"
)

// State holds the native UI application state.
type State struct {
	store *config.Store
	cfg   config.AppConfig
	games []config.Game

	protons   []proton.Installation
	runner    *runner.Runner
	win       *mygo.Window
	appSVG    *ui.SVG
	icons     appIcons
	iconCache map[string]*ui.Bitmap

	// Navigation & layout state.
	selectedID   string
	searchQuery  string
	sidebarWidth float32
	listScroll   ui.ScrollState
	detailScroll ui.ScrollState
	logScroll    ui.ScrollState
	editScroll   ui.ScrollState
	cfgScroll    ui.ScrollState

	// Edit game modal state (edits a draft copy until Save).
	editOpen         bool
	editIsNew        bool
	editShowAdvanced bool
	draftPrefixAuto  bool
	prefixHint       string
	draft            config.Game

	// Global settings modal state.
	settingsOpen bool
	draftCfg     config.AppConfig
	newScanDir   string
	scanHint     string
	protonMgr    protonManagerState

	// Auxiliary modals & alerts.
	logsOpen        bool
	previewOpen     bool
	previewCmd      string
	previewErr      string
	confirmDelete   bool
	pendingLaunchID string
	pendingToast    string
	pendingToastErr bool
}

// New initializes application state from persisted store and discovered Protons.
// If launchGameID is non-empty, that game is selected and launched once the window is ready.
func New(store *config.Store, cfg config.AppConfig, games []config.Game, launchGameID string) *State {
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
				for i := range s.games {
					if s.games[i].ID == gameID {
						if elapsedSeconds > 0 {
							s.games[i].PlayTimeSeconds += elapsedSeconds
						}
						_ = s.store.SaveGames(s.games)
						break
					}
				}
			})
		},
	)
	s.rescanProtons()
	s.preloadIcons()
	return s
}

// Run starts the mygo application event loop and opens the main window.
// If another Coco instance is already running, this call forwards CLI args to it and exits.
func (s *State) Run() error {
	mygo.App.SetName("coco-launcher")
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		s.handleSecondInstance(args)
	})
	mygo.App.WhenReady(func() {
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

func (s *State) gameByQuery(query string) *config.Game {
	match, ok := config.FindGame(s.games, query)
	if !ok {
		return nil
	}
	for i := range s.games {
		if s.games[i].ID == match.ID {
			return &s.games[i]
		}
	}
	return nil
}

func (s *State) launchGameByQuery(query string) {
	g := s.gameByQuery(query)
	if g == nil {
		s.notifyErr(fmt.Sprintf("未找到游戏: %s", query))
		return
	}
	s.selectedID = g.ID
	if s.runner.IsRunning(g.ID) {
		s.notify(fmt.Sprintf("%s 正在运行中", g.Name))
		return
	}
	s.launchGame(g)
}

func (s *State) preloadIcons() {
	for _, g := range s.games {
		if g.IconPath != "" {
			s.loadBitmap(g.IconPath)
		}
	}
}

func (s *State) loadBitmap(path string) *ui.Bitmap {
	p := strings.TrimSpace(path)
	if p == "" {
		return nil
	}
	if bmp, ok := s.iconCache[p]; ok {
		return bmp
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	bmp, err := ui.DecodeBitmap(data)
	if err != nil {
		return nil
	}
	s.iconCache[p] = bmp
	return bmp
}

func (s *State) iconForGame(g config.Game) *ui.Bitmap {
	if g.IconPath == "" {
		return nil
	}
	return s.loadBitmap(g.IconPath)
}

func iconDestPath(iconsDir, exePath string) string {
	cleanExe := filepath.Clean(strings.TrimSpace(exePath))
	base := filepath.Base(cleanExe)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	stem = strings.TrimSpace(stem)
	if stem == "" || stem == "." || stem == ".." {
		stem = "icon"
	}
	sum := sha256.Sum256([]byte(cleanExe))
	return filepath.Join(iconsDir, fmt.Sprintf("%s-%s.png", stem, hex.EncodeToString(sum[:4])))
}

func (s *State) backfillMissingIcons() {
	type job struct {
		id      string
		exePath string
	}
	var jobs []job
	for _, g := range s.games {
		if strings.TrimSpace(g.ExePath) != "" && !icon.IsValidImageFile(g.IconPath) {
			jobs = append(jobs, job{id: g.ID, exePath: g.ExePath})
		}
	}
	if len(jobs) == 0 {
		return
	}
	iconsDir := icon.DefaultIconsDir(s.store.Dir)
	go func() {
		for _, j := range jobs {
			dest := iconDestPath(iconsDir, j.exePath)
			if err := icon.ExtractToPNG(j.exePath, dest); err != nil {
				continue
			}
			if s.win != nil {
				destCopy := dest
				idCopy := j.id
				s.win.Update(func() {
					for i := range s.games {
						if s.games[i].ID == idCopy {
							s.games[i].IconPath = destCopy
							delete(s.iconCache, destCopy)
							s.loadBitmap(destCopy)
							_ = s.store.SaveGames(s.games)
							break
						}
					}
				})
			}
		}
	}()
}

func (s *State) extractIconForDraft(exePath string, silent bool) {
	exe := strings.TrimSpace(exePath)
	if exe == "" {
		if !silent {
			s.notifyErr("请先填写或选择可执行文件 (.exe)")
		}
		return
	}
	dest := iconDestPath(icon.DefaultIconsDir(s.store.Dir), exe)
	go func() {
		err := icon.ExtractToPNG(exe, dest)
		if s.win == nil {
			return
		}
		s.win.Update(func() {
			if err != nil {
				if !silent {
					s.notifyErr(fmt.Sprintf("提取图标失败: %v", err))
				}
				return
			}
			if s.editOpen && strings.TrimSpace(s.draft.ExePath) == exe {
				s.draft.IconPath = dest
			} else if !s.editOpen {
				for i := range s.games {
					if strings.TrimSpace(s.games[i].ExePath) == exe && strings.TrimSpace(s.games[i].IconPath) == "" {
						s.games[i].IconPath = dest
						_ = s.store.SaveGames(s.games)
						break
					}
				}
			}
			delete(s.iconCache, dest)
			s.loadBitmap(dest)
			if !silent {
				s.notify("已从可执行文件提取图标")
			}
		})
	}()
}

func (s *State) rescanProtons() {
	s.rescanProtonsWith(s.cfg.ProtonSearchDirs...)
	if s.cfg.DefaultProtonPath == "" && len(s.protons) > 0 {
		s.cfg.DefaultProtonPath = s.protons[0].Path
	}
}

func (s *State) rescanProtonsWith(extraDirs ...string) {
	s.protons = proton.Discover(extraDirs...)
}

func (s *State) addDraftSearchDir(raw string) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return
	}
	clean := filepath.Clean(p)
	for _, existing := range s.draftCfg.ProtonSearchDirs {
		if filepath.Clean(existing) == clean {
			s.rescanProtonsWith(s.draftCfg.ProtonSearchDirs...)
			return
		}
	}
	s.draftCfg.ProtonSearchDirs = append(s.draftCfg.ProtonSearchDirs, clean)
	s.rescanProtonsWith(s.draftCfg.ProtonSearchDirs...)
}

func (s *State) selectedGame() *config.Game {
	for i := range s.games {
		if s.games[i].ID == s.selectedID {
			return &s.games[i]
		}
	}
	return nil
}

func (s *State) openAddGame() {
	name := "新游戏"
	id := config.NextID(s.games, name)
	s.draft = config.NewDefaultGame(s.cfg, id, name)
	s.editIsNew = true
	s.editShowAdvanced = false
	s.draftPrefixAuto = true
	s.prefixHint = ""
	s.editScroll = ui.ScrollState{}
	s.editOpen = true
}

func (s *State) openEditGame(g *config.Game) {
	if g == nil {
		return
	}
	s.draft = *g
	s.editIsNew = false
	s.editShowAdvanced = false
	s.draftPrefixAuto = false
	s.prefixHint = ""
	s.editScroll = ui.ScrollState{}
	s.editOpen = true
}

func (s *State) syncDraftPrefixFromName() {
	if !s.editIsNew || !s.draftPrefixAuto {
		return
	}
	key := "未命名游戏"
	if strings.TrimSpace(s.draft.Name) != "" {
		key = config.NextID(s.games, s.draft.Name)
	}
	if p := config.DefaultGamePrefix(s.cfg.DefaultPrefixDir, key); p != "" {
		s.draft.PrefixPath = p
		s.prefixHint = ""
	}
}

func (s *State) saveDraftGame() {
	if strings.TrimSpace(s.draft.ExePath) == "" {
		s.notifyErr("请先填写或选择可执行文件 (.exe)")
		return
	}
	if strings.TrimSpace(s.draft.Name) == "" {
		s.draft.Name = "未命名游戏"
		s.syncDraftPrefixFromName()
	}
	if s.editIsNew {
		s.draft.ID = config.NextID(s.games, s.draft.Name)
		s.games = append(s.games, s.draft)
		s.selectedID = s.draft.ID
	} else {
		for i := range s.games {
			if s.games[i].ID == s.draft.ID {
				// Preserve live playtime stats updated in background while modal was open.
				s.draft.PlayTimeSeconds = s.games[i].PlayTimeSeconds
				s.draft.LastPlayedAt = s.games[i].LastPlayedAt
				s.games[i] = s.draft
				break
			}
		}
	}
	config.SortGames(s.games)
	if err := s.store.SaveGames(s.games); err != nil {
		s.notifyErr(fmt.Sprintf("保存失败: %v", err))
		return
	}
	s.editOpen = false
}

func (s *State) openSettings() {
	s.draftCfg = s.cfg
	s.draftCfg.ProtonSearchDirs = append([]string(nil), s.cfg.ProtonSearchDirs...)
	s.newScanDir = ""
	s.scanHint = ""
	s.cfgScroll = ui.ScrollState{}
	s.settingsOpen = true
}

func (s *State) saveSettings() {
	s.cfg = s.draftCfg
	if err := s.store.SaveConfig(s.cfg); err != nil {
		s.notifyErr(fmt.Sprintf("保存设置失败: %v", err))
		return
	}
	s.rescanProtons()
	s.settingsOpen = false
}

func (s *State) deleteSelectedGame() {
	if s.selectedID == "" {
		return
	}
	if s.runner.IsRunning(s.selectedID) {
		_ = s.runner.Stop(s.selectedID)
	}
	idx := -1
	for i := range s.games {
		if s.games[i].ID == s.selectedID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	name := s.games[idx].Name
	s.games = append(s.games[:idx], s.games[idx+1:]...)
	if len(s.games) > 0 {
		next := idx
		if next >= len(s.games) {
			next = len(s.games) - 1
		}
		s.selectedID = s.games[next].ID
	} else {
		s.selectedID = ""
	}
	_ = s.store.SaveGames(s.games)
	s.editOpen = false
	s.notify(fmt.Sprintf("已移除 %s", name))
}

func (s *State) launchGame(g *config.Game, targetArgs ...string) {
	s.prepareProtonAndLaunch(g, targetArgs...)
}

func (s *State) launchGameDirect(g *config.Game, targetArgs ...string) {
	if g == nil {
		return
	}
	if len(targetArgs) == 0 {
		g.LastPlayedAt = time.Now()
		_ = s.store.SaveGames(s.games)
	}
	if err := s.runner.Launch(*g, targetArgs...); err != nil {
		s.notifyErr(fmt.Sprintf("启动失败: %v", err))
		return
	}
	if len(targetArgs) > 0 {
		s.notify(fmt.Sprintf("已启动 %s (%s)", g.Name, strings.Join(targetArgs, " ")))
	}
}

func (s *State) stopGame(g *config.Game) {
	if g == nil {
		return
	}
	if err := s.runner.Stop(g.ID); err != nil {
		s.notifyErr(fmt.Sprintf("停止失败: %v", err))
	}
}

func (s *State) openPreview(g *config.Game) {
	if g == nil {
		return
	}
	ctx, err := sandbox.ResolveHostContext(sandbox.HostContext{})
	if err != nil {
		s.previewCmd = ""
		s.previewErr = err.Error()
		s.previewOpen = true
		return
	}
	spec, err := sandbox.BuildCommand(g.SandboxTarget(), ctx)
	if err != nil {
		s.previewCmd = ""
		s.previewErr = err.Error()
	} else {
		s.previewCmd = sandbox.FormatShellCommand(spec)
		s.previewErr = ""
	}
	s.previewOpen = true
}

func (s *State) exportDesktop(g *config.Game) {
	if g == nil {
		return
	}
	outPath, err := desktop.ExportToApplications(*g)
	if err != nil {
		s.notifyErr(fmt.Sprintf("导出 .desktop 失败: %v", err))
		return
	}
	s.notify(fmt.Sprintf("已导出到 %s", outPath))
}

func (s *State) createDraftPrefixDir() {
	p := strings.TrimSpace(s.draft.PrefixPath)
	if p == "" {
		if def := config.DefaultGamePrefix(s.cfg.DefaultPrefixDir, s.draft.Name); def != "" {
			p = def
			s.draft.PrefixPath = p
		} else {
			s.notifyErr("请先填写前缀 (WINEPREFIX) 路径")
			return
		}
	}
	if err := os.MkdirAll(p, 0o755); err != nil {
		s.notifyErr(fmt.Sprintf("创建前缀目录失败: %v", err))
		return
	}
	if err := sandbox.EnsurePrefixUserDirs(p); err != nil {
		s.notifyErr(fmt.Sprintf("初始化前缀用户目录失败: %v", err))
		return
	}
	s.prefixHint = "前缀目录已创建"
}

func (s *State) copyToClipboard(text, successMsg string) {
	go func() {
		err := mygo.Clipboard.Write(transfer.TextData(text))
		if s.win != nil {
			s.win.Update(func() {
				if err != nil {
					s.notifyErr(fmt.Sprintf("复制失败: %v", err))
				} else {
					s.notify(successMsg)
				}
			})
		}
	}()
}

func (s *State) pickFile(title, defaultPath string, filters []mygo.FileFilter, apply func(path string)) {
	def := resolveExistingDefault(defaultPath)
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:          s.win,
			Title:           title,
			DefaultPath:     def,
			Filters:         filters,
			ShowHiddenFiles: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		if s.win != nil {
			s.win.Update(func() {
				apply(paths[0])
			})
		}
	}()
}

func (s *State) pickDir(title, defaultPath string, apply func(path string)) {
	def := resolveExistingDefault(defaultPath)
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:            s.win,
			Title:             title,
			DefaultPath:       def,
			Directory:         true,
			ShowHiddenFiles:   true,
			CreateDirectories: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		if s.win != nil {
			s.win.Update(func() {
				apply(paths[0])
			})
		}
	}()
}

func resolveExistingDefault(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		home, _ := os.UserHomeDir()
		return home
	}
	if _, err := os.Stat(p); err == nil {
		return p
	}
	parent := filepath.Dir(p)
	if _, err := os.Stat(parent); err == nil {
		return parent
	}
	home, _ := os.UserHomeDir()
	return home
}

func (s *State) notify(msg string) {
	s.pendingToast = msg
	s.pendingToastErr = false
	if s.win != nil {
		s.win.Invalidate()
	}
}

func (s *State) notifyErr(msg string) {
	s.pendingToast = msg
	s.pendingToastErr = true
	if s.win != nil {
		s.win.Invalidate()
	}
}

func (s *State) protonOptions() []string {
	opts := make([]string, 0, len(s.protons))
	for _, p := range s.protons {
		opts = append(opts, p.Name)
	}
	return opts
}

func (s *State) protonLabelForPath(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "未选择"
	}
	clean := filepath.Clean(trimmed)
	for _, p := range s.protons {
		if filepath.Clean(p.Path) == clean {
			return p.Name
		}
	}
	return filepath.Base(clean)
}

func (s *State) protonPathForLabel(label string) (string, bool) {
	for _, p := range s.protons {
		if p.Name == label {
			return p.Path, true
		}
	}
	return "", false
}

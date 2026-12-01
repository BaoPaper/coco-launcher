package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"

	"coco-launcher/internal/applog"
	"coco-launcher/internal/config"
	"coco-launcher/internal/desktop"
	"coco-launcher/internal/sandbox"
)

func (s *State) launchGameByQuery(query string) {
	g := s.gameByQuery(query)
	if g == nil {
		applog.Errorf("app", "game not found: %q", query)
		s.notifyErr(fmt.Sprintf("未找到游戏: %s", query))
		return
	}
	s.selectedID = g.ID
	if s.runner.IsRunning(g.ID) {
		s.notify(fmt.Sprintf("%s 正在运行中", g.Name))
		return
	}
	s.launchGame(g.ID)
}

func (s *State) addDraftSearchDir(raw string) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return
	}
	clean := filepath.Clean(p)
	for _, existing := range s.settings.draft.ProtonSearchDirs {
		if filepath.Clean(existing) == clean {
			s.rescanProtonsWith(s.settings.draft.ProtonSearchDirs...)
			return
		}
	}
	s.settings.draft.ProtonSearchDirs = append(s.settings.draft.ProtonSearchDirs, clean)
	s.rescanProtonsWith(s.settings.draft.ProtonSearchDirs...)
}

func (s *State) openAddGame() {
	name := "新游戏"
	id := config.NextID(s.games, name)
	s.edit = editModalState{
		open:       true,
		isNew:      true,
		prefixAuto: true,
		draft:      config.NewDefaultGame(s.cfg, id, name),
	}
}

func (s *State) openEditGame(g *config.Game) {
	if g == nil {
		return
	}
	s.edit = editModalState{
		open:  true,
		draft: *g,
	}
}

func (s *State) syncDraftPrefixFromName() {
	if !s.edit.isNew || !s.edit.prefixAuto {
		return
	}
	key := ""
	if strings.TrimSpace(s.edit.draft.Name) != "" {
		key = config.NextID(s.games, s.edit.draft.Name)
	}
	if p := config.DefaultGamePrefix(s.cfg.DefaultPrefixDir, key); p != "" {
		s.edit.draft.PrefixPath = p
	}
}

func (s *State) saveDraftGame() {
	if strings.TrimSpace(s.edit.draft.ExePath) == "" {
		s.edit.exeErr = "请先填写或选择可执行文件 (.exe)"
		return
	}
	s.edit.exeErr = ""
	if strings.TrimSpace(s.edit.draft.Name) == "" {
		s.edit.draft.Name = "未命名游戏"
		s.syncDraftPrefixFromName()
	}
	draft := s.edit.draft
	nextGames := slices.Clone(s.games)
	nextSelected := s.selectedID
	if s.edit.isNew {
		draft.ID = config.NextID(nextGames, draft.Name)
		nextGames = append(nextGames, draft)
		nextSelected = draft.ID
	} else if idx := s.gameIndexByID(draft.ID); idx >= 0 {
		// Preserve live playtime stats updated in background while modal was open.
		draft.PlayTimeSeconds = nextGames[idx].PlayTimeSeconds
		draft.LastPlayedAt = nextGames[idx].LastPlayedAt
		nextGames[idx] = draft
	}
	config.SortGames(nextGames, s.cfg.GameSort)
	if !s.saveGamesList(nextGames, "保存游戏失败") {
		return
	}
	s.games = nextGames
	s.selectedID = nextSelected
	s.edit.open = false
}

func (s *State) openSettings() {
	s.settings = settingsModalState{
		open:  true,
		draft: s.cfg,
	}
	s.settings.draft.GameSort = s.settings.draft.EffectiveGameSort()
	s.settings.draft.ProtonSearchDirs = append([]string(nil), s.cfg.ProtonSearchDirs...)
}

func (s *State) saveSettings() {
	prevSort := s.cfg.EffectiveGameSort()
	nextCfg := s.settings.draft
	nextCfg.GameSort = nextCfg.EffectiveGameSort()
	nextCfg.ProtonSearchDirs = append([]string(nil), s.settings.draft.ProtonSearchDirs...)
	if !s.saveConfigValue(nextCfg, "保存设置失败") {
		return
	}
	s.cfg = nextCfg
	if s.cfg.GameSort != prevSort {
		config.SortGames(s.games, s.cfg.GameSort)
		if len(s.games) > 0 {
			s.saveGames("保存排序失败")
		}
	}
	s.settings.open = false
	s.rescanProtons()
}

func (s *State) reorderGame(from, to int) {
	if from < 0 || from >= len(s.games) || to < 0 || to > len(s.games) || to == from || to == from+1 {
		return
	}
	item := s.games[from]
	rest := make([]config.Game, 0, len(s.games)-1)
	rest = append(rest, s.games[:from]...)
	rest = append(rest, s.games[from+1:]...)
	if to > from {
		to--
	}
	s.games = slices.Insert(rest, to, item)
	s.saveGames("保存自定义排序失败")
}

func (s *State) deleteSelectedGame() {
	if s.selectedID == "" {
		return
	}
	deletedID := s.selectedID
	if s.runner.IsRunning(deletedID) {
		if err := s.runner.Stop(deletedID); err != nil {
			applog.Errorf("runner", "stop %s on delete: %v", deletedID, err)
		}
	}
	s.runner.ClearLogs(deletedID)

	idx := s.gameIndexByID(deletedID)
	if idx < 0 {
		return
	}
	name := s.games[idx].Name
	s.games = append(s.games[:idx], s.games[idx+1:]...)
	if len(s.games) > 0 {
		next := min(idx, len(s.games)-1)
		s.selectedID = s.games[next].ID
	} else {
		s.selectedID = ""
	}
	saved := s.saveGames("移除游戏后保存失败")
	s.edit.open = false
	if saved {
		applog.Infof("app", "removed game %q (%s)", name, deletedID)
		s.notify(fmt.Sprintf("已移除 %s", name))
	}
}

func (s *State) launchGameDirect(gameID string, targetArgs ...string) {
	g := s.gameByID(gameID)
	if g == nil {
		return
	}
	name := g.Name
	if err := s.runner.Launch(*g, targetArgs...); err != nil {
		applog.Errorf("runner", "launch %s failed: %v", g.ID, err)
		s.notifyErr(fmt.Sprintf("启动失败: %v", err))
		return
	}
	if len(targetArgs) == 0 {
		if g = s.gameByID(gameID); g != nil {
			g.LastPlayedAt = time.Now()
			if s.cfg.EffectiveGameSort() == config.SortLastPlayed {
				config.SortGames(s.games, s.cfg.GameSort)
			}
			s.saveGames("更新游玩时间失败")
		}
	} else {
		s.notify(fmt.Sprintf("已启动 %s (%s)", name, strings.Join(targetArgs, " ")))
	}
}

func (s *State) stopGame(gameID string) {
	g := s.gameByID(gameID)
	if g == nil {
		return
	}
	if err := s.runner.Stop(g.ID); err != nil {
		applog.Errorf("runner", "stop %s failed: %v", g.ID, err)
		s.notifyErr(fmt.Sprintf("停止失败: %v", err))
	}
}

func (s *State) openPreview(gameID string) {
	g := s.gameByID(gameID)
	if g == nil {
		return
	}
	ctx, err := sandbox.ResolveHostContext(sandbox.HostContext{})
	if err != nil {
		s.aux.previewCmd = ""
		s.aux.previewErr = err.Error()
		s.aux.previewOpen = true
		return
	}
	spec, err := sandbox.BuildCommand(g.SandboxTarget(), ctx)
	if err != nil {
		s.aux.previewCmd = ""
		s.aux.previewErr = err.Error()
	} else {
		s.aux.previewCmd = sandbox.FormatShellCommand(spec)
		s.aux.previewErr = ""
	}
	s.aux.previewOpen = true
}

func (s *State) exportDesktop(gameID string) {
	g := s.gameByID(gameID)
	if g == nil {
		return
	}
	outPath, err := desktop.ExportToApplications(*g)
	if err != nil {
		applog.Errorf("desktop", "export %s failed: %v", g.ID, err)
		s.notifyErr(fmt.Sprintf("导出 .desktop 失败: %v", err))
		return
	}
	applog.Infof("desktop", "exported %s -> %s", g.ID, outPath)
	s.notify(fmt.Sprintf("已导出到 %s", outPath))
}

func (s *State) openDirectory(label, dirPath string) {
	dir := strings.TrimSpace(dirPath)
	if dir == "" {
		return
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	info, err := os.Stat(dir)
	if err != nil {
		applog.Errorf("app", "open %s %s failed: %v", label, dir, err)
		if os.IsNotExist(err) {
			s.notifyErr(fmt.Sprintf("%s不存在: %s", label, dir))
		} else {
			s.notifyErr(fmt.Sprintf("打开%s失败: %v", label, err))
		}
		return
	}
	if !info.IsDir() {
		applog.Errorf("app", "open %s %s failed: not a directory", label, dir)
		s.notifyErr(fmt.Sprintf("%s不是有效目录: %s", label, dir))
		return
	}
	if err := mygo.Shell.OpenPath(dir); err != nil {
		applog.Errorf("app", "open %s %s failed: %v", label, dir, err)
		s.notifyErr(fmt.Sprintf("打开%s失败: %v", label, err))
	}
}

func (s *State) copyToClipboard(text, successMsg string) {
	go func() {
		err := mygo.Clipboard.Write(transfer.TextData(text))
		if s.win != nil {
			s.win.Update(func() {
				if err != nil {
					applog.Errorf("clipboard", "write failed: %v", err)
					s.notifyErr(fmt.Sprintf("复制失败: %v", err))
				} else {
					s.notify(successMsg)
				}
			})
		}
	}()
}

func (s *State) pickFile(title, defaultPath string, filters []mygo.FileFilter, apply func(path string)) {
	s.openPathDialog(mygo.OpenDialogOptions{
		Parent:          s.win,
		Title:           title,
		DefaultPath:     resolveExistingDefault(defaultPath),
		Filters:         filters,
		ShowHiddenFiles: true,
	}, "打开文件选择器失败", apply)
}

func (s *State) pickDir(title, defaultPath string, apply func(path string)) {
	s.openPathDialog(mygo.OpenDialogOptions{
		Parent:            s.win,
		Title:             title,
		DefaultPath:       resolveExistingDefault(defaultPath),
		Directory:         true,
		ShowHiddenFiles:   true,
		CreateDirectories: true,
	}, "打开目录选择器失败", apply)
}

func (s *State) openPathDialog(opts mygo.OpenDialogOptions, errTitle string, apply func(path string)) {
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		if err != nil {
			applog.Errorf("dialog", "open failed: %v", err)
			if s.win != nil {
				s.win.Update(func() { s.notifyErr(fmt.Sprintf("%s: %v", errTitle, err)) })
			}
			return
		}
		if len(paths) == 0 || s.win == nil {
			return
		}
		s.win.Update(func() { apply(paths[0]) })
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

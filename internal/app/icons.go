package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"coco-launcher/internal/applog"
	"coco-launcher/internal/config"
	"coco-launcher/internal/icon"
)

type appIcons struct {
	play     *ui.SVG
	stop     *ui.SVG
	shield   *ui.SVG
	sliders  *ui.SVG
	terminal *ui.SVG
	code     *ui.SVG
	export   *ui.SVG
	folder   *ui.SVG
	wrench   *ui.SVG
	layers   *ui.SVG
	activity *ui.SVG
	box      *ui.SVG
	copy     *ui.SVG
	trash    *ui.SVG
	grip     *ui.SVG

	mTerminal *mygo.MenuIcon
	mCode     *mygo.MenuIcon
	mExport   *mygo.MenuIcon
	mFolder   *mygo.MenuIcon
	mWrench   *mygo.MenuIcon
	mLayers   *mygo.MenuIcon
	mActivity *mygo.MenuIcon
	mBox      *mygo.MenuIcon
	mSliders  *mygo.MenuIcon
	mCopy     *mygo.MenuIcon
	mTrash    *mygo.MenuIcon
}

func loadAppIcons() appIcons {
	parse := func(raw string) *ui.SVG {
		s, _ := ui.ParseSVG([]byte(raw))
		return s
	}
	menu := func(s *ui.SVG) *mygo.MenuIcon {
		if s == nil {
			return nil
		}
		ic, _ := mygo.NewMenuIconSVG(s, true)
		return ic
	}

	ic := appIcons{
		play:     parse(svgPlay),
		stop:     parse(svgStop),
		shield:   parse(svgShield),
		sliders:  parse(svgSliders),
		terminal: parse(svgTerminal),
		code:     parse(svgCode),
		export:   parse(svgExport),
		folder:   parse(svgFolder),
		wrench:   parse(svgWrench),
		layers:   parse(svgLayers),
		activity: parse(svgActivity),
		box:      parse(svgBox),
		copy:     parse(svgCopy),
		trash:    parse(svgTrash),
		grip:     parse(svgGrip),
	}
	ic.mTerminal = menu(ic.terminal)
	ic.mCode = menu(ic.code)
	ic.mExport = menu(ic.export)
	ic.mFolder = menu(ic.folder)
	ic.mWrench = menu(ic.wrench)
	ic.mLayers = menu(ic.layers)
	ic.mActivity = menu(ic.activity)
	ic.mBox = menu(ic.box)
	ic.mSliders = menu(ic.sliders)
	ic.mCopy = menu(ic.copy)
	ic.mTrash = menu(ic.trash)
	return ic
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
		applog.Errorf("icon", "read %s failed: %v", p, err)
		// Cache failed lookups as nil to avoid re-reading missing files on every frame.
		s.iconCache[p] = nil
		return nil
	}
	bmp, err := ui.DecodeBitmap(data)
	if err != nil {
		applog.Errorf("icon", "decode %s failed: %v", p, err)
		s.iconCache[p] = nil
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
	stem := strings.TrimSpace(strings.TrimSuffix(base, filepath.Ext(base)))
	if stem == "" || stem == "." || stem == ".." {
		stem = "icon"
	}
	sum := sha256.Sum256([]byte(cleanExe))
	return filepath.Join(iconsDir, fmt.Sprintf("%s-%s.png", stem, hex.EncodeToString(sum[:4])))
}

func (s *State) refreshIconBitmap(dest string) {
	delete(s.iconCache, dest)
	s.loadBitmap(dest)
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
				applog.Errorf("icon", "backfill %s failed: %v", j.id, err)
				continue
			}
			if s.win != nil {
				destCopy, idCopy, exeCopy := dest, j.id, strings.TrimSpace(j.exePath)
				s.win.Update(func() {
					g := s.gameByID(idCopy)
					if g == nil || strings.TrimSpace(g.ExePath) != exeCopy {
						return
					}
					if strings.TrimSpace(g.IconPath) != "" && filepath.Clean(g.IconPath) == filepath.Clean(destCopy) {
						s.refreshIconBitmap(destCopy)
						return
					}
					if !icon.IsValidImageFile(g.IconPath) {
						g.IconPath = destCopy
						s.refreshIconBitmap(destCopy)
						s.saveGames("保存自动提取的图标失败")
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
				applog.Errorf("icon", "extract %s failed: %v", exe, err)
				if !silent {
					s.notifyErr(fmt.Sprintf("提取图标失败: %v", err))
				}
				return
			}
			saved := true
			if s.edit.open && strings.TrimSpace(s.edit.draft.ExePath) == exe {
				s.edit.draft.IconPath = dest
			} else if !s.edit.open {
				for i := range s.games {
					if strings.TrimSpace(s.games[i].ExePath) == exe && strings.TrimSpace(s.games[i].IconPath) == "" {
						s.games[i].IconPath = dest
						saved = s.saveGames("保存提取的图标失败")
						break
					}
				}
			}
			s.refreshIconBitmap(dest)
			if !silent && saved {
				s.notify("已从可执行文件提取图标")
			}
		})
	}()
}

const (
	svgPlay   = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="currentColor"><polygon points="6 4 20 12 6 20 6 4"/></svg>`
	svgStop   = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="currentColor"><rect x="5" y="5" width="14" height="14" rx="2"/></svg>`
	svgShield = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/></svg>`

	svgSliders  = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="4" y1="21" x2="4" y2="14"/><line x1="4" y1="10" x2="4" y2="3"/><line x1="12" y1="21" x2="12" y2="12"/><line x1="12" y1="8" x2="12" y2="3"/><line x1="20" y1="21" x2="20" y2="16"/><line x1="20" y1="12" x2="20" y2="3"/><line x1="1" y1="14" x2="7" y2="14"/><line x1="9" y1="8" x2="15" y2="8"/><line x1="17" y1="16" x2="23" y2="16"/></svg>`
	svgTerminal = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="4 17 10 11 4 5"/><line x1="12" y1="19" x2="20" y2="19"/></svg>`
	svgCode     = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="16 18 22 12 16 6"/><polyline points="8 6 2 12 8 18"/></svg>`
	svgExport   = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="17 8 12 3 7 8"/><line x1="12" y1="3" x2="12" y2="15"/></svg>`
	svgFolder   = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/></svg>`
	svgWrench   = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.77-3.77a6 6 0 0 1-7.94 7.94l-6.91 6.91a2.12 2.12 0 0 1-3-3l6.91-6.91a6 6 0 0 1 7.94-7.94l-3.76 3.76z"/></svg>`
	svgLayers   = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="12 2 2 7 12 12 22 7 12 2"/><polyline points="2 17 12 22 22 17"/><polyline points="2 12 12 17 22 12"/></svg>`
	svgActivity = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="22 12 18 12 15 21 9 3 6 12 2 12"/></svg>`
	svgBox      = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16z"/><polyline points="3.27 6.96 12 12.01 20.73 6.96"/><line x1="12" y1="22.08" x2="12" y2="12"/></svg>`
	svgCopy     = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="13" height="13" rx="2" ry="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>`
	svgTrash    = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="3 6 5 6 21 6"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/></svg>`
	svgGrip     = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="currentColor"><circle cx="9" cy="6" r="1.5"/><circle cx="9" cy="12" r="1.5"/><circle cx="9" cy="18" r="1.5"/><circle cx="15" cy="6" r="1.5"/><circle cx="15" cy="12" r="1.5"/><circle cx="15" cy="18" r="1.5"/></svg>`
)

package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"coco-launcher/internal/applog"
	"coco-launcher/internal/proton"
)

type protonManagerState struct {
	open            bool
	tabIndex        int
	scroll          ui.ScrollState
	checkingUpdates bool
	latest          map[proton.VariantKind]*proton.LatestStatus
	releases        map[proton.VariantKind][]proton.Release
	fetching        map[proton.VariantKind]bool
	fetchErr        map[proton.VariantKind]string
	tasks           map[string]*protonDownloadTask
	preparing       map[string]*protonDownloadTask
}

func newProtonManagerState() protonManagerState {
	return protonManagerState{
		latest:    make(map[proton.VariantKind]*proton.LatestStatus),
		releases:  make(map[proton.VariantKind][]proton.Release),
		fetching:  make(map[proton.VariantKind]bool),
		fetchErr:  make(map[proton.VariantKind]string),
		tasks:     make(map[string]*protonDownloadTask),
		preparing: make(map[string]*protonDownloadTask),
	}
}

func (p *protonManagerState) activeKind() proton.VariantKind {
	if p.tabIndex >= 0 && p.tabIndex < len(proton.Variants) {
		return proton.Variants[p.tabIndex].Kind
	}
	return proton.VariantDW
}

func (s *State) managedProtonDir() string {
	return proton.DefaultManagedDir()
}

func (s *State) openProtonManager() {
	s.protonMgr.open = true
	s.ensureVariantLoaded(s.protonMgr.activeKind())
}

func (s *State) ensureVariantLoaded(kind proton.VariantKind) {
	if _, ok := s.protonMgr.latest[kind]; !ok {
		s.refreshLatestStatus(kind, false)
	}
	if _, ok := s.protonMgr.releases[kind]; !ok && !s.protonMgr.fetching[kind] {
		s.fetchVariantReleases(kind)
	}
}

func (s *State) startStartupProtonCheck() {
	if !s.cfg.AutoUpdateProton {
		return
	}
	s.checkAllProtonUpdates(true)
}

func (s *State) checkAllProtonUpdates(autoInstallLatest bool) {
	if s.protonMgr.checkingUpdates {
		return
	}
	managedDir := s.managedProtonDir()
	if managedDir == "" {
		return
	}
	s.protonMgr.checkingUpdates = true
	if s.win != nil {
		s.win.Invalidate()
	}

	go func() {
		results := make([]proton.LatestStatus, 0, len(proton.Variants))
		for _, v := range proton.Variants {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			st := proton.CheckLatestUpdate(ctx, managedDir, v.Kind)
			cancel()
			if st.Err != nil {
				applog.Errorf("proton", "check %s latest failed: %v", v.Label, st.Err)
			} else if st.Latest != nil {
				applog.Infof("proton", "checked %s: installed=%v current=%q latest=%q needsUpdate=%v",
					v.Label, st.Installed, st.InstalledVersion, st.Latest.DisplayName, st.NeedsUpdate)
			}
			results = append(results, st)
		}
		if s.win == nil {
			return
		}
		s.win.Update(func() {
			s.protonMgr.checkingUpdates = false
			var availNames []string
			for i := range results {
				st := results[i]
				if s.protonMgr.tasks[latestTaskKey(st.Kind)] != nil {
					continue
				}
				if st.Installed && st.NeedsUpdate && st.Latest != nil {
					if curVer := proton.InstalledVersion(st.LatestDir); curVer != "" &&
						proton.NormalizeVersion(curVer) == proton.NormalizeVersion(st.Latest.TagName) {
						st.InstalledVersion = curVer
						st.NeedsUpdate = false
					}
				}
				stCopy := st
				s.protonMgr.latest[st.Kind] = &stCopy
				if st.Err != nil || st.Latest == nil {
					continue
				}
				if st.Installed && st.NeedsUpdate {
					if autoInstallLatest && s.cfg.AutoUpdateProton {
						s.startDownloadLatest(st.Kind, true)
					} else {
						spec, _ := proton.SpecForKind(st.Kind)
						availNames = append(availNames, spec.LatestDirName)
					}
				} else if !st.Installed && s.hasOutdatedVariantInstalled(st.Kind, *st.Latest) {
					availNames = append(availNames, st.Latest.DisplayName)
				}
			}
			if len(availNames) > 0 && !autoInstallLatest {
				s.notify("发现可用 Proton 更新: " + strings.Join(availNames, "、"))
			}
		})
	}()
}

func (s *State) hasOutdatedVariantInstalled(kind proton.VariantKind, latest proton.Release) bool {
	if latest.TagName == "" {
		return false
	}
	searchDirs := proton.AllSearchDirs(s.cfg.ProtonSearchDirs...)
	if proton.FindInstalledPath(searchDirs, latest) != "" {
		return false
	}
	targetNorm := proton.NormalizeVersion(latest.TagName)
	prefix := "dw"
	if kind == proton.VariantGE {
		prefix = "ge-proton"
	}
	hasVariant := false
	for _, p := range s.protons {
		if targetNorm != "" && proton.NormalizeVersion(proton.InstalledVersion(p.Path)) == targetNorm {
			return false
		}
		if strings.Contains(strings.ToLower(p.Name), prefix) {
			hasVariant = true
		}
	}
	return hasVariant
}

func (s *State) refreshLatestStatus(kind proton.VariantKind, autoUpdate bool) {
	managedDir := s.managedProtonDir()
	if managedDir == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		st := proton.CheckLatestUpdate(ctx, managedDir, kind)
		cancel()
		if st.Err != nil {
			applog.Errorf("proton", "refresh %s latest failed: %v", kind, st.Err)
		}
		if s.win == nil {
			return
		}
		s.win.Update(func() {
			stCopy := st
			s.protonMgr.latest[kind] = &stCopy
			if autoUpdate && st.Err == nil && st.Installed && st.NeedsUpdate {
				s.startDownloadLatest(kind, true)
			}
		})
	}()
}

func (s *State) fetchVariantReleases(kind proton.VariantKind) {
	if s.protonMgr.fetching[kind] {
		return
	}
	s.protonMgr.fetching[kind] = true
	s.protonMgr.fetchErr[kind] = ""
	if s.win != nil {
		s.win.Invalidate()
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		rels, err := proton.FetchReleases(ctx, kind)
		cancel()
		if err != nil {
			applog.Errorf("proton", "fetch %s releases failed: %v", kind, err)
		} else {
			applog.Infof("proton", "fetched %d releases for %s", len(rels), kind)
		}
		if s.win == nil {
			return
		}
		s.win.Update(func() {
			s.protonMgr.fetching[kind] = false
			if err != nil {
				s.protonMgr.fetchErr[kind] = err.Error()
				return
			}
			s.protonMgr.releases[kind] = rels
			s.protonMgr.fetchErr[kind] = ""
		})
	}()
}

func (s *State) hasProtonUpdateBadge() (text string, active bool) {
	if len(s.protonMgr.tasks) > 0 {
		return "下载中", true
	}
	for _, st := range s.protonMgr.latest {
		if st != nil && st.Err == nil && st.Latest != nil {
			if (st.Installed && st.NeedsUpdate) || (!st.Installed && s.hasOutdatedVariantInstalled(st.Kind, *st.Latest)) {
				return "有更新", true
			}
		}
	}
	return "", false
}

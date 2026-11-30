package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"coco-launcher/internal/config"
	"coco-launcher/internal/proton"
)

type protonDownloadTask struct {
	key        string
	label      string
	kind       proton.VariantKind
	isLatest   bool
	downloaded int64
	total      int64
	cancel     context.CancelFunc
	doneCh     chan struct{}
	err        error
}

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

func latestTaskKey(kind proton.VariantKind) string {
	return "latest:" + string(kind)
}

func releaseTaskKey(rel proton.Release) string {
	return "rel:" + string(rel.Kind) + ":" + rel.TagName
}

func (s *State) managedProtonDir() string {
	return proton.DefaultManagedDir()
}

func (s *State) openProtonManager() {
	s.protonMgr.open = true
	kind := s.protonMgr.activeKind()
	s.ensureVariantLoaded(kind)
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

func (s *State) startDownloadLatest(kind proton.VariantKind, auto bool) *protonDownloadTask {
	key := latestTaskKey(kind)
	if existing, ok := s.protonMgr.tasks[key]; ok {
		return existing
	}
	spec, ok := proton.SpecForKind(kind)
	if !ok {
		return nil
	}
	managedDir := s.managedProtonDir()
	if managedDir == "" {
		s.notifyErr("无法解析用户主目录")
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	task := &protonDownloadTask{
		key:      key,
		label:    spec.LatestDirName,
		kind:     kind,
		isLatest: true,
		cancel:   cancel,
		doneCh:   make(chan struct{}),
	}
	s.protonMgr.tasks[key] = task
	if s.win != nil {
		s.win.Invalidate()
	}

	go func() {
		defer close(task.doneCh)
		_, updated, rel, err := proton.EnsureLatest(ctx, managedDir, kind, func(downloaded, total int64) {
			if s.win == nil {
				return
			}
			s.win.Update(func() {
				if t, ok := s.protonMgr.tasks[key]; ok {
					t.downloaded = downloaded
					t.total = total
				}
			})
		})
		task.err = err
		if s.win == nil {
			return
		}
		s.win.Update(func() {
			delete(s.protonMgr.tasks, key)
			if err != nil {
				if !errors.Is(err, context.Canceled) && !auto {
					s.notifyErr(fmt.Sprintf("%s 下载失败: %v", spec.LatestDirName, err))
				}
				return
			}
			s.rescanProtons()
			st := proton.LatestStatus{
				Kind:             kind,
				LatestDir:        filepath.Join(managedDir, spec.LatestDirName),
				Installed:        true,
				InstalledVersion: rel.TagName,
				Latest:           &rel,
				NeedsUpdate:      false,
				CheckedAt:        time.Now(),
			}
			s.protonMgr.latest[kind] = &st
			if updated {
				if auto {
					s.notify(fmt.Sprintf("%s 已自动更新至 %s", spec.LatestDirName, rel.DisplayName))
				} else {
					s.notify(fmt.Sprintf("%s 已安装 (%s)", spec.LatestDirName, rel.DisplayName))
				}
			} else if !auto {
				s.notify(fmt.Sprintf("%s 已是最新版本", spec.LatestDirName))
			}
		})
	}()

	return task
}

func (s *State) startDownloadRelease(rel proton.Release) {
	key := releaseTaskKey(rel)
	if _, ok := s.protonMgr.tasks[key]; ok {
		return
	}
	managedDir := s.managedProtonDir()
	if managedDir == "" {
		s.notifyErr("无法解析用户主目录")
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	task := &protonDownloadTask{
		key:    key,
		label:  rel.DisplayName,
		kind:   rel.Kind,
		total:  rel.AssetSize,
		cancel: cancel,
		doneCh: make(chan struct{}),
	}
	s.protonMgr.tasks[key] = task
	if s.win != nil {
		s.win.Invalidate()
	}

	go func() {
		defer close(task.doneCh)
		_, err := proton.InstallRelease(ctx, managedDir, rel, rel.DisplayName, false, func(downloaded, total int64) {
			if s.win == nil {
				return
			}
			s.win.Update(func() {
				if t, ok := s.protonMgr.tasks[key]; ok {
					t.downloaded = downloaded
					t.total = total
				}
			})
		})
		task.err = err
		if s.win == nil {
			return
		}
		s.win.Update(func() {
			delete(s.protonMgr.tasks, key)
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					s.notifyErr(fmt.Sprintf("下载 %s 失败: %v", rel.DisplayName, err))
				} else {
					s.notify(fmt.Sprintf("已取消下载 %s", rel.DisplayName))
				}
				return
			}
			s.rescanProtons()
			s.notify(fmt.Sprintf("已安装 %s", rel.DisplayName))
		})
	}()
}

func (s *State) removeManagedProton(targetDir, label string) {
	managedDir := s.managedProtonDir()
	if err := proton.RemoveManaged(managedDir, targetDir); err != nil {
		s.notifyErr(fmt.Sprintf("删除失败: %v", err))
		return
	}
	if filepath.Clean(s.cfg.DefaultProtonPath) == filepath.Clean(targetDir) {
		s.cfg.DefaultProtonPath = ""
		_ = s.store.SaveConfig(s.cfg)
	}
	if filepath.Clean(s.draftCfg.DefaultProtonPath) == filepath.Clean(targetDir) {
		s.draftCfg.DefaultProtonPath = ""
	}
	s.rescanProtons()
	if kind, ok := proton.LatestKindForPath(managedDir, targetDir); ok {
		if st := s.protonMgr.latest[kind]; st != nil {
			st.Installed = false
			st.InstalledVersion = ""
			st.NeedsUpdate = st.Latest != nil
		}
	}
	s.notify(fmt.Sprintf("已移除 %s", label))
}

func (s *State) isPreparingLaunch(gameID string) bool {
	return s.protonMgr.preparing[gameID] != nil
}

func (s *State) launchButtonLabel(gameID string) (string, bool) {
	task := s.protonMgr.preparing[gameID]
	if task == nil {
		return "启动游戏", false
	}
	if task.total > 0 && task.downloaded >= task.total {
		return "正在解压 Proton...", true
	}
	if task.total > 0 {
		pct := float64(task.downloaded) / float64(task.total) * 100
		if pct > 100 {
			pct = 100
		}
		return fmt.Sprintf("更新 Proton %.0f%%", pct), true
	}
	if task.downloaded > 0 {
		return fmt.Sprintf("更新 Proton (%s)", formatByteSize(task.downloaded)), true
	}
	return "检查更新中...", true
}

func (s *State) prepareProtonAndLaunch(g *config.Game, targetArgs ...string) {
	if g == nil {
		return
	}
	if s.protonMgr.preparing[g.ID] != nil {
		return
	}
	managedDir := s.managedProtonDir()
	kind, isLatest := proton.LatestKindForPath(managedDir, g.ProtonPath)
	needsDownload := isLatest && proton.Validate(g.ProtonPath) != nil
	if !isLatest || (!s.cfg.AutoUpdateProton && !needsDownload) {
		s.launchGameDirect(g, targetArgs...)
		return
	}

	spec, _ := proton.SpecForKind(kind)
	task := s.startDownloadLatest(kind, true)
	if task == nil {
		s.launchGameDirect(g, targetArgs...)
		return
	}
	s.protonMgr.preparing[g.ID] = task
	if s.win != nil {
		s.win.Invalidate()
	}

	gameID := g.ID
	go func() {
		<-task.doneCh
		if s.win == nil {
			return
		}
		s.win.Update(func() {
			delete(s.protonMgr.preparing, gameID)
			var current *config.Game
			for i := range s.games {
				if s.games[i].ID == gameID {
					current = &s.games[i]
					break
				}
			}
			if current == nil {
				return
			}
			if task.err != nil {
				if errors.Is(task.err, context.Canceled) {
					return
				}
				if proton.Validate(current.ProtonPath) == nil {
					s.launchGameDirect(current, targetArgs...)
					return
				}
				s.notifyErr(fmt.Sprintf("%s 不可用: %v", spec.LatestDirName, task.err))
				return
			}
			s.launchGameDirect(current, targetArgs...)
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

func (s *State) protonManagerModalView(c *ui.Context) {
	t := c.Theme()
	ui.Modal(c, &s.protonMgr.open, func() {
		kind := s.protonMgr.activeKind()
		spec, _ := proton.SpecForKind(kind)
		managedDir := s.managedProtonDir()

		winW, winH := c.Size()
		modalW := float32(600)
		if winW > 0 && winW-96 < modalW {
			modalW = max(float32(440), winW-96)
		}
		nonScrollH := float32(315)
		if s.protonMgr.tasks[latestTaskKey(kind)] != nil {
			nonScrollH = 355
		}
		scrollMaxH := float32(240)
		if winH > 0 {
			scrollMaxH = min(float32(280), max(float32(80), winH-96-nonScrollH))
		}

		ui.Column(c).Width(modalW).Gap(14).Children(func() {
			// Header
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, "Proton 管理").FontSize(17).Bold()
					ui.Text(c, fmt.Sprintf("安装目录：%s", managedDir)).FontSize(11).TextColor(t.TextMuted).SingleLine()
				})

				if proton.HasGitHubToken() {
					ui.Badge(c, "GITHUB_TOKEN 已配置")
				} else {
					ui.Badge(c, "未配置 GITHUB_TOKEN")
				}

				refreshLabel := "检查更新"
				if s.protonMgr.checkingUpdates || s.protonMgr.fetching[kind] {
					refreshLabel = "检查中..."
				}
				if ui.Button(c, refreshLabel).Shrink(0).Disabled(s.protonMgr.checkingUpdates || s.protonMgr.fetching[kind]).Clicked() {
					s.rescanProtons()
					s.refreshLatestStatus(kind, false)
					s.fetchVariantReleases(kind)
				}
			})

			// Distribution tabs (DW-Proton / GE-Proton)
			labels := make([]string, len(proton.Variants))
			for i, v := range proton.Variants {
				labels[i] = v.Label
			}
			if ui.Segmented(c, &s.protonMgr.tabIndex, labels...).FillEqually().Changed() {
				s.ensureVariantLoaded(s.protonMgr.activeKind())
			}

			// Latest rolling track card
			s.protonLatestCardView(c, spec, managedDir)

			// Upstream release list card (matches settingsModalView card styling)
			ui.Column(c).FillWidth().Padding(14).Gap(10).Radius(t.Radius).Border(1, t.Border).Background(t.Surface).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Text(c, "历史发布版本").FontSize(13).FontWeight(600).Grow(1)
					if rels := s.protonMgr.releases[kind]; len(rels) > 0 {
						ui.Textf(c, "共 %d 个版本", len(rels)).FontSize(11).TextColor(t.TextMuted)
					}
				})

				ui.Scroll(c).TrackScroll(&s.protonMgr.scroll).FillWidth().MaxHeight(scrollMaxH).Gap(6).Children(func() {
					if s.protonMgr.fetching[kind] {
						ui.Row(c).FillWidth().Padding(20).Justify(ui.Center).AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Spinner(c)
							ui.Text(c, fmt.Sprintf("正在获取 %s 版本列表...", spec.Label)).FontSize(12).TextColor(t.TextMuted)
						})
						return
					}

					if errMsg := s.protonMgr.fetchErr[kind]; errMsg != "" {
						ui.Column(c).FillWidth().Padding(16).Gap(10).AlignItems(ui.Center).Radius(t.Radius).Border(1, t.Border).Background(t.Background).Children(func() {
							ui.Text(c, "获取版本列表失败").FontSize(13).FontWeight(600).TextColor(t.Danger)
							ui.Text(c, errMsg).FontSize(12).TextColor(t.TextMuted)
							if !proton.HasGitHubToken() && kind == proton.VariantGE {
								ui.Text(c, "提示：在启动环境变量中设置 GITHUB_TOKEN 可将 GitHub API 限额从 60 次/小时提升至 5000 次/小时。").FontSize(11).TextColor(t.TextMuted)
							}
							if ui.Button(c, "重试").Clicked() {
								s.fetchVariantReleases(kind)
							}
						})
						return
					}

					rels := s.protonMgr.releases[kind]
					if len(rels) == 0 {
						ui.Row(c).FillWidth().Padding(20).Justify(ui.Center).Children(func() {
							ui.Text(c, "暂无可用版本").FontSize(12).TextColor(t.TextMuted)
						})
						return
					}

					extraDirs := s.cfg.ProtonSearchDirs
					if s.settingsOpen {
						extraDirs = s.draftCfg.ProtonSearchDirs
					}
					searchDirs := proton.AllSearchDirs(extraDirs...)
					for _, rel := range rels {
						s.protonReleaseRowView(c, rel, searchDirs, managedDir)
					}
				})
			})

			ui.Divider(c)

			ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "关闭").Clicked() {
					s.protonMgr.open = false
				}
			})
		})
	})
}

func (s *State) protonLatestCardView(c *ui.Context, spec proton.VariantSpec, managedDir string) {
	t := c.Theme()
	latestDir := filepath.Join(managedDir, spec.LatestDirName)
	installed := proton.Validate(latestDir) == nil
	installedVer := ""
	if installed {
		installedVer = proton.InstalledVersion(latestDir)
	}
	st := s.protonMgr.latest[spec.Kind]
	task := s.protonMgr.tasks[latestTaskKey(spec.Kind)]

	ui.Column(c).FillWidth().Padding(14).Gap(10).Radius(t.Radius).Border(1, t.Border).Background(t.Surface).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, spec.LatestDirName).FontSize(14).FontWeight(600)
					if task != nil {
						ui.Badge(c, "更新中")
					} else if installed && st != nil && st.Err == nil && st.NeedsUpdate {
						ui.Badge(c, "有可用更新")
					} else if installed && st != nil && st.Err == nil && !st.NeedsUpdate {
						ui.Badge(c, "已是最新")
					} else if installed {
						ui.Badge(c, "已安装")
					}
				})

				var sub string
				if installed && installedVer != "" {
					sub = "当前版本: " + installedVer
				} else if installed {
					sub = "已安装（跟随最新版）"
				} else {
					sub = "始终追踪并自动更新到最新正式版"
				}
				if st != nil && st.Latest != nil {
					sub += " | 最新: " + st.Latest.DisplayName
				} else if st != nil && st.Err != nil {
					sub += " | 检查失败: " + st.Err.Error()
				}
				ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})

			if task != nil {
				if ui.Button(c, "取消").Clicked() {
					task.cancel()
				}
			} else if installed {
				if st != nil && st.Err == nil && st.NeedsUpdate {
					if ui.PrimaryButton(c, "更新").Clicked() {
						s.startDownloadLatest(spec.Kind, false)
					}
				}
				if ui.Button(c, "删除").Clicked() {
					s.removeManagedProton(latestDir, spec.LatestDirName)
				}
			} else {
				if ui.PrimaryButton(c, "下载").Clicked() {
					s.startDownloadLatest(spec.Kind, false)
				}
			}
		})

		if task != nil {
			s.protonTaskProgressView(c, task)
		}
	})
}

func (s *State) protonReleaseRowView(c *ui.Context, rel proton.Release, searchDirs []string, managedDir string) {
	t := c.Theme()
	installedPath := proton.FindInstalledPath(searchDirs, rel)
	installed := installedPath != ""
	isManaged := installed && proton.IsManagedPath(managedDir, installedPath)
	task := s.protonMgr.tasks[releaseTaskKey(rel)]

	ui.Column(c.Key(releaseTaskKey(rel))).FillWidth().Padding(10, 12).Gap(6).Radius(t.Radius).Border(1, t.Border).Background(t.Background).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, rel.DisplayName).FontSize(13).FontWeight(600)
					if isManaged {
						ui.Badge(c, "已安装")
					} else if installed {
						ui.Badge(c, "外部已安装")
					}
				})

				meta := rel.AssetName
				if !rel.PublishedAt.IsZero() {
					meta = rel.PublishedAt.Local().Format("2006-01-02") + " | " + formatByteSize(rel.AssetSize)
				} else if rel.AssetSize > 0 {
					meta = formatByteSize(rel.AssetSize)
				}
				ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})

			switch {
			case task != nil:
				if ui.Button(c, "取消").Clicked() {
					task.cancel()
				}
			case isManaged:
				if ui.Button(c, "删除").Clicked() {
					s.removeManagedProton(installedPath, rel.DisplayName)
				}
			case installed:
				ui.Text(c, "外部目录").FontSize(11).TextColor(t.TextMuted)
			default:
				if ui.Button(c, "下载").Clicked() {
					s.startDownloadRelease(rel)
				}
			}
		})

		if task != nil {
			s.protonTaskProgressView(c, task)
		}
	})
}

func (s *State) protonTaskProgressView(c *ui.Context, task *protonDownloadTask) {
	t := c.Theme()
	val := -1.0
	status := "准备下载..."
	if task.total > 0 {
		frac := float64(task.downloaded) / float64(task.total)
		if frac > 1 {
			frac = 1
		}
		val = frac
		status = fmt.Sprintf("%.0f%% (%s / %s)", frac*100, formatByteSize(task.downloaded), formatByteSize(task.total))
	} else if task.downloaded > 0 {
		status = fmt.Sprintf("已下载 %s...", formatByteSize(task.downloaded))
	}
	if task.total > 0 && task.downloaded >= task.total {
		status = "正在解压安装..."
		val = -1
	}

	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Progress(c, val).FillWidth()
		ui.Text(c, status).FontSize(11).TextColor(t.TextMuted)
	})
}

func formatByteSize(n int64) string {
	if n <= 0 {
		return "未知大小"
	}
	const mb = 1024 * 1024
	const kb = 1024
	if n >= mb {
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	}
	if n >= kb {
		return fmt.Sprintf("%.0f KB", float64(n)/float64(kb))
	}
	return fmt.Sprintf("%d B", n)
}

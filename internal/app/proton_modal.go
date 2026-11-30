package app

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"coco-launcher/internal/proton"
)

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

			labels := make([]string, len(proton.Variants))
			for i, v := range proton.Variants {
				labels[i] = v.Label
			}
			if ui.Segmented(c, &s.protonMgr.tabIndex, labels...).FillEqually().Changed() {
				s.ensureVariantLoaded(s.protonMgr.activeKind())
			}

			s.protonLatestCardView(c, spec, managedDir)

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
					if s.settings.open {
						extraDirs = s.settings.draft.ProtonSearchDirs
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
		frac := min(1, float64(task.downloaded)/float64(task.total))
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

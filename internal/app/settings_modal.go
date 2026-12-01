package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"coco-launcher/internal/applog"
	"coco-launcher/internal/config"
)

// Version is the application version shown in settings; overridden via -ldflags during release builds.
var Version = "0.1.0"

const repoURL = "https://github.com/BaoPaper/coco-launcher"

func (s *State) settingsModalView(c *ui.Context) {
	t := c.Theme()
	ui.Modal(c, &s.settings.open, func() {
		protonOpts := s.protonOptions()
		choice := s.protonLabelForPath(s.settings.draft.DefaultProtonPath)
		badgeText, hasBadge := s.hasProtonUpdateBadge()

		ui.Column(c).Width(580).Gap(14).Children(func() {
			ui.Text(c, "全局设置").FontSize(17).Bold()

			ui.Scroll(c).TrackScroll(&s.settings.scroll).FillWidth().MaxHeight(460).Gap(12).Children(func() {
				ui.Column(c).FillWidth().Padding(14).Gap(10).Radius(t.Radius).Border(1, t.Border).Background(t.Surface).Children(func() {
					ui.Text(c, "开关与默认策略").FontSize(13).FontWeight(600)
					ui.Form(c, func() {
						ui.Field(c, "自动更新 Proton", func() {
							ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Switch(c, &s.settings.draft.AutoUpdateProton)
								ui.Text(c, "启动时与运行 Latest 版本前自动检查更新 (DW / GE)").FontSize(12).TextColor(t.TextMuted).Grow(1)
							})
						})

						s.sandboxFieldView(c, "默认沙盒隔离", "默认启用沙盒隔离", &s.settings.draft.DefaultSandbox, false)
					}).FillWidth()
				})

				ui.Column(c).FillWidth().Padding(14).Gap(10).Radius(t.Radius).Border(1, t.Border).Background(t.Surface).Children(func() {
					ui.Text(c, "游戏列表").FontSize(13).FontWeight(600)
					ui.Form(c, func() {
						ui.Field(c, "排序方式", func() {
							sortIdx := s.settings.draft.GameSortIndex()
							ui.Column(c).FillWidth().Gap(6).Children(func() {
								if ui.Segmented(c, &sortIdx, config.SortLabels()...).FillEqually().Changed() {
									s.settings.draft.SetGameSortByIndex(sortIdx)
								}
								ui.Text(c, s.settings.draft.GameSortMeta().Description).FontSize(12).TextColor(t.TextMuted)
							})
						})
					}).FillWidth()
				})

				ui.Column(c).FillWidth().Padding(14).Gap(10).Radius(t.Radius).Border(1, t.Border).Background(t.Surface).Children(func() {
					ui.Text(c, "路径与 Proton 目录").FontSize(13).FontWeight(600)
					ui.Form(c, func() {
						ui.Field(c, "默认 Proton", func() {
							ui.Column(c).FillWidth().Gap(4).Children(func() {
								ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
									if ui.Select(c, &choice, protonOpts).Grow(1).Changed() {
										if p, ok := s.protonPathForLabel(choice); ok {
											s.settings.draft.DefaultProtonPath = p
										}
									}
									if ui.Button(c, "重新扫描").Clicked() {
										s.rescanProtonsWith(s.settings.draft.ProtonSearchDirs...)
										s.settings.scanHint = fmt.Sprintf("已发现 %d 个本地 Proton", len(s.protons))
									}
									mgrLabel := "管理 / 下载"
									if hasBadge {
										mgrLabel = "管理 (" + badgeText + ")"
									}
									if ui.Button(c, mgrLabel).Clicked() {
										s.openProtonManager()
									}
								})
								if s.settings.scanHint != "" {
									ui.Text(c, s.settings.scanHint).FontSize(11).TextColor(t.TextMuted)
								}
							})
						})

						ui.Field(c, "默认前缀目录", func() {
							ui.Row(c).FillWidth().Gap(8).Children(func() {
								ui.TextInput(c, &s.settings.draft.DefaultPrefixDir).Placeholder("~/.coco-launcher/prefixes").Grow(1)
								if ui.Button(c, "浏览...").Clicked() {
									s.pickDir("选择默认前缀存放目录", s.settings.draft.DefaultPrefixDir, func(path string) {
										s.settings.draft.DefaultPrefixDir = path
									})
								}
							})
						})

						ui.Field(c, "额外搜索目录", func() {
							ui.Column(c).FillWidth().Gap(6).Children(func() {
								removeIdx := -1
								for i, dirVal := range s.settings.draft.ProtonSearchDirs {
									ui.Row(c.Key(fmt.Sprintf("scan-%d-%s", i, dirVal))).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
										ui.Text(c, dirVal).Font("monospace").FontSize(12).Grow(1).SingleLine()
										if ui.Button(c, "删除").Clicked() {
											removeIdx = i
										}
									})
								}
								if removeIdx >= 0 {
									s.settings.draft.ProtonSearchDirs = append(
										s.settings.draft.ProtonSearchDirs[:removeIdx],
										s.settings.draft.ProtonSearchDirs[removeIdx+1:]...,
									)
									s.rescanProtonsWith(s.settings.draft.ProtonSearchDirs...)
								}

								ui.Row(c).FillWidth().Gap(8).Children(func() {
									ui.TextInput(c, &s.settings.newScanDir).Placeholder("/path/to/compatibilitytools").Grow(1)
									if p := strings.TrimSpace(s.settings.newScanDir); p != "" {
										if ui.Button(c, "添加").Clicked() {
											s.addDraftSearchDir(p)
											s.settings.newScanDir = ""
										}
									} else if ui.Button(c, "浏览...").Clicked() {
										s.pickDir("添加 Proton 搜索目录", "", func(path string) {
											s.addDraftSearchDir(path)
										})
									}
								})
							})
						})
					}).FillWidth()
				})
			})

			ui.Divider(c)

			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ver := "v" + strings.TrimPrefix(Version, "v")
				versionLink := ui.Link(c, ver, "").FontSize(12).Tooltip(repoURL)
				if versionLink.Clicked() {
					c.OpenURLThen(repoURL, func(err error) {
						if err != nil {
							applog.Errorf("app", "open repository url %s failed: %v", repoURL, err)
							s.notifyErr(fmt.Sprintf("打开浏览器失败: %v", err))
						}
					})
				}
				ui.Spacer(c)
				if ui.Button(c, "取消").Clicked() {
					s.settings.open = false
					s.rescanProtons()
				}
				if ui.PrimaryButton(c, "保存设置").Clicked() {
					s.saveSettings()
				}
			})
		})
	})
}

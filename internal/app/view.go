package app

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"coco-launcher/internal/config"
	"coco-launcher/internal/proton"
)

func (s *State) view(c *ui.Context) {
	t := c.Theme()

	if s.pendingToast != "" {
		if s.pendingToastErr {
			c.AddToast(ui.Toast{Title: s.pendingToast, Type: "error"})
		} else {
			c.Toast(s.pendingToast)
		}
		s.pendingToast = ""
		s.pendingToastErr = false
	}

	ui.Column(c).Fill().Background(t.Background).Children(func() {
		ui.Split(c, &s.sidebarWidth, func() {
			s.sidebarView(c)
		}, func() {
			s.mainPaneView(c)
		}).SplitReset(245).Fill()
	})

	s.editGameModalView(c)
	s.settingsModalView(c)
	s.logsModalView(c)
	s.previewModalView(c)

	if g := s.selectedGame(); g != nil {
		msg := fmt.Sprintf("确定要移除「%s」吗？这不会删除磁盘上的游戏文件或 Wine 前缀。", g.Name)
		if ui.AlertDialog(c, &s.confirmDelete, "移除游戏", msg, "取消", "移除") == 1 {
			s.deleteSelectedGame()
		}
	} else {
		s.confirmDelete = false
	}
}

func (s *State) sidebarView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Background(t.Surface).BorderWidth(0, 1, 0, 0).BorderColor(t.Border).Children(func() {
		// Minimal header.
		ui.Row(c).Padding(14, 14, 10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			if s.appSVG != nil {
				ui.Image(c, s.appSVG).Size(22, 22).Fit(ui.Contain)
			}
			ui.Text(c, "Coco").FontSize(16).Bold().Grow(1)
			if ui.PrimaryButton(c, "+ 新增").Padding(5, 10).Clicked() {
				s.openAddGame()
			}
		})

		// Search box.
		ui.Box(c).Padding(0, 14, 10, 14).Children(func() {
			ui.TextInput(c, &s.searchQuery).Placeholder("搜索游戏...").FillWidth()
		})

		ui.Divider(c)

		// Clean game list with icons.
		ui.Scroll(c).TrackScroll(&s.listScroll).Grow(1).Padding(8).Gap(4).Children(func() {
			q := strings.ToLower(strings.TrimSpace(s.searchQuery))
			shown := 0
			for i := range s.games {
				g := s.games[i]
				if q != "" && !strings.Contains(strings.ToLower(g.Name), q) && !strings.Contains(strings.ToLower(g.ID), q) {
					continue
				}
				shown++
				selected := g.ID == s.selectedID
				running := s.runner.IsRunning(g.ID)

				row := ui.ButtonBase(c.Key(g.ID)).FillWidth().Padding(8, 10).Radius(t.Radius).Gap(10).AlignItems(ui.Center)
				if selected {
					row.Background(t.Accent).TextColor(t.AccentText)
				} else {
					row.Background(ui.Transparent)
				}
				row.Children(func() {
					s.gameIconBox(c, g, 28, 7)

					ui.Text(c, fallback(g.Name, "未命名")).Grow(1).SingleLine().FontWeight(600).
						TextColor(ternaryColor(selected, t.AccentText, t.Text))

					if running {
						ui.Badge(c, "运行中")
					} else if short := config.FormatPlayTimeShort(g.PlayTimeSeconds); short != "" {
						lbl := ui.Text(c, short).FontSize(11)
						if selected {
							lbl.TextColor(t.AccentText)
						} else {
							lbl.TextColor(t.TextMuted)
						}
					}
				})
				if row.Clicked() {
					s.selectedID = g.ID
				}
			}

			if shown == 0 {
				ui.Column(c).Padding(20, 8).AlignItems(ui.Center).Children(func() {
					msg := "暂无游戏，点击右上角「+ 新增」"
					if len(s.games) > 0 {
						msg = "无匹配游戏"
					}
					ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted)
				})
			}
		})

		ui.Divider(c)

		// Footer settings trigger.
		ui.Box(c).Padding(10, 14).Children(func() {
			if ui.Button(c, "全局设置").FillWidth().Clicked() {
				s.openSettings()
			}
		})
	})
}

func (s *State) mainPaneView(c *ui.Context) {
	g := s.selectedGame()
	if g == nil {
		s.emptyStateView(c)
		return
	}
	s.gameOverviewView(c, g)
}

func (s *State) emptyStateView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Gap(14).Padding(32).Children(func() {
		if s.appSVG != nil {
			ui.Image(c, s.appSVG).Size(72, 72).Fit(ui.Contain)
		}
		ui.Text(c, "Coco").FontSize(26).Bold()
		ui.Text(c, "轻量化 Proton 游戏启动器 · 原生 bubblewrap 沙盒隔离").TextColor(t.TextMuted)
		ui.Row(c).Gap(10).Children(func() {
			if ui.PrimaryButton(c, "+ 添加第一个游戏").Padding(8, 16).Clicked() {
				s.openAddGame()
			}
			if ui.Button(c, "全局设置").Padding(8, 16).Clicked() {
				s.openSettings()
			}
		})
	})
}

func (s *State) gameOverviewView(c *ui.Context, g *config.Game) {
	t := c.Theme()
	running := s.runner.IsRunning(g.ID)
	session := s.runner.SessionElapsed(g.ID)
	if running {
		// Refresh elapsed session timer once per second while running.
		c.After(time.Second)
	}

	totalPlay := config.FormatPlayTime(g.PlayTimeSeconds + int64(session.Seconds()))
	lastPlayed := "尚未游玩"
	if !g.LastPlayedAt.IsZero() {
		lastPlayed = formatLastPlayed(g.LastPlayedAt)
	}

	ui.Scroll(c.Key(g.ID)).TrackScroll(&s.detailScroll).Fill().Padding(24, 28).Gap(16).Children(func() {
		// Hero card: Identity, live status, stat tiles, and primary/secondary actions.
		ui.Column(c).FillWidth().Padding(22, 24).Gap(18).Radius(14).
			Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Row(c).FillWidth().Gap(18).AlignItems(ui.Center).Children(func() {
				s.gameIconBox(c, *g, 76, 18)

				ui.Column(c).Grow(1).Gap(10).Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
						ui.Text(c, fallback(g.Name, "未命名游戏")).FontSize(24).Bold().SingleLine()
						if running {
							pillText := "运行中"
							if session > 0 {
								pillText = fmt.Sprintf("运行中 · %s", formatClockDuration(session))
							}
							ui.Box(c).Padding(3, 10).Radius(999).
								Background(t.Success.Alpha(0.14)).Border(1, t.Success.Alpha(0.35)).Children(func() {
								ui.Text(c, pillText).FontSize(11).FontWeight(600).TextColor(t.Success)
							})
						}
						if g.Sandbox.Enabled {
							ui.Badge(c, "bwrap 沙盒")
						}
						if g.MangoHud.Enabled {
							ui.Badge(c, "MangoHud")
						}
					})

					ui.Row(c).FillWidth().Gap(10).Wrap().Children(func() {
						s.statTile(c, "累计游玩", totalPlay)
						s.statTile(c, "上次游玩", lastPlayed)
						s.statTile(c, "Proton 版本", protonDisplayName(g.ProtonPath))
					})
				})
			})

			ui.Divider(c)

			// Action bar: Primary CTA on left, configuration & secondary menu on right.
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
				if running {
					stopBtn := ui.ButtonBase(c).Padding(9, 20).Radius(9).Gap(8).AlignItems(ui.Center).
						Background(t.Danger).TextColor(t.AccentText)
					if stopBtn.Pressed() {
						stopBtn.Background(t.Danger.Mix(ui.Color{A: 255}, 0.2))
					} else if stopBtn.Hovered() {
						stopBtn.Background(t.Danger.Mix(ui.Color{A: 255}, 0.1))
					}
					stopBtn.Children(func() {
						if s.icons.stop != nil {
							ui.Icon(c, s.icons.stop).Size(14, 14).TextColor(t.AccentText)
						}
						ui.Text(c, "停止游戏").FontSize(14).FontWeight(600).TextColor(t.AccentText)
					})
					if stopBtn.Clicked() {
						s.stopGame(g)
					}
				} else {
					playBtn := ui.PrimaryButton(c, "").Padding(9, 22).Radius(9).Gap(8)
					playBtn.Children(func() {
						if s.icons.play != nil {
							ui.Icon(c, s.icons.play).Size(14, 14)
						}
						ui.Text(c, "启动游戏").FontSize(14).FontWeight(600)
					})
					if playBtn.Clicked() {
						s.launchGame(g)
					}
				}

				ui.Spacer(c)

				editBtn := ui.Button(c, "").Padding(9, 14).Radius(9).Gap(6)
				editBtn.Children(func() {
					if s.icons.sliders != nil {
						ui.Icon(c, s.icons.sliders).Size(14, 14).TextColor(t.TextMuted)
					}
					ui.Text(c, "编辑配置").FontSize(13).FontWeight(500)
				})
				if editBtn.Clicked() {
					s.openEditGame(g)
				}

				ui.PopoverMenuButton(c, "更多操作", func(m *ui.Menu) {
					s.buildGameActionMenu(c, m, g, running)
				}).Padding(9, 14).Radius(9).FontSize(13)
			})
		})

		// Read-only overview card: core execution environment.
		ui.Column(c).FillWidth().Padding(18, 22).Gap(12).Radius(12).
			Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Text(c, "运行概览").FontSize(13).FontWeight(600).TextColor(t.TextMuted)

			s.summaryRow(c, "可执行文件", fallback(g.ExePath, "未设置（请点击「编辑配置」）"), true)
			s.summaryRow(c, "Proton 路径", fallback(g.ProtonPath, "未设置"), true)
			s.summaryRow(c, "Wine 前缀", fallback(g.PrefixPath, "未设置"), true)
			s.summaryRow(c, "GAMEID", fallback(g.GameID, "umu-default"), true)
			if strings.TrimSpace(g.WorkDir) != "" {
				s.summaryRow(c, "工作目录", g.WorkDir, true)
			}
		})

		// Read-only overview card: isolation, overlay & launch options.
		ui.Column(c).FillWidth().Padding(18, 22).Gap(12).Radius(12).
			Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Text(c, "沙盒与增强配置").FontSize(13).FontWeight(600).TextColor(t.TextMuted)

			s.summaryRow(c, "沙盒隔离", sandboxSummary(g), false)
			if g.Sandbox.Enabled && strings.TrimSpace(g.Sandbox.GameDir) != "" {
				s.summaryRow(c, "游戏挂载目录", g.Sandbox.GameDir, true)
			}
			if g.Sandbox.Enabled && strings.TrimSpace(g.BwrapArgs) != "" {
				s.summaryRow(c, "额外 bwrap", g.BwrapArgs, true)
			}
			s.summaryRow(c, "MangoHud", g.MangoHud.Summary(), false)
			if strings.TrimSpace(g.Args) != "" {
				s.summaryRow(c, "游戏参数", g.Args, true)
			}
			if strings.TrimSpace(g.LaunchOptions) != "" {
				s.summaryRow(c, "启动选项", g.LaunchOptions, true)
			}
		})
	})
}

type wineToolSpec struct {
	Label    string
	Subtitle string
	Args     []string
	Icon     func(ic appIcons) *mygo.MenuIcon
}

var winePrefixTools = []wineToolSpec{
	{Label: "打开文件管理器", Subtitle: "winefile · 浏览前缀虚拟驱动器与目录", Args: []string{"winefile"}, Icon: func(ic appIcons) *mygo.MenuIcon { return ic.mFolder }},
	{Label: "Wine 设置", Subtitle: "winecfg · Windows 版本与 DLL 覆盖", Args: []string{"winecfg"}, Icon: func(ic appIcons) *mygo.MenuIcon { return ic.mWrench }},
	{Label: "注册表编辑器", Subtitle: "regedit · 查看与修改前缀注册表", Args: []string{"regedit"}, Icon: func(ic appIcons) *mygo.MenuIcon { return ic.mLayers }},
	{Label: "任务管理器", Subtitle: "taskmgr · 查看并结束前缀内进程", Args: []string{"taskmgr"}, Icon: func(ic appIcons) *mygo.MenuIcon { return ic.mActivity }},
	{Label: "程序卸载", Subtitle: "uninstaller · 管理前缀已安装程序", Args: []string{"uninstaller"}, Icon: func(ic appIcons) *mygo.MenuIcon { return ic.mBox }},
	{Label: "控制面板", Subtitle: "control · 打开 Wine 控制面板", Args: []string{"control"}, Icon: func(ic appIcons) *mygo.MenuIcon { return ic.mSliders }},
	{Label: "命令提示符", Subtitle: "wineconsole cmd · 在前缀内打开控制台", Args: []string{"wineconsole", "cmd"}, Icon: func(ic appIcons) *mygo.MenuIcon { return ic.mTerminal }},
}

func (s *State) buildGameActionMenu(c *ui.Context, m *ui.Menu, g *config.Game, running bool) {
	t := c.Theme()
	m.MaxWidth(300)

	logLabel := "查看运行日志"
	if n := len(s.runner.Logs(g.ID)); n > 0 {
		logLabel = fmt.Sprintf("查看运行日志 (%d)", n)
	}
	if m.Item(logLabel).Icon(s.icons.mTerminal).Chosen() {
		s.logsOpen = true
	}
	if m.Item("预览启动命令").Icon(s.icons.mCode).Chosen() {
		s.openPreview(g)
	}
	if m.Item("导出桌面快捷方式 (.desktop)").Icon(s.icons.mExport).Chosen() {
		s.exportDesktop(g)
	}

	m.Separator()

	m.Submenu("Wine 前缀工具", func(sub *ui.Menu) {
		sub.MaxWidth(310)
		for _, tool := range winePrefixTools {
			it := sub.Item(tool.Label).Subtitle(tool.Subtitle).Icon(tool.Icon(s.icons)).Disabled(running)
			if running {
				it.Tooltip("游戏运行中，暂无法启动前缀工具")
			}
			if it.Chosen() {
				s.launchGame(g, tool.Args...)
			}
		}
	}).Icon(s.icons.mWrench)

	m.Submenu("复制路径", func(sub *ui.Menu) {
		if sub.Item("复制可执行文件路径").Icon(s.icons.mCopy).Disabled(strings.TrimSpace(g.ExePath) == "").Chosen() {
			s.copyToClipboard(g.ExePath, "已复制可执行文件路径")
		}
		if sub.Item("复制 Wine 前缀路径").Icon(s.icons.mCopy).Disabled(strings.TrimSpace(g.PrefixPath) == "").Chosen() {
			s.copyToClipboard(g.PrefixPath, "已复制 Wine 前缀路径")
		}
	}).Icon(s.icons.mCopy)

	m.Separator()

	if m.Item("移除游戏...").Icon(s.icons.mTrash).IconColor(t.Danger).Chosen() {
		s.confirmDelete = true
	}
}

func (s *State) statTile(c *ui.Context, label, value string) {
	t := c.Theme()
	ui.Column(c).Padding(7, 11).Gap(2).Radius(8).
		Background(t.Background).Border(1, t.Border).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, value).FontSize(13).FontWeight(600).SingleLine()
	})
}

func (s *State) summaryRow(c *ui.Context, label, value string, mono bool) {
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Width(104).FontSize(13).TextColor(t.TextMuted)
		txt := ui.Text(c, value).Grow(1).SingleLine()
		if mono {
			txt.Font("monospace").FontSize(12)
		} else {
			txt.FontSize(13)
		}
	})
}

func (s *State) gameIconBox(c *ui.Context, g config.Game, size, radius float32) {
	t := c.Theme()
	if bmp := s.iconForGame(g); bmp != nil {
		ui.Image(c, bmp).Size(size, size).Fit(ui.Contain).Radius(radius)
		return
	}
	ch := "?"
	if name := strings.TrimSpace(g.Name); name != "" {
		r, _ := utf8.DecodeRuneInString(name)
		ch = strings.ToUpper(string(r))
	}
	ui.Box(c).Size(size, size).Radius(radius).Center().
		Background(t.SurfaceHover).Border(1, t.Border).Children(func() {
		ui.Text(c, ch).FontSize(size * 0.42).Bold().TextColor(t.Text)
	})
}

func (s *State) editGameModalView(c *ui.Context) {
	t := c.Theme()
	ui.Modal(c, &s.editOpen, func() {
		title := "编辑游戏配置"
		if s.editIsNew {
			title = "添加游戏"
		}

		ui.Column(c).Width(580).Gap(14).Children(func() {
			ui.Text(c, title).FontSize(17).Bold()

			ui.Scroll(c).TrackScroll(&s.editScroll).FillWidth().MaxHeight(450).Padding(0, 4, 0, 0).Gap(12).Children(func() {
				ui.Form(c, func() {
					ui.Field(c, "游戏名称", func() {
						if ui.TextInput(c, &s.draft.Name).Placeholder("输入游戏名称").FillWidth().Changed() {
							s.syncDraftPrefixFromName()
						}
					})

					ui.Field(c, "可执行文件", func() {
						ui.Row(c).FillWidth().Gap(8).Children(func() {
							ui.TextInput(c, &s.draft.ExePath).Placeholder("/path/to/game.exe").Grow(1)
							if ui.Button(c, "浏览...").Clicked() {
								s.pickFile("选择游戏可执行文件", s.draft.ExePath, []mygo.FileFilter{
									{Name: "Windows 可执行文件", Extensions: []string{"exe", "bat", "msi"}},
									{Name: "所有文件", Extensions: []string{"*"}},
								}, func(path string) {
									s.draft.ExePath = path
									if strings.TrimSpace(s.draft.Name) == "" || s.draft.Name == "新游戏" {
										base := filepath.Base(path)
										s.draft.Name = strings.TrimSuffix(base, filepath.Ext(base))
										s.syncDraftPrefixFromName()
									}
									if strings.TrimSpace(s.draft.IconPath) == "" {
										s.extractIconForDraft(path, true)
									}
								})
							}
						})
					})

					ui.Field(c, "游戏图标", func() {
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							s.gameIconBox(c, s.draft, 32, 8)
							if ui.Button(c, "从 exe 提取").Clicked() {
								s.extractIconForDraft(s.draft.ExePath, false)
							}
							if ui.Button(c, "选择图片...").Clicked() {
								s.pickFile("选择游戏图标", s.draft.IconPath, []mygo.FileFilter{
									{Name: "图片文件", Extensions: []string{"png", "jpg", "jpeg", "webp", "bmp"}},
								}, func(path string) {
									s.draft.IconPath = path
									s.loadBitmap(path)
								})
							}
							if s.draft.IconPath != "" {
								if ui.Button(c, "清除").Clicked() {
									s.draft.IconPath = ""
								}
							}
						})
					})

					protonOpts := s.protonOptions()
					choice := s.protonLabelForPath(s.draft.ProtonPath)
					var protonWarn string
					if strings.TrimSpace(s.draft.ProtonPath) != "" {
						if err := proton.Validate(s.draft.ProtonPath); err != nil {
							protonWarn = err.Error()
						}
					}

					ui.Field(c, "Proton 版本", func() {
						ui.Column(c).FillWidth().Gap(6).Children(func() {
							ui.Row(c).FillWidth().Gap(8).Children(func() {
								if ui.Select(c, &choice, protonOpts).Grow(1).Changed() {
									if p, ok := s.protonPathForLabel(choice); ok {
										s.draft.ProtonPath = p
									}
								}
								if ui.Button(c, "浏览...").Clicked() {
									s.pickDir("选择 Proton 目录", s.draft.ProtonPath, func(path string) {
										s.draft.ProtonPath = path
									})
								}
							})
							if choice == customProtonLabel {
								ui.TextInput(c, &s.draft.ProtonPath).Placeholder("/path/to/Proton").FillWidth()
							}
						})
					}).Error(protonWarn)

					ui.Field(c, "Wine 前缀", func() {
						ui.Row(c).FillWidth().Gap(8).Children(func() {
							if ui.TextInput(c, &s.draft.PrefixPath).Placeholder("/path/to/prefix").Grow(1).Changed() {
								s.draftPrefixAuto = false
							}
							if ui.Button(c, "浏览...").Clicked() {
								s.pickDir("选择 Wine 前缀目录", s.draft.PrefixPath, func(path string) {
									s.draft.PrefixPath = path
									s.draftPrefixAuto = false
								})
							}
							if ui.Button(c, "创建").Clicked() {
								s.createDraftPrefixDir()
							}
						})
					})

					ui.Field(c, "沙盒 (bwrap)", func() {
						ui.Column(c).FillWidth().Gap(6).Children(func() {
							ui.Row(c).Gap(14).AlignItems(ui.Center).Wrap().Children(func() {
								ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
									ui.Switch(c, &s.draft.Sandbox.Enabled).Label("启用 bwrap")
									ui.Text(c, "启用沙盒").FontSize(13)
								})
								if s.draft.Sandbox.Enabled {
									ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
										ui.Switch(c, &s.draft.Sandbox.IsolateHome).Label("隔离 HOME")
										ui.Text(c, "隔离 $HOME").FontSize(13)
									})
									ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
										ui.Switch(c, &s.draft.Sandbox.DisableNetwork).Label("断网")
										ui.Text(c, "断网").FontSize(13)
									})
								}
							})
							if s.draft.Sandbox.Enabled {
								ui.TextInput(c, &s.draft.BwrapArgs).
									Placeholder("额外 bwrap 参数（可选），如 --ro-bind /data /data").FillWidth()
							}
						})
					})
				}).FillWidth()

				// Compact collapsible advanced toggle.
				ui.Row(c).FillWidth().Padding(4, 0).Children(func() {
					lbl := "展开更多选项 (启动选项 / MangoHud / GAMEID / 目录)"
					if s.editShowAdvanced {
						lbl = "收起更多选项"
					}
					if ui.Button(c, lbl).FontSize(12).Clicked() {
						s.editShowAdvanced = !s.editShowAdvanced
					}
				})

				if s.editShowAdvanced {
					ui.Form(c, func() {
						ui.Field(c, "游戏参数", func() {
							ui.TextInput(c, &s.draft.Args).Placeholder("可选，传给 .exe 的命令行参数，如 -popupwindow").FillWidth()
						})
						ui.Field(c, "启动选项", func() {
							ui.TextInput(c, &s.draft.LaunchOptions).
								Placeholder("可选，环境变量或 %command% 包装，如 PROTON_LOG=1").FillWidth()
						}).Description("支持 KEY=VAL 环境变量及 wrapper %command% args 包装语法。")
						s.mangoHudFieldView(c)
						ui.Field(c, "GAMEID", func() {
							ui.TextInput(c, &s.draft.GameID).Placeholder("umu-default").FillWidth()
						})
						ui.Field(c, "工作目录", func() {
							ui.TextInput(c, &s.draft.WorkDir).Placeholder("留空默认 .exe 所在目录").FillWidth()
						})
						ui.Field(c, "游戏挂载目录", func() {
							ui.TextInput(c, &s.draft.Sandbox.GameDir).Placeholder("留空默认 .exe 所在目录").FillWidth()
						})
					}).FillWidth()
				}
			})

			ui.Divider(c)

			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				if !s.editIsNew {
					if ui.Button(c, "移除游戏").TextColor(t.Danger).Clicked() {
						s.editOpen = false
						s.confirmDelete = true
					}
				}
				ui.Spacer(c)
				if ui.Button(c, "取消").Clicked() {
					s.editOpen = false
				}
				if ui.PrimaryButton(c, "保存").Disabled(strings.TrimSpace(s.draft.ExePath) == "").Clicked() {
					s.saveDraftGame()
				}
			})
		})
	})
}

func (s *State) settingsModalView(c *ui.Context) {
	t := c.Theme()
	ui.Modal(c, &s.settingsOpen, func() {
		protonOpts := s.protonOptions()
		choice := s.protonLabelForPath(s.draftCfg.DefaultProtonPath)

		ui.Column(c).Width(560).Gap(14).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, "全局设置").FontSize(17).Bold()
				ui.Text(c, fmt.Sprintf("数据目录：%s", s.store.Dir)).FontSize(11).TextColor(t.TextMuted)
			})

			ui.Scroll(c).TrackScroll(&s.cfgScroll).FillWidth().MaxHeight(420).Gap(12).Children(func() {
				ui.Form(c, func() {
					ui.Field(c, "默认 Proton", func() {
						ui.Column(c).FillWidth().Gap(6).Children(func() {
							ui.Row(c).FillWidth().Gap(8).Children(func() {
								if ui.Select(c, &choice, protonOpts).Grow(1).Changed() {
									if p, ok := s.protonPathForLabel(choice); ok {
										s.draftCfg.DefaultProtonPath = p
									}
								}
								if ui.Button(c, "重新扫描").Clicked() {
									s.rescanProtons()
									s.notify(fmt.Sprintf("已发现 %d 个本地 Proton", len(s.protons)))
								}
							})
							ui.Row(c).FillWidth().Gap(8).Children(func() {
								ui.TextInput(c, &s.draftCfg.DefaultProtonPath).Placeholder("/path/to/Proton").Grow(1)
								if ui.Button(c, "浏览...").Clicked() {
									s.pickDir("选择默认 Proton 目录", s.draftCfg.DefaultProtonPath, func(path string) {
										s.draftCfg.DefaultProtonPath = path
									})
								}
							})
						})
					})

					ui.Field(c, "默认前缀目录", func() {
						ui.Row(c).FillWidth().Gap(8).Children(func() {
							ui.TextInput(c, &s.draftCfg.DefaultPrefixDir).Placeholder("~/.coco-launcher/prefixes").Grow(1)
							if ui.Button(c, "浏览...").Clicked() {
								s.pickDir("选择默认前缀存放目录", s.draftCfg.DefaultPrefixDir, func(path string) {
									s.draftCfg.DefaultPrefixDir = path
								})
							}
						})
					})

					ui.Field(c, "默认沙盒策略", func() {
						ui.Row(c).Gap(14).AlignItems(ui.Center).Wrap().Children(func() {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Switch(c, &s.draftCfg.DefaultSandbox.Enabled).Label("默认启用 bwrap")
								ui.Text(c, "启用 bwrap").FontSize(13)
							})
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Switch(c, &s.draftCfg.DefaultSandbox.IsolateHome).Label("默认隔离 HOME")
								ui.Text(c, "隔离 $HOME").FontSize(13)
							})
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Switch(c, &s.draftCfg.DefaultSandbox.DisableNetwork).Label("默认断网")
								ui.Text(c, "断网").FontSize(13)
							})
						})
					})
				}).FillWidth()

				ui.Column(c).FillWidth().Padding(12).Gap(8).Radius(t.Radius).Border(1, t.Border).Background(t.Surface).Children(func() {
					ui.Text(c, "额外 Proton 搜索目录").FontSize(13).FontWeight(600)
					for i := range s.draftCfg.ProtonSearchDirs {
						idx := i
						dirVal := s.draftCfg.ProtonSearchDirs[idx]
						ui.Row(c.Key(fmt.Sprintf("scan-%d-%s", idx, dirVal))).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, dirVal).Font("monospace").FontSize(12).Grow(1).SingleLine()
							ui.Button(c, "删除").OnClick(func() {
								s.draftCfg.ProtonSearchDirs = append(s.draftCfg.ProtonSearchDirs[:idx], s.draftCfg.ProtonSearchDirs[idx+1:]...)
							})
						})
					}
					ui.Row(c).FillWidth().Gap(8).Children(func() {
						ui.TextInput(c, &s.newScanDir).Placeholder("/path/to/compatibilitytools").Grow(1)
						if ui.Button(c, "浏览...").Clicked() {
							s.pickDir("添加 Proton 搜索目录", s.newScanDir, func(path string) {
								s.draftCfg.ProtonSearchDirs = append(s.draftCfg.ProtonSearchDirs, path)
							})
						}
						if ui.Button(c, "添加").Clicked() {
							if p := strings.TrimSpace(s.newScanDir); p != "" {
								s.draftCfg.ProtonSearchDirs = append(s.draftCfg.ProtonSearchDirs, p)
								s.newScanDir = ""
							}
						}
					})
				})
			})

			ui.Divider(c)

			ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					s.settingsOpen = false
				}
				if ui.PrimaryButton(c, "保存设置").Clicked() {
					s.saveSettings()
				}
			})
		})
	})
}

func (s *State) logsModalView(c *ui.Context) {
	t := c.Theme()
	ui.Modal(c, &s.logsOpen, func() {
		g := s.selectedGame()
		var logs []string
		if g != nil {
			logs = s.runner.Logs(g.ID)
		}

		ui.Column(c).Width(680).Gap(12).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Textf(c, "运行日志 (%d 行)", len(logs)).FontSize(16).Bold().Grow(1)
				if ui.Button(c, "复制").Disabled(len(logs) == 0).Clicked() {
					s.copyToClipboard(strings.Join(logs, "\n"), "日志已复制到剪贴板")
				}
				if g != nil {
					if ui.Button(c, "清空").Disabled(len(logs) == 0).Clicked() {
						s.runner.ClearLogs(g.ID)
					}
				}
			})

			if s.logScroll.Y >= s.logScroll.MaxY {
				s.logScroll.Y = math.MaxFloat32
			}
			ui.Scroll(c).TrackScroll(&s.logScroll).FillWidth().Height(360).Padding(10).
				Radius(t.Radius).Background(t.Surface).Border(1, t.Border).Children(func() {
				if len(logs) == 0 {
					ui.Text(c, "暂无运行日志。").FontSize(12).TextColor(t.TextMuted)
				} else {
					ui.Text(c, strings.Join(logs, "\n")).Font("monospace").FontSize(12)
				}
			})

			ui.Row(c).Justify(ui.End).Children(func() {
				if ui.Button(c, "关闭").Clicked() {
					s.logsOpen = false
				}
			})
		})
	})
}

func (s *State) previewModalView(c *ui.Context) {
	t := c.Theme()
	ui.Modal(c, &s.previewOpen, func() {
		ui.Column(c).Width(640).Gap(12).Children(func() {
			ui.Text(c, "启动命令预览").FontSize(16).Bold()
			if s.previewErr != "" {
				ui.Text(c, s.previewErr).TextColor(t.Danger)
			} else {
				ui.TextArea(c, &s.previewCmd).ReadOnly(true).Font("monospace").FontSize(12).
					FillWidth().Height(190)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if s.previewErr == "" {
					if ui.PrimaryButton(c, "复制命令").Clicked() {
						s.copyToClipboard(s.previewCmd, "命令已复制到剪贴板")
					}
				}
				if ui.Button(c, "关闭").Clicked() {
					s.previewOpen = false
				}
			})
		})
	})
}

func protonDisplayName(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "未设置"
	}
	return filepath.Base(p)
}

func sandboxSummary(g *config.Game) string {
	if !g.Sandbox.Enabled {
		return "已关闭（直接通过 umu-run 启动）"
	}
	var parts []string
	parts = append(parts, "bwrap 已开启")
	if g.Sandbox.IsolateHome {
		parts = append(parts, "隔离 $HOME")
	}
	if g.Sandbox.DisableNetwork {
		parts = append(parts, "已断网")
	}
	if strings.TrimSpace(g.BwrapArgs) != "" {
		parts = append(parts, "含自定义参数")
	}
	return strings.Join(parts, " · ")
}

func formatClockDuration(d time.Duration) string {
	sec := int(d.Seconds())
	if sec < 0 {
		sec = 0
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func formatLastPlayed(ts time.Time) string {
	now := time.Now()
	y1, m1, d1 := now.Date()
	y2, m2, d2 := ts.Date()
	if y1 == y2 && m1 == m2 && d1 == d2 {
		return "今天 " + ts.Format("15:04")
	}
	return ts.Format("2006-01-02 15:04")
}

func fallback(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func ternaryColor(cond bool, a, b ui.Color) ui.Color {
	if cond {
		return a
	}
	return b
}

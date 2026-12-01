package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"coco-launcher/internal/proton"
	"coco-launcher/internal/sandbox"
)

func (s *State) editGameModalView(c *ui.Context) {
	t := c.Theme()
	ui.Modal(c, &s.edit.open, func() {
		title := "编辑游戏配置"
		if s.edit.isNew {
			title = "添加游戏"
		}

		ui.Column(c).Width(580).Gap(14).Children(func() {
			ui.Text(c, title).FontSize(17).Bold()

			ui.Scroll(c).TrackScroll(&s.edit.scroll).FillWidth().MaxHeight(450).Padding(0, 4, 0, 0).Gap(12).Children(func() {
				ui.Form(c, func() {
					ui.Field(c, "游戏名称", func() {
						if ui.TextInput(c, &s.edit.draft.Name).Placeholder("输入游戏名称").FillWidth().Changed() {
							s.syncDraftPrefixFromName()
						}
					})

					ui.Field(c, "可执行文件", func() {
						ui.Row(c).FillWidth().Gap(8).Children(func() {
							if ui.TextInput(c, &s.edit.draft.ExePath).Placeholder("/path/to/game.exe").Grow(1).Changed() {
								s.edit.exeErr = ""
							}
							if ui.Button(c, "浏览...").Clicked() {
								s.pickFile("选择游戏可执行文件", s.edit.draft.ExePath, []mygo.FileFilter{
									{Name: "Windows 可执行文件", Extensions: []string{"exe", "bat", "msi"}},
									{Name: "所有文件", Extensions: []string{"*"}},
								}, func(path string) {
									s.edit.draft.ExePath = path
									s.edit.exeErr = ""
									if strings.TrimSpace(s.edit.draft.Name) == "" || s.edit.draft.Name == "新游戏" {
										base := filepath.Base(path)
										s.edit.draft.Name = strings.TrimSuffix(base, filepath.Ext(base))
										s.syncDraftPrefixFromName()
									}
									if strings.TrimSpace(s.edit.draft.IconPath) == "" {
										s.extractIconForDraft(path, true)
									}
								})
							}
						})
					}).Error(s.edit.exeErr)

					ui.Field(c, "游戏图标", func() {
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							s.gameIconBox(c, s.edit.draft, 32, 8)
							if ui.Button(c, "从 exe 提取").Clicked() {
								s.extractIconForDraft(s.edit.draft.ExePath, false)
							}
							if ui.Button(c, "选择图片...").Clicked() {
								s.pickFile("选择游戏图标", s.edit.draft.IconPath, []mygo.FileFilter{
									{Name: "图片文件", Extensions: []string{"png", "jpg", "jpeg", "webp", "bmp"}},
								}, func(path string) {
									s.refreshIconBitmap(path)
									if s.loadBitmap(path) == nil {
										s.notifyErr("无法读取或解码所选图标文件")
										return
									}
									s.edit.draft.IconPath = path
								})
							}
							if s.edit.draft.IconPath != "" {
								if ui.Button(c, "清除").Clicked() {
									s.edit.draft.IconPath = ""
								}
							}
						})
					})

					protonOpts := s.protonOptions()
					choice := s.protonLabelForPath(s.edit.draft.ProtonPath)
					var protonWarn string
					if strings.TrimSpace(s.edit.draft.ProtonPath) != "" {
						if err := proton.Validate(s.edit.draft.ProtonPath); err != nil {
							protonWarn = err.Error()
						}
					}

					ui.Field(c, "Proton 版本", func() {
						ui.Row(c).FillWidth().Gap(8).Children(func() {
							if ui.Select(c, &choice, protonOpts).Grow(1).Changed() {
								if p, ok := s.protonPathForLabel(choice); ok {
									s.edit.draft.ProtonPath = p
								}
							}
							if ui.Button(c, "下载...").Clicked() {
								s.openProtonManager()
							}
						})
					}).Error(protonWarn)

					ui.Field(c, "Wine 前缀", func() {
						ui.Row(c).FillWidth().Gap(8).Children(func() {
							if ui.TextInput(c, &s.edit.draft.PrefixPath).Placeholder("/path/to/prefix").Grow(1).Changed() {
								s.edit.prefixAuto = false
							}
							if ui.Button(c, "浏览...").Clicked() {
								s.pickDir("选择 Wine 前缀目录", s.edit.draft.PrefixPath, func(path string) {
									s.edit.draft.PrefixPath = path
									s.edit.prefixAuto = false
								})
							}
						})
					})

					s.sandboxFieldView(c, "沙盒隔离", "启用沙盒隔离", &s.edit.draft.Sandbox, true)
				}).FillWidth()

				ui.Row(c).FillWidth().Padding(4, 0).Children(func() {
					lbl := "展开更多选项 (启动选项 / MangoHud / GAMEID / 目录)"
					if s.edit.showAdvanced {
						lbl = "收起更多选项"
					}
					if ui.Button(c, lbl).FontSize(12).Clicked() {
						s.edit.showAdvanced = !s.edit.showAdvanced
					}
				})

				if s.edit.showAdvanced {
					ui.Form(c, func() {
						ui.Field(c, "游戏参数", func() {
							ui.TextInput(c, &s.edit.draft.Args).Placeholder("可选，传给 .exe 的命令行参数，如 -popupwindow").FillWidth()
						})
						ui.Field(c, "启动选项", func() {
							ui.TextInput(c, &s.edit.draft.LaunchOptions).
								Placeholder("可选，环境变量或 %command% 包装，如 PROTON_LOG=1").FillWidth()
						}).Description("支持 KEY=VAL 环境变量及 wrapper %command% args 包装语法。")
						s.mangoHudFieldView(c, &s.edit.draft.MangoHud)
						ui.Field(c, "GAMEID", func() {
							ui.TextInput(c, &s.edit.draft.GameID).Placeholder("umu-default").FillWidth()
						})
						ui.Field(c, "游戏挂载目录", func() {
							ui.TextInput(c, &s.edit.draft.Sandbox.GameDir).Placeholder("留空默认 .exe 所在目录").FillWidth()
						}).Description("开启沙盒后挂载进容器的游戏读写目录（.exe 在子目录且需访问上层文件时填写）。")
						target := s.edit.draft.SandboxTarget()
						var workDirWarn string
						if sandbox.WorkDirOutsideGameMount(target) {
							workDirWarn = fmt.Sprintf(
								"当前工作目录不在沙盒游戏挂载目录（%s）内，请检查是否应留空此处并改填“游戏挂载目录”。",
								sandbox.EffectiveGameMountDir(target),
							)
						}
						ui.Field(c, "工作目录", func() {
							in := ui.TextInput(c, &s.edit.draft.WorkDir).Placeholder("留空默认 .exe 所在目录").FillWidth()
							if workDirWarn != "" {
								warn := ui.Text(c, workDirWarn).FontSize(t.FontSize - 1).TextColor(t.Warning)
								in.DescribedBy(warn)
							}
						}).Description("进程启动时的当前目录（一般留空）。")
					}).FillWidth()
				}
			})

			ui.Divider(c)

			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				if !s.edit.isNew {
					if ui.Button(c, "移除游戏").TextColor(t.Danger).Clicked() {
						s.edit.open = false
						s.aux.confirmDelete = true
					}
				}
				ui.Spacer(c)
				if ui.Button(c, "取消").Clicked() {
					s.edit.open = false
				}
				if ui.PrimaryButton(c, "保存").Clicked() {
					s.saveDraftGame()
				}
			})
		})
	})
}

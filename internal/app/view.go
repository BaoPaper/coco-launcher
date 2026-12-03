package app

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"coco-launcher/internal/config"
)

func (s *State) view(c *ui.Context) {
	t := c.Theme()

	if len(s.pendingToasts) > 0 {
		for _, toast := range s.pendingToasts {
			c.AddToast(toast)
		}
		s.pendingToasts = nil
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
	s.protonManagerModalView(c)
	s.logsModalView(c)
	s.previewModalView(c)

	if g := s.selectedGame(); g != nil {
		msg := fmt.Sprintf("确定要移除「%s」吗？这不会删除磁盘上的游戏文件或 Wine 前缀。", g.Name)
		if ui.AlertDialog(c, &s.aux.confirmDelete, "移除游戏", msg, "取消", "移除") == 1 {
			s.deleteSelectedGame()
		}
	} else {
		s.aux.confirmDelete = false
	}
}

func (s *State) sidebarView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Background(t.Surface).BorderWidth(0, 1, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Row(c).Padding(14, 14, 10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			if s.appSVG != nil {
				ui.Image(c, s.appSVG).Size(22, 22).Fit(ui.Contain)
			}
			ui.Text(c, "Coco").FontSize(16).Bold().Grow(1)
			if ui.PrimaryButton(c, "+ 新增").Padding(5, 10).Clicked() {
				s.openAddGame()
			}
		})

		ui.Box(c).Padding(0, 14, 10, 14).Children(func() {
			ui.TextInput(c, &s.searchQuery).Placeholder("搜索游戏...").FillWidth()
		})

		ui.Divider(c)

		q := strings.ToLower(strings.TrimSpace(s.searchQuery))
		visible := s.games
		if q != "" {
			visible = make([]config.Game, 0, len(s.games))
			for _, g := range s.games {
				if strings.Contains(strings.ToLower(g.Name), q) || strings.Contains(strings.ToLower(g.ID), q) {
					visible = append(visible, g)
				}
			}
		}

		if len(visible) == 0 {
			ui.Column(c).Grow(1).Padding(28, 16).AlignItems(ui.Center).Children(func() {
				msg := "暂无游戏，点击右上角「+ 新增」"
				if len(s.games) > 0 {
					msg = "无匹配游戏"
				}
				ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted)
			})
		} else {
			canReorder := s.cfg.EffectiveGameSort() == config.SortCustom && q == ""
			s.listState.Key = func(i int) any {
				if i < 0 || i >= len(visible) {
					return nil
				}
				return visible[i].ID
			}
			if canReorder {
				s.listState.Reorder = func(rows []int, to int) {
					if len(rows) == 1 {
						s.reorderGame(rows[0], to)
					}
				}
			} else {
				s.listState.Reorder = nil
			}

			var doubleClickLaunchID string
			ui.List(c, &s.listState, len(visible), func(i int) {
				g := visible[i]
				selected := g.ID == s.selectedID
				running := s.runner.IsRunning(g.ID)

				row := ui.ButtonBase(c.Key(g.ID)).FillWidth().Padding(8, 10).Radius(t.Radius).Gap(10).AlignItems(ui.Center)
				if selected {
					row.Background(t.Accent).TextColor(t.AccentText)
				} else {
					row.Background(ui.Transparent)
				}
				row.Children(func() {
					if canReorder && s.icons.grip != nil {
						gripColor := t.TextMuted.Alpha(0.7)
						if selected {
							gripColor = t.AccentText.Alpha(0.8)
						}
						ui.Icon(c, s.icons.grip).Size(12, 12).TextColor(gripColor)
					}
					s.gameIconBox(c, g, 28, 7)

					ui.Text(c, fallback(g.Name, "未命名")).Grow(1).SingleLine().FontWeight(600).
						TextColor(ternaryColor(selected, t.AccentText, t.Text))

					if running {
						ui.Badge(c, "运行中")
					} else if short := formatPlayTimeShort(g.PlayTimeSeconds); short != "" {
						lbl := ui.Text(c, short).FontSize(11)
						if selected {
							lbl.TextColor(t.AccentText)
						} else {
							lbl.TextColor(t.TextMuted)
						}
					}
				})
				if row.DoubleClicked() {
					if s.selectedID != g.ID {
						s.selectedID = g.ID
						s.detailScroll = ui.ScrollState{}
					}
					if !running && !s.isPreparingLaunch(g.ID) {
						doubleClickLaunchID = g.ID
					}
				} else if row.Clicked() && s.selectedID != g.ID {
					s.selectedID = g.ID
					s.detailScroll = ui.ScrollState{}
				}
			}).Grow(1).Padding(8).Gap(4)
			if doubleClickLaunchID != "" {
				s.launchGame(doubleClickLaunchID)
			}
		}

		ui.Divider(c)

		ui.Column(c).FillWidth().Padding(10, 14).Gap(8).Children(func() {
			s.backgroundTaskPillView(c)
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
		ui.Text(c, "轻量化 Proton 游戏启动器 · 原生沙盒隔离").TextColor(t.TextMuted)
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

package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"coco-launcher/internal/config"
)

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

func (s *State) gameOverviewView(c *ui.Context, g *config.Game) {
	t := c.Theme()
	gameID := g.ID
	running := s.runner.IsRunning(gameID)
	session := s.runner.SessionElapsed(gameID)
	if running {
		// Refresh elapsed session timer once per second while running.
		c.After(time.Second)
	}

	totalPlay := formatPlayTime(g.PlayTimeSeconds + int64(session.Seconds()))
	lastPlayed := "尚未游玩"
	if !g.LastPlayedAt.IsZero() {
		lastPlayed = formatLastPlayed(g.LastPlayedAt)
	}

	ui.Scroll(c.Key(g.ID)).TrackScroll(&s.detailScroll).Fill().Padding(24, 28).Gap(16).Children(func() {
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
							s.sandboxBadge(c, g.Sandbox)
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
						s.stopGame(gameID)
					}
				} else if launchLabel, preparing := s.launchButtonLabel(gameID); preparing {
					playBtn := ui.ButtonBase(c).Padding(9, 22).Radius(9).Gap(8).AlignItems(ui.Center).
						Background(t.Accent.Mix(ui.Color{A: 255}, 0.12)).TextColor(t.AccentText).
						Disabled(true).DimDisabled(false)
					playBtn.Children(func() {
						ui.Spinner(c).TextColor(t.AccentText)
						ui.Text(c, launchLabel).FontSize(14).FontWeight(600).TextColor(t.AccentText)
					})
				} else {
					playBtn := ui.PrimaryButton(c, "").Padding(9, 22).Radius(9).Gap(8)
					playBtn.Children(func() {
						if s.icons.play != nil {
							ui.Icon(c, s.icons.play).Size(14, 14)
						}
						ui.Text(c, launchLabel).FontSize(14).FontWeight(600)
					})
					if playBtn.Clicked() {
						s.launchGame(gameID)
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
					s.buildGameActionMenu(c, m, g, running || s.isPreparingLaunch(gameID))
				}).Padding(9, 14).Radius(9).FontSize(13)
			})
		})

		// Re-resolve after actions that may reorder s.games (e.g. launching under SortLastPlayed).
		if g = s.gameByID(gameID); g == nil {
			return
		}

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

		ui.Column(c).FillWidth().Padding(18, 22).Gap(12).Radius(12).
			Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Text(c, "沙盒与增强配置").FontSize(13).FontWeight(600).TextColor(t.TextMuted)

			s.sandboxOverviewRows(c, g.Sandbox)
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

func (s *State) buildGameActionMenu(c *ui.Context, m *ui.Menu, g *config.Game, busy bool) {
	t := c.Theme()
	m.MaxWidth(300)

	logLabel := "查看运行日志"
	if n := len(s.runner.Logs(g.ID)); n > 0 {
		logLabel = fmt.Sprintf("查看运行日志 (%d)", n)
	}
	if m.Item(logLabel).Icon(s.icons.mTerminal).Chosen() {
		s.aux.logScroll = ui.ScrollState{}
		s.aux.logsOpen = true
	}
	if m.Item("预览启动命令").Icon(s.icons.mCode).Chosen() {
		s.openPreview(g.ID)
	}
	if m.Item("导出桌面快捷方式 (.desktop)").Icon(s.icons.mExport).Chosen() {
		s.exportDesktop(g.ID)
	}

	m.Separator()

	m.Submenu("Wine 前缀工具", func(sub *ui.Menu) {
		sub.MaxWidth(310)
		for _, tool := range winePrefixTools {
			it := sub.Item(tool.Label).Subtitle(tool.Subtitle).Icon(tool.Icon(s.icons)).Disabled(busy)
			if busy {
				it.Tooltip("游戏运行中，暂无法启动前缀工具")
			}
			if it.Chosen() {
				s.launchGame(g.ID, tool.Args...)
			}
		}
	}).Icon(s.icons.mWrench)

	m.Submenu("打开目录", func(sub *ui.Menu) {
		exe := strings.TrimSpace(g.ExePath)
		prefix := strings.TrimSpace(g.PrefixPath)
		if sub.Item("打开可执行文件目录").Icon(s.icons.mFolder).Disabled(exe == "").Chosen() {
			s.openDirectory("可执行文件目录", filepath.Dir(exe))
		}
		if sub.Item("打开 Wine 前缀目录").Icon(s.icons.mFolder).Disabled(prefix == "").Chosen() {
			s.openDirectory("Wine 前缀目录", prefix)
		}
	}).Icon(s.icons.mFolder)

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
		s.aux.confirmDelete = true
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

func protonDisplayName(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "未设置"
	}
	return filepath.Base(p)
}

func formatPlayTime(seconds int64) string {
	if seconds <= 0 {
		return "未游玩"
	}
	if seconds < 60 {
		return "< 1 分钟"
	}
	mins := seconds / 60
	if mins < 60 {
		return fmt.Sprintf("%d 分钟", mins)
	}
	hours := mins / 60
	remMins := mins % 60
	if remMins == 0 {
		return fmt.Sprintf("%d 小时", hours)
	}
	return fmt.Sprintf("%d 小时 %d 分钟", hours, remMins)
}

func formatPlayTimeShort(seconds int64) string {
	if seconds < 60 {
		return ""
	}
	mins := seconds / 60
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	return fmt.Sprintf("%.1fh", float64(mins)/60.0)
}

func formatClockDuration(d time.Duration) string {
	sec := max(0, int(d.Seconds()))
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

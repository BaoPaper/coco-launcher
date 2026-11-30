package app

import (
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (s *State) logsModalView(c *ui.Context) {
	t := c.Theme()
	ui.Modal(c, &s.aux.logsOpen, func() {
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

			// Keep auto-scrolling to bottom when the user has not scrolled up.
			if s.aux.logScroll.Y >= s.aux.logScroll.MaxY {
				s.aux.logScroll.Y = math.MaxFloat32
			}
			ui.Scroll(c).TrackScroll(&s.aux.logScroll).FillWidth().Height(360).Padding(10).
				Radius(t.Radius).Background(t.Surface).Border(1, t.Border).Children(func() {
				if len(logs) == 0 {
					ui.Text(c, "暂无运行日志。").FontSize(12).TextColor(t.TextMuted)
				} else {
					ui.Text(c, strings.Join(logs, "\n")).Font("monospace").FontSize(12)
				}
			})

			ui.Row(c).Justify(ui.End).Children(func() {
				if ui.Button(c, "关闭").Clicked() {
					s.aux.logsOpen = false
				}
			})
		})
	})
}

func (s *State) previewModalView(c *ui.Context) {
	t := c.Theme()
	ui.Modal(c, &s.aux.previewOpen, func() {
		ui.Column(c).Width(640).Gap(12).Children(func() {
			ui.Text(c, "启动命令预览").FontSize(16).Bold()
			if s.aux.previewErr != "" {
				ui.Text(c, s.aux.previewErr).TextColor(t.Danger)
			} else {
				ui.TextArea(c, &s.aux.previewCmd).ReadOnly(true).Font("monospace").FontSize(12).
					FillWidth().Height(190)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if s.aux.previewErr == "" {
					if ui.PrimaryButton(c, "复制命令").Clicked() {
						s.copyToClipboard(s.aux.previewCmd, "命令已复制到剪贴板")
					}
				}
				if ui.Button(c, "关闭").Clicked() {
					s.aux.previewOpen = false
				}
			})
		})
	})
}

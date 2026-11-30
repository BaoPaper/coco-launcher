package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"coco-launcher/internal/sandbox"
)

func (s *State) sandboxFieldView(c *ui.Context, fieldLabel, switchLabel, switchDesc string, cfg *sandbox.Config, showExtra bool) {
	t := c.Theme()
	ui.Field(c, fieldLabel, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Switch(c, &cfg.Enabled).Label(switchLabel)
				ui.Text(c, switchDesc).FontSize(12).TextColor(t.TextMuted)
			})
			if cfg.Enabled {
				idx := cfg.LevelIndex()
				if ui.Segmented(c, &idx, "严格", "适中 (推荐)", "宽松").FillEqually().Changed() {
					cfg.SetLevelByIndex(idx)
				}

				meta := cfg.LevelMeta()
				ui.Column(c).FillWidth().Padding(10, 12).Gap(8).Radius(8).
					Background(t.Background).Border(1, t.Border).Children(func() {
					ui.Text(c, meta.Description).FontSize(12).TextColor(t.TextMuted)
					ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
						for _, item := range meta.Details {
							detailPill(c, item)
						}
					})
				})

				if showExtra {
					ui.TextInput(c, &cfg.ExtraArgs).
						Placeholder("额外沙盒参数（可选），如 --ro-bind /data /data").FillWidth()
				}
			}
		})
	})
}

func (s *State) sandboxOverviewRows(c *ui.Context, cfg sandbox.Config) {
	s.summaryRow(c, "沙盒隔离", cfg.Summary(), false)
	if !cfg.Enabled {
		return
	}
	if strings.TrimSpace(cfg.GameDir) != "" {
		s.summaryRow(c, "游戏挂载目录", cfg.GameDir, true)
	}
	if strings.TrimSpace(cfg.ExtraArgs) != "" {
		s.summaryRow(c, "额外沙盒参数", cfg.ExtraArgs, true)
	}
}

func (s *State) sandboxBadge(c *ui.Context, cfg sandbox.Config) {
	t := c.Theme()
	ui.Row(c).Padding(1, 7).Gap(4).Radius(999).AlignItems(ui.Center).
		Background(t.Text.Alpha(0.1)).Children(func() {
		if s.icons.shield != nil {
			ui.Icon(c, s.icons.shield).Size(11, 11).TextColor(t.TextMuted)
		}
		ui.Text(c, cfg.LevelMeta().Label).FontSize(11).SingleLine()
	})
}

func detailPill(c *ui.Context, text string) {
	t := c.Theme()
	ui.Box(c).Padding(3, 8).Radius(6).
		Background(t.Background).Border(1, t.Border).Children(func() {
		ui.Text(c, text).FontSize(11).TextColor(t.Text)
	})
}

package app

import (
	"github.com/egoist/mygo/ui"

	"coco-launcher/internal/mangohud"
)

func (s *State) mangoHudFieldView(c *ui.Context, cfg *mangohud.Config) {
	t := c.Theme()
	ui.Field(c, "MangoHud", func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Switch(c, &cfg.Enabled).Label("启用 MangoHud")
				ui.Text(c, "启用性能监控浮层 (mangohud)").FontSize(12).TextColor(t.TextMuted)
			})
			if cfg.Enabled {
				presetOpts := mangohud.OptionLabels(mangohud.Presets)
				presetChoice := mangohud.OptionLabel(mangohud.Presets, cfg.Preset)
				posOpts := mangohud.OptionLabels(mangohud.Positions)
				posChoice := mangohud.OptionLabel(mangohud.Positions, cfg.Position)

				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "预设").FontSize(12).TextColor(t.TextMuted)
					if ui.Select(c, &presetChoice, presetOpts).Grow(1).Changed() {
						cfg.Preset = mangohud.OptionValue(mangohud.Presets, presetChoice)
					}
					ui.Text(c, "位置").FontSize(12).TextColor(t.TextMuted)
					if ui.Select(c, &posChoice, posOpts).Grow(1).Changed() {
						cfg.Position = mangohud.OptionValue(mangohud.Positions, posChoice)
					}
				})

				ui.Row(c).Gap(14).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Switch(c, &cfg.FrameTime).Label("帧时间曲线")
						ui.Text(c, "帧时间曲线").FontSize(13)
					})
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Switch(c, &cfg.ShowTemp).Label("温度与功耗")
						ui.Text(c, "温度/功耗").FontSize(13)
					})
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Switch(c, &cfg.ShowMem).Label("显存与内存")
						ui.Text(c, "显存/内存").FontSize(13)
					})
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Switch(c, &cfg.ShowClock).Label("系统时钟")
						ui.Text(c, "时钟").FontSize(13)
					})
				})

				ui.TextInput(c, &cfg.ExtraArgs).
					Placeholder("额外 MANGOHUD_CONFIG 参数（可选），如 fps_limit=60,font_size=24").FillWidth()

				if mhCfg := cfg.BuildEnvConfig(); mhCfg != "" {
					ui.Text(c, "MANGOHUD_CONFIG="+mhCfg).Font("monospace").FontSize(11).TextColor(t.TextMuted)
				} else {
					ui.Text(c, "当前将使用 ~/.config/MangoHud/MangoHud.conf 或 MangoHud 默认布局。").FontSize(11).TextColor(t.TextMuted)
				}
			}
		})
	})
}

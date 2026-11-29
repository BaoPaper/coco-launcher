package mangohud

import "strings"

// Config defines MangoHud performance overlay options for a game.
type Config struct {
	Enabled   bool   `json:"enabled"`
	Preset    string `json:"preset,omitempty"`
	Position  string `json:"position,omitempty"`
	ShowTemp  bool   `json:"show_temp,omitempty"`
	ShowMem   bool   `json:"show_mem,omitempty"`
	FrameTime bool   `json:"frame_time,omitempty"`
	ShowClock bool   `json:"show_clock,omitempty"`
	ExtraArgs string `json:"extra_args,omitempty"`
}

// Option pairs a persisted MangoHud value with its UI display label.
type Option struct {
	Value string
	Label string
}

// Presets lists supported MangoHud layout presets.
var Presets = []Option{
	{Value: "", Label: "跟随系统配置 (默认)"},
	{Value: "1", Label: "仅 FPS (preset=1)"},
	{Value: "2", Label: "水平精简 (preset=2)"},
	{Value: "3", Label: "扩展信息 (preset=3)"},
	{Value: "4", Label: "完整详细 (preset=4)"},
}

// Positions lists supported MangoHud overlay screen positions.
var Positions = []Option{
	{Value: "", Label: "默认位置"},
	{Value: "top-left", Label: "左上角"},
	{Value: "top-right", Label: "右上角"},
	{Value: "bottom-left", Label: "左下角"},
	{Value: "bottom-right", Label: "右下角"},
	{Value: "top-center", Label: "顶部居中"},
	{Value: "bottom-center", Label: "底部居中"},
}

// OptionLabels returns display labels for a slice of options.
func OptionLabels(opts []Option) []string {
	out := make([]string, len(opts))
	for i, o := range opts {
		out[i] = o.Label
	}
	return out
}

// OptionLabel returns the display label matching val, or the first option label.
func OptionLabel(opts []Option, val string) string {
	for _, o := range opts {
		if o.Value == val {
			return o.Label
		}
	}
	return opts[0].Label
}

// OptionValue returns the persisted value matching label, or empty string.
func OptionValue(opts []Option, label string) string {
	for _, o := range opts {
		if o.Label == label {
			return o.Value
		}
	}
	return ""
}

// BuildEnvConfig renders the MANGOHUD_CONFIG environment variable value.
// Returns an empty string when MangoHud is disabled or no overrides are configured.
func (c Config) BuildEnvConfig() string {
	if !c.Enabled {
		return ""
	}
	var parts []string
	preset := strings.TrimSpace(c.Preset)
	if preset == "" {
		// Preserve user's ~/.config/MangoHud/MangoHud.conf when only overrides are added.
		parts = append(parts, "read_cfg")
	} else {
		parts = append(parts, "preset="+preset)
	}
	if pos := strings.TrimSpace(c.Position); pos != "" {
		parts = append(parts, "position="+pos)
	}
	if c.FrameTime {
		parts = append(parts, "frame_timing=1")
	}
	if c.ShowTemp {
		parts = append(parts, "cpu_temp", "gpu_temp", "cpu_power", "gpu_power")
	}
	if c.ShowMem {
		parts = append(parts, "vram", "ram")
	}
	if c.ShowClock {
		parts = append(parts, "time")
	}
	if extra := strings.TrimSpace(c.ExtraArgs); extra != "" {
		for _, seg := range strings.Split(extra, ",") {
			if s := strings.TrimSpace(seg); s != "" {
				parts = append(parts, s)
			}
		}
	}
	if len(parts) == 1 && parts[0] == "read_cfg" {
		return ""
	}
	return strings.Join(parts, ",")
}

// Summary formats a concise human-readable description for the game overview card.
func (c Config) Summary() string {
	if !c.Enabled {
		return "已关闭"
	}
	var parts []string
	parts = append(parts, "已启用")
	if c.Preset != "" {
		parts = append(parts, OptionLabel(Presets, c.Preset))
	} else {
		parts = append(parts, "系统默认配置")
	}
	if c.Position != "" {
		parts = append(parts, OptionLabel(Positions, c.Position))
	}
	var metrics []string
	if c.FrameTime {
		metrics = append(metrics, "帧时间")
	}
	if c.ShowTemp {
		metrics = append(metrics, "温度功耗")
	}
	if c.ShowMem {
		metrics = append(metrics, "显存内存")
	}
	if c.ShowClock {
		metrics = append(metrics, "时钟")
	}
	if len(metrics) > 0 {
		parts = append(parts, strings.Join(metrics, "/"))
	}
	if strings.TrimSpace(c.ExtraArgs) != "" {
		parts = append(parts, "含自定义参数")
	}
	return strings.Join(parts, " · ")
}

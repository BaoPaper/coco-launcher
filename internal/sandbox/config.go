package sandbox

import "strings"

const (
	LevelStrict   = "strict"
	LevelBalanced = "balanced"
	LevelRelaxed  = "relaxed"
)

// Config defines sandbox isolation options for a game or global default.
type Config struct {
	Enabled   bool   `json:"enabled"`
	Level     string `json:"level,omitempty"`
	GameDir   string `json:"game_dir,omitempty"`
	ExtraArgs string `json:"extra_args,omitempty"`
}

// LevelOption describes one selectable isolation preset for the UI.
type LevelOption struct {
	Value         string
	Label         string
	SelectorLabel string
	Description   string
	Details       []string
}

// LevelOptions lists all supported isolation presets ordered from strictest to most permissive.
var LevelOptions = []LevelOption{
	{
		Value:       LevelStrict,
		Label:       "严格",
		Description: "最小化暴露：仅挂载必要系统路径、显卡/手柄/音频设备与显示音频套接字。",
		Details:     []string{"隔离 $HOME", "最小化 /dev 设备", "最小化系统路径", "屏蔽 D-Bus 与敏感套接字"},
	},
	{
		Value:         LevelBalanced,
		Label:         "适中",
		SelectorLabel: "适中 (推荐)",
		Description:   "默认推荐：完整 /dev 设备与系统只读，屏蔽 D-Bus 等宿主敏感运行时套接字。",
		Details:       []string{"隔离 $HOME", "完整 /dev 设备", "系统目录只读", "屏蔽 D-Bus 与敏感套接字"},
	},
	{
		Value:       LevelRelaxed,
		Label:       "宽松",
		Description: "最高兼容：完整 /dev 设备与系统只读，并保留完整运行时目录（含 D-Bus）。",
		Details:     []string{"隔离 $HOME", "完整 /dev 设备", "系统目录只读", "保留运行时 D-Bus"},
	},
}

// LevelSelectorLabels returns UI selector labels for all isolation presets.
func LevelSelectorLabels() []string {
	labels := make([]string, len(LevelOptions))
	for i, opt := range LevelOptions {
		if opt.SelectorLabel != "" {
			labels[i] = opt.SelectorLabel
		} else {
			labels[i] = opt.Label
		}
	}
	return labels
}

// EffectiveLevel returns the normalized isolation level ("strict", "balanced", or "relaxed").
func (c Config) EffectiveLevel() string {
	switch strings.TrimSpace(c.Level) {
	case LevelStrict:
		return LevelStrict
	case LevelRelaxed:
		return LevelRelaxed
	default:
		return LevelBalanced
	}
}

// LevelMeta returns the LevelOption metadata for the current effective level.
func (c Config) LevelMeta() LevelOption {
	lvl := c.EffectiveLevel()
	for _, opt := range LevelOptions {
		if opt.Value == lvl {
			return opt
		}
	}
	return LevelOptions[1]
}

// LevelIndex returns the index into LevelOptions for the current effective level.
func (c Config) LevelIndex() int {
	lvl := c.EffectiveLevel()
	for i, opt := range LevelOptions {
		if opt.Value == lvl {
			return i
		}
	}
	return 1
}

// SetLevelByIndex updates Level from a LevelOptions index.
func (c *Config) SetLevelByIndex(idx int) {
	if idx >= 0 && idx < len(LevelOptions) {
		c.Level = LevelOptions[idx].Value
	}
}

// Summary returns a read-only status summary without implementation-specific names.
func (c Config) Summary() string {
	if !c.Enabled {
		return "已关闭"
	}
	return "已开启（" + c.LevelMeta().Label + "）"
}

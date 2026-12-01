package config

import (
	"sort"
	"strings"
)

const (
	SortName       = "name"
	SortLastPlayed = "last_played"
	SortPlayTime   = "play_time"
	SortCustom     = "custom"
)

// SortOption describes one selectable game list sort mode for the UI.
type SortOption struct {
	Value       string
	Label       string
	Description string
}

// SortOptions lists all supported game list sort modes in display order.
var SortOptions = []SortOption{
	{
		Value:       SortName,
		Label:       "名称顺序",
		Description: "按游戏名称顺序排列（默认）",
	},
	{
		Value:       SortLastPlayed,
		Label:       "上次游玩",
		Description: "按最近一次启动时间从新到旧排列",
	},
	{
		Value:       SortPlayTime,
		Label:       "游玩时间",
		Description: "按累计游玩时长从高到低排列",
	},
	{
		Value:       SortCustom,
		Label:       "自定义",
		Description: "可在左侧游戏列表中拖动调整顺序",
	},
}

// SortLabels returns display labels for all sort options in SortOptions order.
func SortLabels() []string {
	labels := make([]string, len(SortOptions))
	for i, opt := range SortOptions {
		labels[i] = opt.Label
	}
	return labels
}

// NormalizeGameSort returns a supported sort mode, defaulting to SortName.
func NormalizeGameSort(mode string) string {
	switch strings.TrimSpace(mode) {
	case SortLastPlayed:
		return SortLastPlayed
	case SortPlayTime:
		return SortPlayTime
	case SortCustom:
		return SortCustom
	default:
		return SortName
	}
}

// EffectiveGameSort returns the normalized game list sort mode.
func (c AppConfig) EffectiveGameSort() string {
	return NormalizeGameSort(c.GameSort)
}

// GameSortIndex returns the index into SortOptions for the current effective sort mode.
func (c AppConfig) GameSortIndex() int {
	mode := c.EffectiveGameSort()
	for i, opt := range SortOptions {
		if opt.Value == mode {
			return i
		}
	}
	return 0
}

// GameSortMeta returns the SortOption metadata for the current effective sort mode.
func (c AppConfig) GameSortMeta() SortOption {
	return SortOptions[c.GameSortIndex()]
}

// SetGameSortByIndex updates GameSort from a SortOptions index.
func (c *AppConfig) SetGameSortByIndex(idx int) {
	if idx >= 0 && idx < len(SortOptions) {
		c.GameSort = SortOptions[idx].Value
	}
}

// SortGames orders game entries according to mode; SortCustom preserves the existing order.
func SortGames(games []Game, mode string) {
	switch NormalizeGameSort(mode) {
	case SortCustom:
		return
	case SortLastPlayed:
		sort.SliceStable(games, func(i, j int) bool {
			ai, aj := games[i].LastPlayedAt, games[j].LastPlayedAt
			if ai.IsZero() != aj.IsZero() {
				return !ai.IsZero()
			}
			if !ai.Equal(aj) {
				return ai.After(aj)
			}
			return compareGameByName(games[i], games[j])
		})
	case SortPlayTime:
		sort.SliceStable(games, func(i, j int) bool {
			if games[i].PlayTimeSeconds != games[j].PlayTimeSeconds {
				return games[i].PlayTimeSeconds > games[j].PlayTimeSeconds
			}
			return compareGameByName(games[i], games[j])
		})
	default:
		sort.SliceStable(games, func(i, j int) bool {
			return compareGameByName(games[i], games[j])
		})
	}
}

func compareGameByName(a, b Game) bool {
	la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name)
	if la != lb {
		return la < lb
	}
	if a.Name != b.Name {
		return a.Name < b.Name
	}
	return a.ID < b.ID
}

package apexrules

import (
	"strings"

	"github.com/YtMour/ApexNexus/backend/internal/model"
)

// Legend 的 EN 是展示名。向游戏写入时仍需使用当次房间回读的原始 reference。
type Legend struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	EN    string `json:"en"`
	Class string `json:"class"`
}

// 职业归属按站内 key 指定，同职业的解禁顺序只看实际禁用时间。
var roster = map[string]struct{ en, class string }{
	"ballistic":  {"Ballistic", "突击"},
	"bangalore":  {"Bangalore", "突击"},
	"fuse":       {"Fuse", "突击"},
	"mad_maggie": {"Mad Maggie", "突击"},
	"revenant":   {"Revenant", "突击"},

	"alter":      {"Alter", "游击"},
	"ash":        {"Ash", "游击"},
	"axle":       {"Axle", "游击"},
	"horizon":    {"Horizon", "游击"},
	"octane":     {"Octane", "游击"},
	"pathfinder": {"Pathfinder", "游击"},
	"wraith":     {"Wraith", "游击"},

	"bloodhound": {"Bloodhound", "侦察"},
	"crypto":     {"Crypto", "侦察"},
	"seer":       {"Seer", "侦察"},
	"sparrow":    {"Sparrow", "侦察"},
	"valkyrie":   {"Valkyrie", "侦察"},
	"vantage":    {"Vantage", "侦察"},

	"conduit":   {"Conduit", "支援"},
	"gibraltar": {"Gibraltar", "支援"},
	"lifeline":  {"Lifeline", "支援"},
	"loba":      {"Loba", "支援"},
	"mirage":    {"Mirage", "支援"},
	"newcastle": {"Newcastle", "支援"},

	"catalyst": {"Catalyst", "控制"},
	"caustic":  {"Caustic", "控制"},
	"rampart":  {"Rampart", "控制"},
	"wattson":  {"Wattson", "控制"},
}

// Legends 按网站名单顺序返回已配置职业的传奇。
func Legends() []Legend {
	out := make([]Legend, 0, len(roster))
	for _, item := range model.Legends() {
		if info, ok := roster[item.Key]; ok {
			out = append(out, Legend{Key: item.Key, Name: item.Name, EN: info.en, Class: info.class})
		}
	}
	return out
}

var legendKeys = func() map[string]string {
	keys := make(map[string]string)
	for _, l := range Legends() {
		keys[l.Key] = l.Key
		keys[l.Name] = l.Key
		keys[strings.ToLower(l.EN)] = l.Key
		keys[strings.ReplaceAll(l.Key, "_", "")] = l.Key
		keys[strings.ReplaceAll(l.Key, "_", "-")] = l.Key
	}
	return keys
}()

// LegendKey 将已知的游戏 reference、中英文名或站内 key 转为站内 key，未知值返回空串。
func LegendKey(raw string) string {
	return legendKeys[strings.ToLower(strings.TrimSpace(raw))]
}

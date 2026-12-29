// Package apexcontrol 按已审核的赛事配置生成游戏指令，隔离各客户端和房间。
package apexcontrol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/YtMour/ApexNexus/backend/internal/apexrules"
	"golang.org/x/text/unicode/norm"
)

type RosterTeam struct {
	TeamID string            `json:"teamId"`
	Name   string            `json:"name"`
	Tag    string            `json:"tag"`
	Picks  map[string]string `json:"picks"`
	Random map[string]bool   `json:"random,omitempty"`
}

type Slot struct {
	TeamID string            `json:"teamId"`
	Slot   int               `json:"slot"`
	Name   string            `json:"name"`
	Spots  map[string]string `json:"spots"` // 游戏模式 -> 站内落点 ID
}

type Round struct {
	Playlist string   `json:"playlist"`
	Manual   bool     `json:"manual"`
	Bans     []string `json:"bans"`
	Reason   string   `json:"reason"`
}

type Plan struct {
	Revision int     `json:"revision"`
	Source   string  `json:"source"`
	Slots    []Slot  `json:"slots"`
	Rounds   []Round `json:"rounds"`
	// 上次保存时的默认短名，读取新报名信息时用来区分改名和人工覆盖。
	SiteNames map[string]string `json:"siteNames,omitempty"`
}

// Source 在审批、候补转正、改名或选点结果变化时失效。网页需先显示差异再由管理员确认。
func Source(roster []RosterTeam) string {
	b, _ := json.Marshal(roster)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func siteName(r RosterTeam) string {
	name := strings.TrimSpace(r.Name)
	if utf8.RuneCountInString(name) > 16 && strings.TrimSpace(r.Tag) != "" {
		return strings.TrimSpace(r.Tag)
	}
	return name
}

func (p *Plan) RememberNames(roster []RosterTeam) {
	p.SiteNames = make(map[string]string, len(roster))
	for _, t := range roster {
		p.SiteNames[t.TeamID] = siteName(t)
	}
}

// SiteSlots 把本场所有选点图替换为站内结果，保留老队号及裁判短名。
// 昼夜模式分别存一份。已取消的站内选择不能沿用上次读到的旧值。
func (p Plan) SiteSlots(roster []RosterTeam, ids []string) []Slot {
	slots := Reconcile(roster, p.Slots)
	teams := make(map[string]RosterTeam, len(roster))
	for _, r := range roster {
		teams[r.TeamID] = r
	}
	catalog := apexrules.Maps()
	for i := range slots {
		s := &slots[i]
		r := teams[s.TeamID]
		if s.Name == p.SiteNames[s.TeamID] {
			s.Name = siteName(r)
		}
		s.Spots = maps.Clone(s.Spots)
		if s.Spots == nil {
			s.Spots = map[string]string{}
		}
		for _, m := range catalog {
			if !slices.Contains(ids, m.ID) {
				continue
			}
			if pick := r.Picks[m.ID]; pick != "" {
				s.Spots[m.Playlist] = pick
			} else {
				delete(s.Spots, m.Playlist)
			}
		}
	}
	return slots
}

func Reconcile(roster []RosterTeam, old []Slot) []Slot {
	existing := make(map[string]Slot)
	for _, s := range old {
		existing[s.TeamID] = s
	}
	occupied := map[int]bool{}
	out := make([]Slot, 0, len(roster))
	for _, r := range roster {
		if s, ok := existing[r.TeamID]; ok {
			occupied[s.Slot] = true
			out = append(out, s)
		}
	}
	next := 1
	for _, r := range roster {
		if _, ok := existing[r.TeamID]; ok {
			continue
		}
		for occupied[next] {
			next++
		}
		if next > 20 {
			break
		}
		s := Slot{TeamID: r.TeamID, Slot: next, Name: siteName(r), Spots: map[string]string{}}
		for _, m := range apexrules.Maps() {
			if pick := r.Picks[m.ID]; pick != "" {
				s.Spots[m.Playlist] = pick
			}
		}
		out = append(out, s)
		next++
	}
	slices.SortFunc(out, func(a, b Slot) int { return a.Slot - b.Slot })
	return out
}

func NewPlan(roster []RosterTeam, total int, maps []string) Plan {
	list := []string{}
	for _, id := range maps {
		for _, m := range apexrules.Maps() {
			if id == m.ID || id == m.Playlist {
				list = append(list, m.Playlist)
				break
			}
		}
	}
	if len(list) == 0 {
		list = []string{"des_new_spawn_pm", "tropic_new_spawn_pm"}
	}
	if total < 1 {
		total = 6
	}
	total = min(total, 32)
	p := Plan{Source: Source(roster), Slots: Reconcile(roster, nil), Rounds: make([]Round, total)}
	p.RememberNames(roster)
	for i := range p.Rounds {
		p.Rounds[i] = Round{Playlist: list[i*len(list)/total], Bans: []string{}}
	}
	return p
}

func Visible(s string, limit int) bool {
	return s == strings.TrimSpace(s) && s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit &&
		!strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
}

func spotNumber(playlist, id string) (int, bool) {
	m, ok := apexrules.FindMap(playlist)
	if !ok {
		return 0, false
	}
	if id == "" {
		return -1, true
	}
	for _, spot := range m.Spots {
		if spot.ID == id {
			return spot.Number, true
		}
	}
	return 0, false
}

func (p Plan) Validate(roster []RosterTeam) error {
	if p.Source != Source(roster) {
		return errors.New("报名名单或站内选点已变化，请刷新后核对。")
	}
	if len(roster) > 20 || len(p.Slots) != len(roster) {
		return errors.New("队位须与审核通过的正选名单一致，最多 20 队。")
	}
	if len(p.Rounds) < 1 || len(p.Rounds) > 32 {
		return errors.New("赛程需要 1 至 32 局。")
	}
	ids := map[string]bool{}
	for _, t := range roster {
		ids[t.TeamID] = true
	}
	slots := map[int]bool{}
	names, spots := map[string]bool{}, map[string]bool{}
	for _, s := range p.Slots {
		key := strings.ToLower(norm.NFKC.String(s.Name))
		if !ids[s.TeamID] || s.Slot < 1 || s.Slot > 20 || slots[s.Slot] {
			return errors.New("正选队伍或队号缺失、重复或超出范围。")
		}
		if !Visible(s.Name, 16) || names[key] {
			return fmt.Errorf("第 %d 队需要不重复的 1 至 16 字短名。", s.Slot)
		}
		names[key], slots[s.Slot] = true, true
		delete(ids, s.TeamID)
		for playlist, id := range s.Spots {
			if _, ok := spotNumber(playlist, id); !ok {
				return fmt.Errorf("第 %d 队选择了不属于本图的落点。", s.Slot)
			}
			if id == "" {
				continue
			}
			k := playlist + "/" + id
			if spots[k] {
				return fmt.Errorf("第 %d 队与其他队伍的落点冲突。", s.Slot)
			}
			spots[k] = true
		}
	}
	for i, r := range p.Rounds {
		if _, ok := apexrules.FindMap(r.Playlist); !ok {
			return fmt.Errorf("第 %d 局的地图不可用。", i+1)
		}
		if !r.Manual {
			if len(r.Bans) != 0 || r.Reason != "" {
				return fmt.Errorf("第 %d 局处于自动模式，请移除人工覆盖。", i+1)
			}
			continue
		}
		if !Visible(r.Reason, 100) {
			return fmt.Errorf("第 %d 局请填写 1 至 100 字的人工调整原因。", i+1)
		}
		seen := map[string]bool{}
		for _, key := range r.Bans {
			if key == "" || apexrules.LegendKey(key) != key || seen[key] {
				return fmt.Errorf("第 %d 局有无效或重复的禁用英雄。", i+1)
			}
			seen[key] = true
		}
		if len(seen) >= len(apexrules.Legends()) {
			return errors.New("至少保留一名可选英雄。")
		}
	}
	return nil
}

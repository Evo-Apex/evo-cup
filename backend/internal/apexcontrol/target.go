package apexcontrol

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/YtMour/ApexNexus/backend/internal/apexrules"
	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
	"golang.org/x/text/unicode/norm"
)

const (
	All    = "all"
	Names  = "names"
	Drops  = "drops"
	Bans   = "bans"
	Lineup = "lineup"
)

type Config struct {
	Scope        string
	Game         int
	Playlist     string
	Slots        []Slot
	Bans         []string
	ReplaceStale bool
	// 在大厅预检和每批读回时检查网站，避免推送中途发生重抽或换人后仍报成功。
	VerifyPlan func(context.Context) error `json:"-"`
}

func cloneRoom(r apexwire.Room) apexwire.Room {
	if r.Settings.FillBotsMode != nil {
		n := *r.Settings.FillBotsMode
		r.Settings.FillBotsMode = &n
	}
	r.Teams = slices.Clone(r.Teams)
	r.Legends = slices.Clone(r.Legends)
	return r
}

func bannedRefs(r apexwire.Room) []string {
	refs := []string{}
	for _, l := range r.Legends {
		if l.Banned {
			refs = append(refs, l.Reference)
		}
	}
	slices.Sort(refs)
	return refs
}

// 拒绝使用网页传来的游戏引用。以当前大厅实际返回的名单为准，保留其大小写。
func setBans(r *apexwire.Room, keys []string) error {
	index := map[string]int{}
	for i, l := range r.Legends {
		k := apexrules.LegendKey(l.Reference)
		if k == "" {
			k = apexrules.LegendKey(l.Name)
		}
		if k == "" {
			if l.Banned {
				return errors.New("当前房间有无法识别的禁用英雄，已停止覆盖。")
			}
			continue
		}
		if _, dup := index[k]; dup {
			return errors.New("游戏英雄名单重复，请更新映射。")
		}
		index[k] = i
		r.Legends[i].Banned = false
	}
	if len(keys) >= len(index) {
		return errors.New("英雄名单不完整或没有可选英雄。")
	}
	for _, k := range keys {
		i, ok := index[k]
		if !ok || r.Legends[i].Banned {
			return errors.New("本局有游戏不支持或重复的禁用英雄。")
		}
		r.Legends[i].Banned = true
	}
	return nil
}

func checkRoom(r apexwire.Room, mode string) error {
	if r.Token == "" || len(r.Teams) != 20 || len(r.Legends) == 0 || r.Players < 1 {
		return errors.New("需读取完整的 20 队自定义大厅及房间标识。")
	}
	if mode != "test" && mode != "live" && mode != Lineup {
		return errors.New("服务器未开放写入。")
	}
	if mode == "test" && (r.Players != 1 || r.Observers != 1) {
		return errors.New("测试站只允许管理员独自在观察者席。")
	}
	for i, t := range r.Teams {
		if t.ID != i+2 {
			return errors.New("游戏队号与标准 20 队大厅不一致。")
		}
		if mode == "test" && t.Players != 0 {
			return errors.New("测试时请停留在观察者席，保持 20 队全空。")
		}
	}
	return nil
}

func targetFor(r apexwire.Room, c Config) (apexwire.Room, error) {
	out := cloneRoom(r)
	if c.Scope == Lineup {
		err := applyLineup(&out, c)
		return out, err
	}
	names := c.Scope == All || c.Scope == Names
	drops := c.Scope == All || c.Scope == Drops
	bans := c.Scope == All || c.Scope == Bans
	if !names && !drops && !bans {
		return out, errors.New("无效的操作范围。")
	}
	if names && len(c.Slots) == 0 {
		return out, errors.New("请先确认正选名单。")
	}
	from, ok := apexrules.FindMap(r.Settings.PlaylistName)
	if !ok {
		return out, errors.New("当前游戏模式未经核对，请先选择支持的 ALGS 地图。")
	}
	if drops {
		if _, ok := apexrules.FindMap(c.Playlist); !ok {
			return out, errors.New("目标地图不可用。")
		}
		out.Settings.PlaylistName = c.Playlist
	}
	slots := map[int]Slot{}
	for _, s := range c.Slots {
		slots[s.Slot] = s
	}
	assigned := map[int]bool{}
	for i, t := range out.Teams {
		s, used := slots[t.ID-1]
		if (names || drops) && !used && t.Players > 0 {
			return out, fmt.Errorf("第 %d 队有玩家但未分配正选队伍，操作已停止。", t.ID-1)
		}
		if names {
			if t.Name != "" && !Visible(t.Name, 16) {
				return out, fmt.Errorf("第 %d 队的原名无法安全还原。", t.ID-1)
			}
			if used && !Visible(s.Name, 16) {
				return out, errors.New("请核对短名。")
			}
			// 仅清空没有选手、没有被分配的空位，防止保留上一轮队名。
			out.Teams[i].Name = s.Name
		}
		if !drops {
			continue
		}
		if t.SpawnPoint > len(from.Spots) || t.SpawnPoint < -1 {
			return out, fmt.Errorf("第 %d 队的原编号不属于当前地图，请先处理旧落点。", t.ID-1)
		}
		n, ok := spotNumber(c.Playlist, s.Spots[c.Playlist])
		if !ok || n > 0 && assigned[n] {
			return out, fmt.Errorf("第 %d 队的落点无效或被占用。", t.ID-1)
		}
		// 原始默认值 0 不占点，-1 是显式取消，二者的快照和还原必须区分。
		if n == -1 && t.SpawnPoint == 0 {
			n = 0
		}
		if n > 0 {
			assigned[n] = true
		}
		out.Teams[i].SpawnPoint = n
	}
	if bans {
		if err := setBans(&out, c.Bans); err != nil {
			return out, err
		}
	}
	return out, nil
}

// 多个平台共用大厅时，仅同步本站关联队伍的队名和当前模式下的选点。
// 未关联的空位也可能由其他平台管理，先核对全部冲突，再修改目标副本。
func applyLineup(r *apexwire.Room, c Config) error {
	if c.Playlist == "" || c.Playlist != r.Settings.PlaylistName {
		return errors.New("本局模式与当前游戏大厅不一致，请先核对地图。")
	}
	m, ok := apexrules.FindMap(c.Playlist)
	if !ok {
		return errors.New("当前游戏模式未经核对，请选择支持的 ALGS 地图。")
	}
	if len(c.Slots) == 0 {
		return errors.New("请先确认正选名单。")
	}
	nameKey := func(s string) string {
		return strings.ToLower(strings.TrimSpace(norm.NFKC.String(s)))
	}
	// 网站队号为 1..20，游戏队位为 2..21。落点只按该模式的站内 ID 查找。
	targets := make(map[int]apexwire.Team)
	names := make(map[string]bool)
	points := make(map[int]bool)
	stale := false
	for _, s := range c.Slots {
		i := s.Slot - 1
		if _, exists := targets[i]; exists || s.Slot < 1 || s.Slot > 20 || i >= len(r.Teams) || r.Teams[i].ID != s.Slot+1 {
			return errors.New("正选队号重复、超出范围或与游戏队位不一致。")
		}
		t := r.Teams[i]
		if (t.Name != "" && !Visible(t.Name, 16)) || t.SpawnPoint < -1 {
			return fmt.Errorf("第 %d 队原队名或落点无法安全还原，请先核对。", s.Slot)
		}
		if t.SpawnPoint > len(m.Spots) {
			// 手工切图时 Apex 可能保留旧图编号。只接受其他已知地图的编号，
			// 只允许替换成本站当前图有效选点，且本次禁止回写越界的旧值。
			if !slices.ContainsFunc(apexrules.Maps(), func(other apexrules.Map) bool { return t.SpawnPoint <= len(other.Spots) }) {
				return fmt.Errorf("第 %d 队原编号 %d 超出所有已知地图，操作已停止。", s.Slot, t.SpawnPoint)
			}
			if !c.ReplaceStale {
				return fmt.Errorf("第 %d 队原编号 %d 超出当前地图，替换后无法还原，请先确认。", s.Slot, t.SpawnPoint)
			}
			stale = true
		}
		key := nameKey(s.Name)
		if !Visible(s.Name, 16) || names[key] {
			return fmt.Errorf("第 %d 队需要不重复的 1 至 16 字队名。", s.Slot)
		}
		n, ok := spotNumber(c.Playlist, s.Spots[c.Playlist])
		if !ok || n <= 0 || points[n] {
			return fmt.Errorf("第 %d 队当前地图的落点缺失、无效或重复。", s.Slot)
		}
		t.Name, t.SpawnPoint = s.Name, n
		targets[i], names[key], points[n] = t, true, true
	}
	for i, t := range r.Teams {
		if _, linked := targets[i]; linked {
			continue
		}
		if t.Players > 0 {
			return fmt.Errorf("第 %d 队有玩家但未关联正选队伍，操作已停止。", t.ID-1)
		}
		if names[nameKey(t.Name)] || points[t.SpawnPoint] {
			return fmt.Errorf("目标队名或落点与未关联的第 %d 队冲突，请先核对。", t.ID-1)
		}
	}
	if stale != c.ReplaceStale {
		return errors.New("旧落点已变化，请重新读取大厅。")
	}
	for i, t := range targets {
		r.Teams[i] = t
	}
	return nil
}

func sameConfig(a, b apexwire.Room) bool {
	if a.Token != b.Token || !reflect.DeepEqual(a.Settings, b.Settings) || len(a.Teams) != len(b.Teams) || !slices.Equal(bannedRefs(a), bannedRefs(b)) {
		return false
	}
	for i, t := range a.Teams {
		other := b.Teams[i]
		if t.ID != other.ID || t.Name != other.Name || t.SpawnPoint != other.SpawnPoint {
			return false
		}
	}
	return true
}

func announcement(r apexwire.Room) (string, error) {
	names := []string{}
	for _, l := range r.Legends {
		if !l.Banned {
			continue
		}
		key := apexrules.LegendKey(l.Reference)
		if key == "" {
			key = apexrules.LegendKey(l.Name)
		}
		if key == "" {
			return "", errors.New("无法确认本局全部禁用英雄。")
		}
		for _, known := range apexrules.Legends() {
			if key == known.Key {
				names = append(names, known.EN)
			}
		}
	}
	if len(names) == 0 {
		names = append(names, "None")
	}
	msg := "Legends Ban: " + strings.Join(names, ", ")
	if !Visible(msg, 120) {
		return "", errors.New("禁用名单超过一条公告的长度限制。")
	}
	return msg, nil
}

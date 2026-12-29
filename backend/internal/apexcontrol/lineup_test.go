package apexcontrol

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/YtMour/ApexNexus/backend/internal/apexrules"
	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
)

func lineupConfig() Config {
	return Config{
		Scope: Lineup, Game: 2, Playlist: world,
		// 其他模式的选点和本局禁用均不属于此次推送。
		Bans: []string{"crypto"},
		Slots: []Slot{
			{Slot: 20, TeamID: "twenty", Name: "Evo", Spots: map[string]string{world: "skyhook-west", storm: "wall"}},
			{Slot: 1, TeamID: "one", Name: "甲队", Spots: map[string]string{world: "skyhook-east", storm: "mill"}},
		},
	}
}

func TestLineupModeRejectsAllWiderCommandsAndRestores(t *testing.T) {
	g := newGame("sim")
	g.room.Players = 4
	g.room.Teams[0].Players = 3
	g.room.Legends[0].Banned = true
	before := cloneRoom(g.room)
	h := boundHub(t, g, Lineup)
	for _, action := range []string{"apply", "announce"} {
		for _, scope := range []string{All, Drops, Bans, Names, Lineup} {
			if action == "apply" && scope == Lineup {
				continue
			}
			cfg := lineupConfig()
			cfg.Scope = scope
			s := h.Session(clientID)
			if _, err := h.Start(clientID, s.Ticket, eventID, action, cfg, nil); err == nil {
				t.Fatalf("错误放行 %s/%s", action, scope)
			}
		}
	}
	if len(g.writes) != 0 {
		t.Fatal("拒绝前不应写入")
	}
	if s := runJob(t, h, "apply", lineupConfig(), "done"); !s.Undo || s.Job.Total != 4 || !s.Room.Legends[0].Banned {
		t.Fatal("多人只写队名和落点", s.Job)
	}
	runJob(t, h, "restore", Config{}, "done")
	if !reflect.DeepEqual(g.room, before) {
		t.Fatal("还原错误")
	}
}

func TestSiteSlotsFollowTeamAndDropChanges(t *testing.T) {
	roster := planRoster()
	p := NewPlan(roster, 1, []string{"olympus", "storm-point", "edistrict"})
	p.Slots[0].Slot = 4
	p.Slots[1].Name = "自定短名"
	roster[0].Name = "新甲"
	roster[0].Picks["edistrict"] = "dam"
	delete(roster[1].Picks, "storm-point")
	roster[1].Tag = "新标记"
	next := p.SiteSlots(roster, []string{"storm-point", "edistrict"})
	if next[0].Name != "自定短名" || next[0].Spots[storm] != "" || next[1].Name != "新甲" || next[1].Slot != 4 ||
		next[1].Spots[planDay] != "dam" || next[1].Spots[planNight] != "dam" {
		t.Fatal(next)
	}
	if p.Slots[1].Spots[storm] != "mountain-lift" || p.Slots[0].Spots[planDay] != "resort" {
		t.Fatal("预览不应修改原计划")
	}
}

func TestLineupFromConfirmedWebsitePicks(t *testing.T) {
	roster := planRoster()
	plan := NewPlan(roster, 2, []string{"storm-point", "edistrict"})
	if err := plan.Validate(roster); err != nil {
		t.Fatal(err)
	}
	for i, points := range [][2]int{{1, 23}, {1, 20}} {
		g := newGame("sim")
		g.room.Settings.PlaylistName = plan.Rounds[i].Playlist
		h, _ := bindBatch(t, g)
		cfg := Config{Scope: Lineup, Game: i + 1, Playlist: plan.Rounds[i].Playlist, Slots: plan.Slots}
		s := runJob(t, h, "apply", cfg, "done")
		a, b := s.Room.Teams[0], s.Room.Teams[1]
		if a.Name != "演练甲" || b.Name != "LAB02" || a.SpawnPoint != points[0] || b.SpawnPoint != points[1] ||
			len(g.writes) != 4 || s.Job.Total != 4 {
			t.Fatal("未按网站确认的队名、缩写及对应地图的选点推送")
		}
	}
}

func TestLineupTwentyTeamsLeavesBansAlone(t *testing.T) {
	g := newGame("sim")
	g.room.Legends[0].Banned = true
	before := cloneRoom(g.room)
	h, _ := bindBatch(t, g)
	cfg := batchConfig()
	cfg.Scope = Lineup
	s := runJob(t, h, "apply", cfg, "done")
	if s.Job.Total != 40 || len(g.writes) != 40 || !reflect.DeepEqual(before.Legends, g.room.Legends) {
		t.Fatal("20 队仅应有 20 次队名及 20 次落点写入")
	}
	for i, team := range g.room.Teams {
		if team.Name != cfg.Slots[i].Name || team.SpawnPoint != i+1 {
			t.Fatal("20 队队号、名称与落点对应错误")
		}
	}
}

func TestLineupPushAndRestoreOnlyLinkedSlots(t *testing.T) {
	for _, mode := range []string{"empty-batch", "occupied-live", "swap-batch"} {
		t.Run(mode, func(t *testing.T) {
			g := newGame("sim")
			g.room.Legends[0].Banned = true
			g.room.Legends = append(g.room.Legends, apexwire.Legend{Reference: "unmapped", Banned: true})
			g.room.Settings.AnonMode = true
			g.room.Teams[3].Name, g.room.Teams[3].SpawnPoint = "其他平台", 13
			g.room.Teams[7].Name, g.room.Teams[7].SpawnPoint = "保留席位", -1
			if mode == "occupied-live" {
				g.room.Players = 4
				g.room.Teams[0].Players = 3
			}
			if mode == "swap-batch" {
				g.room.Teams[0].SpawnPoint, g.room.Teams[19].SpawnPoint = 2, 1
			}
			before := cloneRoom(g.room)
			want := cloneRoom(before)
			want.Teams[0].Name, want.Teams[0].SpawnPoint = "甲队", 1
			want.Teams[19].Name, want.Teams[19].SpawnPoint = "Evo", 2
			var h *Hub
			if mode == "occupied-live" {
				h = boundHub(t, g, "live")
			} else {
				h, _ = bindBatch(t, g)
			}
			cfg := lineupConfig()
			result := runJob(t, h, "apply", cfg, "done")
			if !result.Undo || !reflect.DeepEqual(g.room, want) {
				t.Fatal("选手队名或落点不符，或其他队位、禁用、地图开关被修改")
			}
			count := len(g.writes)
			if repeat := runJob(t, h, "apply", cfg, "done"); len(g.writes) != count || repeat.Job.Total != 0 {
				t.Fatal("重复推送相同配置不应发写入指令")
			}
			runJob(t, h, "restore", Config{}, "done")
			if !reflect.DeepEqual(g.room, before) {
				t.Fatal("还原未恢复初始状态")
			}
			for _, w := range g.writes {
				if (w.kind != "name" && w.kind != "point") || (w.id != 2 && w.id != 21) {
					t.Fatal("推送或还原越过已关联的队名和落点范围")
				}
			}
		})
	}
}

func TestLineupUsesExactPlaylist(t *testing.T) {
	maps := apexrules.Maps()
	if len(maps) != 5 {
		t.Fatal("缺少 ALGS 模式")
	}
	cfg := lineupConfig()
	for i, m := range maps {
		cfg.Slots[0].Spots[m.Playlist] = m.Spots[2*i].ID
		cfg.Slots[1].Spots[m.Playlist] = m.Spots[2*i+1].ID
	}
	for i, m := range maps {
		t.Run(m.Playlist, func(t *testing.T) {
			g := newGame("sim")
			g.room.Settings.PlaylistName = m.Playlist
			cfg.Playlist = m.Playlist
			h, _ := bindBatch(t, g)
			s := runJob(t, h, "apply", cfg, "done")
			if s.Room.Settings.PlaylistName != m.Playlist || s.Room.Teams[19].SpawnPoint != 2*i+1 || s.Room.Teams[0].SpawnPoint != 2*i+2 {
				t.Fatal("错误使用了其他地图或时段的选点")
			}
		})
	}
}

func TestLineupRequiresSpecificConfirmationForStaleSpawns(t *testing.T) {
	for _, tc := range []struct {
		old, unlinked     int
		confirm, ok, undo bool
	}{
		{23, 0, false, false, false},
		{23, 0, true, true, false},
		{22, 23, true, true, false},
		{24, 0, true, false, false},
		{1, 23, true, false, false},
		{1, 23, false, true, true},
	} {
		g := newGame("sim")
		g.room.Teams[0].SpawnPoint = tc.old
		g.room.Teams[10].SpawnPoint = tc.unlinked
		cfg := lineupConfig()
		cfg.ReplaceStale = tc.confirm
		h := boundHub(t, g, Lineup)
		if !tc.ok {
			if _, err := h.Start(clientID, h.Session(clientID).Ticket, eventID, "apply", cfg, nil); err == nil || len(g.writes) != 0 {
				t.Fatalf("不应接受旧图编号 %+v", tc)
			}
			continue
		}
		s := runJob(t, h, "apply", cfg, "done")
		if s.Undo != tc.undo || g.room.Teams[0].SpawnPoint != 1 || g.room.Teams[10].SpawnPoint != tc.unlinked {
			t.Fatalf("意外的还原点或落点 %+v", tc)
		}
		if !tc.undo {
			if _, err := h.Start(clientID, s.Ticket, eventID, "restore", Config{}, nil); err == nil || !strings.Contains(s.Job.Message, "无法还原") {
				t.Fatal("越界编号不能还原")
			}
		}
	}
}

func TestLineupRechecksWebsiteBeforeAndBetweenBatches(t *testing.T) {
	for failAt, wantWrites := range map[int]int{1: 0, 2: 2, 3: 4} {
		g := newGame("sim")
		h, _ := bindBatch(t, g)
		cfg := lineupConfig()
		checks := 0
		cfg.VerifyPlan = func(context.Context) error {
			checks++
			if checks >= failAt {
				return errors.New("名单变化")
			}
			return nil
		}
		s := runJob(t, h, "apply", cfg, "failed")
		if len(g.writes) != wantWrites || !strings.Contains(s.Job.Message, "名单变化") {
			t.Fatalf("第 %d 次复核后不应继续写入或误报成功，实际 %d 次写入", failAt, len(g.writes))
		}
	}
}

func TestLineupRejectsInvalidOrConflictingAssignmentsBeforeWrite(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Config, *apexwire.Room)
	}{
		{"no-teams", func(c *Config, _ *apexwire.Room) { c.Slots = nil }},
		{"no-map", func(c *Config, _ *apexwire.Room) { c.Playlist = "" }},
		{"different-map", func(c *Config, _ *apexwire.Room) { c.Playlist = storm }},
		{"different-time", func(c *Config, r *apexwire.Room) {
			c.Playlist, r.Settings.PlaylistName = "district_new_spawn_pm", "district_night_new_spawn_pm"
			c.Slots[0].Spots[c.Playlist], c.Slots[1].Spots[c.Playlist] = "resort", "lotus"
		}},
		{"unknown-map", func(c *Config, r *apexwire.Room) { c.Playlist, r.Settings.PlaylistName = "other", "other" }},
		{"low-slot", func(c *Config, _ *apexwire.Room) { c.Slots[1].Slot = 0 }},
		{"high-slot", func(c *Config, _ *apexwire.Room) { c.Slots[1].Slot = 21 }},
		{"same-slot", func(c *Config, _ *apexwire.Room) { c.Slots[1].Slot = 20 }},
		{"no-name", func(c *Config, _ *apexwire.Room) { c.Slots[1].Name = "" }},
		{"long-name", func(c *Config, _ *apexwire.Room) { c.Slots[1].Name = strings.Repeat("队", 17) }},
		{"hidden-name", func(c *Config, _ *apexwire.Room) { c.Slots[1].Name = "甲\u200b队" }},
		{"same-name", func(c *Config, _ *apexwire.Room) { c.Slots[1].Name = "ＥＶＯ" }},
		{"no-pick", func(c *Config, _ *apexwire.Room) { delete(c.Slots[1].Spots, world) }},
		{"empty-pick", func(c *Config, _ *apexwire.Room) { c.Slots[1].Spots[world] = "" }},
		{"wrong-pick", func(c *Config, _ *apexwire.Room) { c.Slots[1].Spots[world] = "checkpoint" }},
		{"same-pick", func(c *Config, _ *apexwire.Room) { c.Slots[1].Spots[world] = "skyhook-west" }},
		{"unlinked-player", func(_ *Config, r *apexwire.Room) { r.Players++; r.Teams[8].Players++ }},
		{"unlinked-name", func(_ *Config, r *apexwire.Room) { r.Teams[8].Name = "ＥＶＯ" }},
		{"unlinked-point", func(_ *Config, r *apexwire.Room) { r.Teams[8].SpawnPoint = 1 }},
		{"unsafe-old-point", func(_ *Config, r *apexwire.Room) { r.Teams[0].SpawnPoint = 23 }},
		{"unsafe-old-name", func(_ *Config, r *apexwire.Room) { r.Teams[0].Name = "旧\n名" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, g := lineupConfig(), newGame("sim")
			tc.mutate(&cfg, &g.room)
			before := cloneRoom(g.room)
			out, err := targetFor(g.room, cfg)
			if err == nil || !reflect.DeepEqual(out, before) || !reflect.DeepEqual(g.room, before) {
				t.Fatal("错误输入应整体拒绝，不应生成部分目标")
			}
			h := boundHub(t, g, "live")
			if _, err := h.Start(clientID, h.Session(clientID).Ticket, eventID, "apply", cfg, nil); err == nil || len(g.writes) != 0 {
				t.Fatal("冲突配置不应开始写入")
			}
		})
	}
}

func TestLineupStopsWhenAnotherPlatformChangesLobby(t *testing.T) {
	for _, change := range []string{"map", "ban", "team"} {
		t.Run(change, func(t *testing.T) {
			g := newGame("sim")
			h, _ := bindBatch(t, g)
			g.onRead = func(g *fakeGame, n int) {
				if n != 3 { // 绑定、预检、队名批次发出后
					return
				}
				switch change {
				case "map":
					g.room.Settings.PlaylistName = storm
				case "ban":
					g.room.Legends[0].Banned = true
				case "team":
					g.room.Teams[7].Name = "外部队伍"
				}
			}
			s := runJob(t, h, "apply", lineupConfig(), "failed")
			if s.Undo || len(g.writes) != 2 || g.writes[0].kind != "name" || g.writes[1].kind != "name" {
				t.Fatal("外部更新后不应继续写落点或允许覆盖还原")
			}
		})
	}
}

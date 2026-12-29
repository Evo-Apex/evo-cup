package apexcontrol

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/YtMour/ApexNexus/backend/internal/apexrules"
	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
)

const (
	planStorm = "tropic_new_spawn_pm"
	planWorld = "des_new_spawn_pm"
	planDay   = "district_new_spawn_pm"
	planNight = "district_night_new_spawn_pm"
)

func planRoster() []RosterTeam {
	return []RosterTeam{
		{TeamID: "a", Name: " 演练甲 ", Tag: "A", Picks: map[string]string{"storm-point": "checkpoint", "edistrict": "resort"}},
		{TeamID: "b", Name: strings.Repeat("乙", 17), Tag: "LAB02", Picks: map[string]string{"storm-point": "mountain-lift", "edistrict": "humbert"}},
	}
}

func TestLivePlanFromLandingMaps(t *testing.T) {
	roster := planRoster()
	p := NewPlan(roster, 6, []string{"storm-point", "edistrict", planNight})
	if err := p.Validate(roster); err != nil {
		t.Fatal(err)
	}
	if len(p.Slots) != 2 || p.Slots[0].Name != "演练甲" || p.Slots[1].Name != "LAB02" {
		t.Fatalf("队名应去掉两端空格，过长时使用缩写 %+v", p.Slots)
	}
	for i, want := range []string{planStorm, planStorm, planDay, planDay, planNight, planNight} {
		r := p.Rounds[i]
		if r.Playlist != want || r.Manual || len(r.Bans) != 0 {
			t.Fatalf("第 %d 局默认赛程不符 %+v", i+1, r)
		}
	}
	spots := p.Slots[0].Spots
	if spots[planDay] != "resort" || spots[planNight] != "resort" {
		t.Fatal("电力区昼夜应预填相同落点")
	}
	spots[planNight] = "lotus"
	if spots[planDay] != "resort" || roster[0].Picks["edistrict"] != "resort" || p.Validate(roster) != nil {
		t.Fatal("修改夜间落点不能影响白天或网站选点")
	}
	defaults := NewPlan(roster, 0, []string{"unknown"})
	if len(defaults.Rounds) != 6 || defaults.Rounds[0].Playlist != planWorld || defaults.Rounds[3].Playlist != planStorm ||
		len(NewPlan(roster, 33, nil).Rounds) != 32 {
		t.Fatal("无可用地图时应使用默认赛程，赛程最多 32 局")
	}
}

func TestLivePlanRosterChangesRequireReview(t *testing.T) {
	original := planRoster()
	p := NewPlan(original, 1, nil)
	p.Slots[1].Slot = 19
	p.Slots[1].Name = "保留自选"
	p.Slots[1].Spots[planNight] = "lotus"
	if err := p.Validate(original); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func([]RosterTeam){
		func(r []RosterTeam) { r[0].Name = "新队名" },
		func(r []RosterTeam) { r[0].Tag = "NEW" },
		func(r []RosterTeam) { r[0].Picks["storm-point"] = "mill" },
		func(r []RosterTeam) { slices.Reverse(r) },
	} {
		updated := planRoster()
		change(updated)
		if err := p.Validate(updated); err == nil {
			t.Fatal("名单、顺序或站内选点变化后不应直接沿用旧计划")
		}
	}
	updated := []RosterTeam{original[1], {TeamID: "c", Name: "候补丙", Picks: map[string]string{"edistrict": "dam"}}}
	if err := p.Validate(updated); err == nil {
		t.Fatal("候补转正后旧计划应失效")
	}
	slots := Reconcile(updated, p.Slots)
	if len(slots) != 2 || slots[0].TeamID != "c" || slots[0].Slot != 1 || slots[0].Spots[planDay] != "dam" ||
		!reflect.DeepEqual(slots[1], p.Slots[1]) {
		t.Fatalf("晋级队应填入空位，留队的配置按队伍 ID 保留 %+v", slots)
	}
	p.Source = Source(updated)
	p.Slots = slots
	if err := p.Validate(updated); err != nil {
		t.Fatal(err)
	}
}

func TestLivePlanRejectsBadSlotsAndSpots(t *testing.T) {
	roster := planRoster()
	for label, change := range map[string]func(*Plan){
		"队号重复":     func(p *Plan) { p.Slots[1].Slot = 1 },
		"队号缺失":     func(p *Plan) { p.Slots[1].Slot = 0 },
		"队号越界":     func(p *Plan) { p.Slots[1].Slot = 21 },
		"冒用队伍":     func(p *Plan) { p.Slots[1].TeamID = "a" },
		"非正选队":     func(p *Plan) { p.Slots[1].TeamID = "c" },
		"缺队":       func(p *Plan) { p.Slots = p.Slots[:1] },
		"全角及大小写重名": func(p *Plan) { p.Slots[0].Name = "Ｌａｂ０２" },
		"规范组合重名":   func(p *Plan) { p.Slots[0].Name = "e\u0301"; p.Slots[1].Name = "É" },
		"不可见字符":    func(p *Plan) { p.Slots[0].Name = "甲\u200B队" },
		"控制字符":     func(p *Plan) { p.Slots[0].Name = "甲\n队" },
		"无效编码":     func(p *Plan) { p.Slots[0].Name = string([]byte{0xff}) },
		"空队名":      func(p *Plan) { p.Slots[0].Name = "" },
		"前后空格":     func(p *Plan) { p.Slots[0].Name = " 甲" },
		"队名过长":     func(p *Plan) { p.Slots[0].Name = strings.Repeat("甲", 17) },
		"同图冲突":     func(p *Plan) { p.Slots[0].Spots[planNight] = "humbert" },
		"跨图误选":     func(p *Plan) { p.Slots[0].Spots[planStorm] = "resort" },
		"未知模式":     func(p *Plan) { p.Slots[0].Spots["unknown"] = "" },
		"无效地图":     func(p *Plan) { p.Rounds[0].Playlist = "SIM_STORM" },
		"无局次":      func(p *Plan) { p.Rounds = nil },
		"超过上限":     func(p *Plan) { p.Rounds = make([]Round, 33) },
	} {
		p := NewPlan(roster, 1, nil)
		change(&p)
		if p.Validate(roster) == nil {
			t.Errorf("%s 应被拒绝", label)
		}
	}
	p := NewPlan(roster, 1, nil)
	p.Slots[0].Name = strings.Repeat("甲", 16)
	p.Slots[0].Spots[planNight] = ""
	p.Slots[1].Spots[planNight] = ""
	if err := p.Validate(roster); err != nil {
		t.Fatalf("应允许 16 字队名和多个未选点的队伍 %v", err)
	}
	if tooMany := make([]RosterTeam, 21); NewPlan(tooMany, 1, nil).Validate(tooMany) == nil {
		t.Fatal("超过 20 队不可用")
	}
}

func TestLivePlanManualBanAudit(t *testing.T) {
	roster := planRoster()
	p := NewPlan(roster, 1, nil)
	p.Rounds[0] = Round{Playlist: planNight, Manual: true, Reason: "裁判确认抽签", Bans: []string{"mad_maggie"}}
	if err := p.Validate(roster); err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, l := range apexrules.Legends() {
		all = append(all, l.Key)
	}
	for _, r := range []Round{
		{Bans: []string{"ash"}}, {Reason: "自动模式不能留存人工原因"},
		{Manual: true}, {Manual: true, Reason: " "}, {Manual: true, Reason: strings.Repeat("甲", 101)},
		{Manual: true, Reason: "复核", Bans: []string{"MadMaggie"}},
		{Manual: true, Reason: "复核", Bans: []string{"ash", "ash"}},
		{Manual: true, Reason: "复核", Bans: []string{"unknown"}},
		{Manual: true, Reason: "复核", Bans: all},
	} {
		r.Playlist = planStorm
		p.Rounds[0] = r
		if p.Validate(roster) == nil {
			t.Errorf("无效的人工禁用配置 %+v", r)
		}
	}
	p.Rounds[0] = Round{Playlist: planDay, Manual: true, Reason: "裁判确认恢复全开放"}
	if err := p.Validate(roster); err != nil {
		t.Fatal(err)
	}
}

func planRoom() apexwire.Room {
	r := apexwire.Room{
		Token: "synthetic-room", Players: 1, Observers: 1, Settings: apexwire.Settings{PlaylistName: planWorld, AdminChat: true},
		Legends: []apexwire.Legend{{Reference: "PathFinder", Banned: true}, {Reference: "unmapped", Name: "疯玛吉"}, {Reference: "Ash"}},
	}
	for i := range 20 {
		r.Teams = append(r.Teams, apexwire.Team{ID: i + 2})
	}
	r.Teams[2].Name = "上一轮"
	r.Teams[2].SpawnPoint = 3
	r.Teams[3].SpawnPoint = -1
	return r
}

func TestLiveTargetEmptySlotsAndScopes(t *testing.T) {
	room := planRoom()
	c := Config{Scope: All, Game: 2, Playlist: planStorm, Slots: NewPlan(planRoster(), 1, nil).Slots, Bans: []string{"mad_maggie"}}
	out, err := targetFor(room, c)
	if err != nil {
		t.Fatal(err)
	}
	if out.Teams[0].Name != "演练甲" || out.Teams[0].SpawnPoint != 1 || out.Teams[1].SpawnPoint != 23 ||
		out.Teams[2].Name != "" || out.Teams[2].SpawnPoint != -1 || out.Teams[3].SpawnPoint != -1 || out.Teams[4].SpawnPoint != 0 {
		t.Fatalf("空位应清旧名及旧点，同时保留默认的 0 与主动取消的 -1 %+v", out.Teams[:5])
	}
	if out.Settings.PlaylistName != planStorm || !out.Settings.AdminChat || !reflect.DeepEqual(room, planRoom()) {
		t.Fatal("只应修改目标副本的指定配置")
	}
	if !slices.Equal(bannedRefs(out), []string{"unmapped"}) {
		t.Fatal("禁用写入应保留房间返回的原始引用")
	}
	if msg, err := announcement(out); err != nil || msg != "Legends Ban: Mad Maggie" {
		t.Fatalf("公告错误 %q / %v", msg, err)
	}
	for _, scope := range []string{Names, Drops, Bans} {
		c.Scope = scope
		got, err := targetFor(room, c)
		if err != nil {
			t.Fatal(err)
		}
		if (got.Teams[0].Name == "演练甲") != (scope == Names) ||
			(got.Settings.PlaylistName == planStorm) != (scope == Drops) || (got.Teams[0].SpawnPoint == 1) != (scope == Drops) ||
			(got.Legends[1].Banned) != (scope == Bans) {
			t.Fatalf("单项操作越界 %s", scope)
		}
	}
	room.Teams[2].Players = 1
	for _, scope := range []string{Names, Drops, All} {
		c.Scope = scope
		if _, err := targetFor(room, c); err == nil {
			t.Fatalf("%s 不可清空有玩家但未分配的队位", scope)
		}
	}
	if _, err := targetFor(planRoom(), Config{Scope: Names}); err == nil {
		t.Fatal("无正选名单时不能整房清名")
	}
	if _, err := targetFor(planRoom(), Config{Scope: "unknown"}); err == nil {
		t.Fatal("未知操作范围应拒绝")
	}
}

func TestLiveRoomGuards(t *testing.T) {
	if err := checkRoom(planRoom(), "test"); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*apexwire.Room){
		func(r *apexwire.Room) { r.Token = "" },
		func(r *apexwire.Room) { r.Teams = r.Teams[:19] },
		func(r *apexwire.Room) { r.Teams[0].ID = 1 },
		func(r *apexwire.Room) { r.Teams[0].Players = 1 },
		func(r *apexwire.Room) { r.Players = 2 },
		func(r *apexwire.Room) { r.Observers = 0 },
		func(r *apexwire.Room) { r.Legends = nil },
	} {
		r := planRoom()
		change(&r)
		if err := checkRoom(r, "test"); err == nil {
			t.Fatal("测试模式仅允许管理员独自在观察席的完整房间")
		}
	}
	if checkRoom(planRoom(), "read") == nil {
		t.Fatal("只读模式不应写入")
	}
	for _, keys := range [][]string{{"ash", "ash"}, {"unsupported"}, {"mad_maggie", "pathfinder", "ash"}} {
		if _, err := targetFor(planRoom(), Config{Scope: Bans, Bans: keys}); err == nil {
			t.Errorf("应拒绝 %v", keys)
		}
	}
	for _, extra := range []apexwire.Legend{{Reference: "unknown", Banned: true}, {Reference: "pathfinder"}} {
		r := planRoom()
		r.Legends = append(r.Legends, extra)
		if _, err := targetFor(r, Config{Scope: Bans}); err == nil {
			t.Fatal("不能覆盖未知禁用或重复英雄")
		}
	}
}

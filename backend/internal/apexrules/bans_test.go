package apexrules

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func team(score, place int, keys ...string) Team {
	t := Team{Score: score, Place: place}
	for _, k := range keys {
		t.Players = append(t.Players, Player{Key: k})
	}
	return t
}

func game(n int, teams ...Team) Game { return Game{Number: n, Teams: teams} }

func result(t *testing.T, games ...Game) Report {
	t.Helper()
	got, err := Calculate(games)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Bans) != len(games) || got.CanApply != (len(got.Warnings) == 0) {
		t.Fatalf("每局应净增一名，有冲突不能直接采用 %+v", got)
	}
	return got
}

func requireError(t *testing.T, reason string, games ...Game) {
	t.Helper()
	got, err := Calculate(games)
	if err == nil || !strings.Contains(err.Error(), reason) || got.CanApply || len(got.Bans) > 0 {
		t.Fatalf("预期因 %q 暂停，得到 %+v / %v", reason, got, err)
	}
}

func TestSeriesAndRecalculation(t *testing.T) {
	empty := result(t)
	b, err := json.Marshal(empty)
	if err != nil || string(b) != `{"bans":[],"steps":[],"warnings":[],"canApply":true}` {
		t.Fatalf("首局应全开放 %s / %v", b, err)
	}
	first := game(1, team(12, 0, "ash", "crypto"), team(9, 0, "ash", "crypto"), team(7, 0, "ash", "seer"))
	second := game(2, team(14, 0, "seer"), team(7, 0, "crypto"))
	r := result(t, first, second)
	if !slices.Equal(r.Bans, []string{"ash", "crypto"}) || !slices.Equal(r.Steps, []Step{
		{Game: 1, Key: "ash", Count: 3, Reason: "本局选用队数最多"},
		{Game: 2, Key: "crypto", Count: 1, Reason: "系列累计选用队数"},
	}) || !r.CanApply {
		t.Fatalf("先看本局，再看系列累计 %+v", r)
	}
	if !reflect.DeepEqual(result(t, first, second), r) || !slices.Equal(result(t, first).Bans, []string{"ash"}) {
		t.Fatal("重算不应累计先前结果")
	}
	requireError(t, "连续", first, first)
	requireError(t, "连续", second)
}

func TestTeamTiebreak(t *testing.T) {
	first := game(1, team(20, 0, "ash", "crypto", "seer"), team(16, 0, "ash", "crypto"), team(15, 0, "seer"), team(8, 4, "ash", "seer"), team(8, 3, "crypto"))
	// 全选队跳过，16 分队将三人缩至两人，8 分队以名次决定最后一人。
	before, _ := json.Marshal(first)
	r := result(t, first)
	after, _ := json.Marshal(first)
	if r.Steps[0] != (Step{Game: 1, Key: "crypto", Count: 3, Reason: "本局高分队选择"}) || string(before) != string(after) {
		t.Fatalf("高分队依次破同分且不能修改输入 %+v", r)
	}
	slices.Reverse(first.Teams)
	if !reflect.DeepEqual(r, result(t, first)) {
		t.Fatal("输入顺序不能影响计算")
	}
	if result(t, game(1, team(13, 9, "ash"), team(12, 1, "seer"))).Bans[0] != "ash" {
		t.Fatal("单局得分应优先于名次")
	}
	requireError(t, "名次", game(1, team(12, 0, "ash"), team(12, 2, "seer")))
	same := game(1, team(12, 0, "ash", "seer"), team(12, 0, "seer", "crypto"), team(6, 0, "ash", "crypto"))
	if result(t, same).Bans[0] != "seer" {
		t.Fatal("同分队的选取顺序无关时不应要求名次")
	}
}

func TestStatsOnlyRequiredForRemainingTies(t *testing.T) {
	a := team(12, 1, "ash", "seer", "loba")
	b := team(11, 2, "ash", "seer")
	requireError(t, "击杀", game(1, a, b))
	// 罗芭没有并列；另外两人以本局总击杀区分，伤害均缺失也可判定。
	a.Players[0].Kills = new(1)
	a.Players[1].Kills = new(2)
	b.Players[0].Kills = new(2)
	b.Players[1].Kills = new(0)
	r := result(t, game(1, a, b))
	if r.Bans[0] != "ash" || r.Steps[0].Reason != "本局英雄击杀" {
		t.Fatalf("击杀破同分 %+v", r)
	}
	b.Players[1].Kills = new(1)
	requireError(t, "伤害", game(1, a, b))
	a.Players[0].Damage = new(150)
	a.Players[1].Damage = new(80)
	b.Players[0].Damage = new(0)
	b.Players[1].Damage = new(98)
	r = result(t, game(1, a, b))
	if r.Bans[0] != "seer" || r.Steps[0].Reason != "本局英雄伤害" {
		t.Fatalf("伤害破同分 %+v", r)
	}
	// 三人同时出场，击杀已淘汰一人，无需该人的伤害。
	a.Players[0].Kills = new(2)
	a.Players[2].Kills = new(0)
	if result(t, game(1, a)).Bans[0] != "ash" {
		t.Fatal("只比较仍并列的传奇")
	}
}

func TestDrawsMustBeRecordedForMatchingStep(t *testing.T) {
	tied := team(10, 0, "seer", "ash")
	for i := range tied.Players {
		tied.Players[i].Kills = new(0)
		tied.Players[i].Damage = new(0)
	}
	first := game(1, tied)
	for _, draws := range []map[int]string{nil, {1: "crypto"}, {2: "seer"}, {1: "seer", 2: "ash"}} {
		first.Draws = draws
		requireError(t, "抽签", first)
	}
	first.Draws = map[int]string{1: "seer"}
	r := result(t, first)
	if r.Steps[0].Reason != "同分抽签" || r.Bans[0] != "seer" || !reflect.DeepEqual(result(t, first), r) {
		t.Fatalf("应复用已记录的决定 %+v", r)
	}
	first.Teams = []Team{team(1, 0, "seer")}
	requireError(t, "抽签", first)
	prev := singlePicks("catalyst", "caustic", "rampart")
	tied.Players = append(tied.Players, Player{Key: "wattson"})
	next := game(4, tied, team(9, 0, "wattson"))
	requireError(t, "第 2 次", append(prev, next)...)
	next.Draws = map[int]string{2: "ash"}
	if result(t, append(prev, next)...).Bans[3] != "ash" {
		t.Fatal("补禁时应使用对应次序的抽签记录")
	}
}

func singlePicks(keys ...string) []Game {
	var out []Game
	for i, k := range keys {
		out = append(out, game(i+1, team(12, 0, k)))
	}
	return out
}

func TestReleaseOldestAndRepeat(t *testing.T) {
	prev := singlePicks("catalyst", "caustic", "rampart", "fuse", "mad_maggie", "revenant", "ballistic")
	next := game(8, team(12, 0, "wattson", "bangalore", "seer"), team(9, 0, "wattson", "bangalore"), team(7, 0, "wattson"))
	games := append(prev, next)
	r := result(t, games...)
	if !slices.Equal(r.Bans, []string{"caustic", "rampart", "mad_maggie", "revenant", "ballistic", "wattson", "bangalore", "seer"}) ||
		!slices.Equal(r.Steps[7:], []Step{
			{Game: 8, Key: "wattson", Count: 3, Freed: "catalyst", Reason: "本局选用队数最多"},
			{Game: 8, Key: "bangalore", Count: 2, Freed: "fuse", Reason: "本局选用队数最多"},
			{Game: 8, Key: "seer", Count: 1, Reason: "本局选用队数最多"},
		}) {
		t.Fatalf("连续清空两个职业应各解禁最早一人并补禁 %+v", r)
	}
	// 上一局释放的卡特莉丝可再次参赛，控制职业再次清空时释放侵蚀。
	games = append(games, game(9, team(7, 0, "catalyst", "crypto"), team(5, 0, "catalyst")))
	if r = result(t, games...); !r.CanApply || r.Steps[10].Freed != "caustic" {
		t.Fatalf("解禁后应可正常使用 %+v", r)
	}
	requireError(t, "补禁", append(prev[:3:3], game(4, team(9, 0, "wattson")))...)
	requireError(t, "补禁", append(prev[:3:3], game(4, team(9, 0, "wattson", "catalyst")))...)
}

func TestConflictCanOnlyPreview(t *testing.T) {
	requireError(t, "前局禁用", singlePicks("ash", "ash")...)
	r := result(t, game(1, team(12, 0, "ash")), game(2, team(10, 0, "ash", "seer"), team(9, 0, "ash")))
	if r.CanApply || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "第 2 局有 2 队用了按前局应禁的艾许") || !slices.Equal(r.Bans, []string{"ash", "seer"}) {
		t.Fatalf("已禁英雄出场应阻止直接采用 %+v", r)
	}
}

func TestFullLobbyAndSeriesLimit(t *testing.T) {
	// 满房 60 名参赛选手，英雄选用次数按队计算。
	var teams []Team
	for i := range 20 {
		if i < 10 {
			teams = append(teams, team(0, i+1, "mad_maggie", "seer", "wattson"))
		} else {
			teams = append(teams, team(0, i+1, "mad_maggie", "pathfinder", "alter"))
		}
	}
	r := result(t, game(1, teams...))
	if r.Steps[0].Count != 20 || r.Bans[0] != "mad_maggie" {
		t.Fatalf("满房计数错误 %+v", r)
	}

	// 当前名单中每个职业保留一名，最多可累计 23 个禁用。
	reserved := make(map[string]bool)
	var keys []string
	for _, l := range Legends() {
		if reserved[l.Class] {
			keys = append(keys, l.Key)
		}
		reserved[l.Class] = true
	}
	r = result(t, singlePicks(keys...)...)
	if len(r.Bans) != 23 || !slices.Equal(r.Bans, keys) || !r.CanApply {
		t.Fatalf("应保留每个职业最后一名 %+v", r)
	}
}

func TestInvalidGameData(t *testing.T) {
	for _, bad := range []struct {
		reason string
		teams  []Team
	}{
		{"参赛队", nil}, {"参赛队", make([]Team, 21)},
		{"分数", []Team{team(-1, 1, "ash")}},
		{"名次", []Team{team(0, 21, "ash")}},
		{"名次", []Team{team(4, 1, "ash"), team(1, 1, "seer")}},
		{"选手记录", []Team{team(0, 1)}},
		{"选手记录", []Team{team(0, 1, "ash", "seer", "crypto", "loba")}},
		{"未识别", []Team{team(0, 1, "unknown")}},
		{"重复", []Team{team(0, 1, "ash", "ash")}},
		{"超出范围", []Team{{Players: []Player{{Key: "ash", Kills: new(-1)}}}}},
		{"超出范围", []Team{{Players: []Player{{Key: "ash", Damage: new(1_000_001)}}}}},
	} {
		requireError(t, bad.reason, game(1, bad.teams...))
	}
	requireError(t, "有效局数", make([]Game, 24)...)
}

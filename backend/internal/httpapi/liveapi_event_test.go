package httpapi

import (
	"errors"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/YtMour/ApexNexus/backend/internal/apexcontrol"
	"github.com/YtMour/ApexNexus/backend/internal/apexrules"
	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/YtMour/ApexNexus/backend/internal/service"
)

func syntheticLiveEvent(t *testing.T) (liveEvent, roomRequest) {
	t.Helper()
	roster := []apexcontrol.RosterTeam{
		{TeamID: "team-a", Name: "演练甲", Picks: map[string]string{"storm-point": "checkpoint"}},
		{TeamID: "team-b", Name: "演练乙", Picks: map[string]string{"storm-point": "mountain-lift"}},
	}
	p := apexcontrol.NewPlan(roster, 3, []string{"worlds-edge", "storm-point", "olympus"})
	p.Revision = 3
	first, err := apexrules.Calculate(nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := apexrules.Calculate([]apexrules.Game{{
		Number: 1, Teams: []apexrules.Team{
			{Score: 14, Place: 1, Players: []apexrules.Player{{Key: "pathfinder"}, {Key: "ash"}}},
			{Score: 12, Place: 2, Players: []apexrules.Player{{Key: "pathfinder"}, {Key: "seer"}}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	data := liveEvent{
		ID: "lab-event", Status: model.TStatusOngoing, Total: 3, Roster: roster, Source: p.Source, Plan: p, Next: 2,
		Reports: []liveReport{{Report: first}, {Report: second}},
	}
	req := roomRequest{Event: data.ID, Scope: apexcontrol.All, Game: 2, Revision: p.Revision, ExpectedBans: []string{"pathfinder"}}
	return data, req
}

func requireLiveStatus(t *testing.T, data liveEvent, body roomRequest, want int) {
	t.Helper()
	_, err := data.config(body)
	var app *service.AppError
	if !errors.As(err, &app) || app.Status != want {
		t.Fatalf("预期 HTTP %d，得到 %v", want, err)
	}
}

func TestLiveConfigUsesSavedPlanAndRecomputedBans(t *testing.T) {
	data, body := syntheticLiveEvent(t)
	for _, scope := range []string{apexcontrol.All, apexcontrol.Bans} {
		body.Scope = scope
		got, err := data.config(body)
		if err != nil {
			t.Fatal(err)
		}
		if got.Game != 2 || got.Scope != scope || got.Playlist != "tropic_new_spawn_pm" ||
			!reflect.DeepEqual(got.Slots, data.Plan.Slots) || !slices.Equal(got.Bans, []string{"pathfinder"}) {
			t.Fatalf("未使用已保存的场次配置或最新推演 %+v", got)
		}
		changed := body
		changed.ExpectedBans = []string{"ash"}
		requireLiveStatus(t, data, changed, http.StatusConflict)
		changed.ExpectedBans = nil
		requireLiveStatus(t, data, changed, http.StatusConflict)
	}
	body.Game = 1
	body.ExpectedBans = nil
	got, err := data.config(body)
	if err != nil || len(got.Bans) != 0 || got.Playlist != "des_new_spawn_pm" {
		t.Fatalf("第一局应全开放 %+v / %v", got, err)
	}
}

func TestLiveLineupBoundToWebsiteAndMapNotSchedule(t *testing.T) {
	template := func() (liveEvent, roomRequest) {
		d, r := syntheticLiveEvent(t)
		d.Total = 1
		d.Plan.Rounds = d.Plan.Rounds[:1]
		d.Landing = liveLanding{Mode: model.LandingDraft, Done: true, Maps: []string{"olympus", "storm-point", "edistrict"}}
		d.Reports = nil
		r.Scope = apexcontrol.Lineup
		r.Game = 0
		r.Source = d.Source
		r.Playlist = "tropic_new_spawn_pm"
		return d, r
	}
	d, r := template()
	cfg, err := d.config(r)
	if err != nil || len(cfg.Bans) != 0 || cfg.Playlist != r.Playlist || cfg.Scope != apexcontrol.Lineup || cfg.Slots[0].Spots[r.Playlist] != "checkpoint" {
		t.Fatal(cfg, err)
	}
	for _, change := range []func(*liveEvent, *roomRequest){
		func(d *liveEvent, r *roomRequest) { r.Playlist = "des_new_spawn_pm" },
		func(d *liveEvent, r *roomRequest) { r.Playlist = "oly_new_spawn_pm" },
		func(d *liveEvent, r *roomRequest) { r.Playlist = "" },
		func(d *liveEvent, r *roomRequest) { r.Source = "old" },
		func(d *liveEvent, r *roomRequest) { d.Landing.Mode = model.LandingRandom },
		func(d *liveEvent, r *roomRequest) { d.Landing.Done = false },
		func(d *liveEvent, r *roomRequest) { d.Plan.Slots[0].Spots[r.Playlist] = "mill" },
		func(d *liveEvent, r *roomRequest) { d.Roster[0].Picks["storm-point"] = "mill" },
		func(d *liveEvent, r *roomRequest) { d.Roster[0].Name = "改名" },
		func(d *liveEvent, r *roomRequest) { r.Revision-- },
	} {
		d, r = template()
		change(&d, &r)
		requireLiveStatus(t, d, r, 409)
	}
}

func TestLiveConfigRefusesStaleOrInvalidRequests(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		edit   func(*liveEvent, *roomRequest)
	}{
		{"未保存", 409, func(d *liveEvent, r *roomRequest) { d.Plan.Revision = 0; r.Revision = 0 }},
		{"旧版本", 409, func(d *liveEvent, r *roomRequest) { r.Revision-- }},
		{"未来版本", 409, func(d *liveEvent, r *roomRequest) { r.Revision++ }},
		{"非当前名单来源", 409, func(d *liveEvent, r *roomRequest) { d.Plan.Source = "unknown" }},
		{"报名名单已变更", 409, func(d *liveEvent, r *roomRequest) { d.Roster[0].TeamID = "replacement" }},
		{"站内落点已变更", 409, func(d *liveEvent, r *roomRequest) { d.Roster[0].Picks["storm-point"] = "mill" }},
		{"赛事取消", 409, func(d *liveEvent, r *roomRequest) { d.Status = model.TStatusCancelled }},
		{"赛事结束", 409, func(d *liveEvent, r *roomRequest) { d.Status = model.TStatusFinished }},
		{"局号为零", 400, func(d *liveEvent, r *roomRequest) { r.Game = 0 }},
		{"局号越界", 400, func(d *liveEvent, r *roomRequest) { r.Game = 4 }},
		{"未知范围", 400, func(d *liveEvent, r *roomRequest) { r.Scope = "unknown" }},
		{"缺少范围", 400, func(d *liveEvent, r *roomRequest) { r.Scope = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, body := syntheticLiveEvent(t)
			tc.edit(&data, &body)
			requireLiveStatus(t, data, body, tc.status)
		})
	}
}

func TestLiveConfigRequiresPriorGamesOnlyForAutomaticBans(t *testing.T) {
	data, body := syntheticLiveEvent(t)
	body.Game = 3
	body.ExpectedBans = nil
	for _, scope := range []string{apexcontrol.All, apexcontrol.Bans} {
		body.Scope = scope
		requireLiveStatus(t, data, body, http.StatusConflict)
	}
	data.Reports = append(data.Reports, liveReport{Report: apexrules.Report{CanApply: false, Warnings: []string{"已禁英雄出场"}}})
	requireLiveStatus(t, data, body, http.StatusConflict)
	data.Reports[2] = liveReport{Problem: "缺少英雄记录"}
	requireLiveStatus(t, data, body, http.StatusConflict)
	for _, scope := range []string{apexcontrol.Names, apexcontrol.Drops} {
		body.Scope = scope
		got, err := data.config(body)
		if err != nil || len(got.Bans) != 0 || got.Playlist != "oly_new_spawn_pm" {
			t.Fatalf("仅同步队名或落点不依赖前局禁用 %+v / %v", got, err)
		}
	}
}

func TestLiveConfigManualOverrideRequiresConfirmation(t *testing.T) {
	data, body := syntheticLiveEvent(t)
	body.Game = 3
	round := &data.Plan.Rounds[2]
	round.Manual = true
	round.Bans = []string{"mad_maggie", "ash"}
	body.ExpectedBans = slices.Clone(round.Bans)
	requireLiveStatus(t, data, body, http.StatusConflict)
	round.Reason = "裁判确认本局抽签结果"
	got, err := data.config(body)
	if err != nil || !slices.Equal(got.Bans, round.Bans) {
		t.Fatalf("人工覆盖应采用已审核的站内 key %+v / %v", got, err)
	}
	body.ExpectedBans[0] = "seer"
	requireLiveStatus(t, data, body, http.StatusConflict)
	round.Bans = nil
	body.ExpectedBans = nil
	if got, err = data.config(body); err != nil || len(got.Bans) != 0 {
		t.Fatalf("人工确认全开放失败 %+v / %v", got, err)
	}
	round.Manual = false
	round.Reason = ""
	requireLiveStatus(t, data, body, http.StatusConflict)
}

func TestLiveOrigin(t *testing.T) {
	for _, raw := range []string{
		"wss://lab.example.invalid", "wss://lab.example.invalid:443",
		"ws://127.0.0.1:1", "ws://127.0.0.1:65535",
	} {
		if got := liveOrigin(raw); got != raw {
			t.Errorf("%q 应保留，得到 %q", raw, got)
		}
	}
	for _, raw := range []string{
		"", "lab.example.invalid", "https://lab.example.invalid", "wss:///lab", "wss://lab.example.invalid:",
		"wss://lab.example.invalid:8443", "wss://lab.example.invalid:0", "wss://lab.example.invalid:bad",
		"wss://lab.example.invalid/", "wss://lab.example.invalid/v1", "wss://lab.example.invalid?",
		"wss://lab.example.invalid?a=1", "wss://lab.example.invalid#", "wss://lab.example.invalid#x",
		"wss://user@lab.example.invalid", "wss://user:pass@lab.example.invalid",
		"wss://lab.example.invalid,other.invalid", "wss://lab.example.invalid%2f",
		"wss://lab.example.invalid\\path", "wss://lab.example.invalid\r\n", "wss://lab.example.invalid ",
		"ws://lab.example.invalid:80", "ws://localhost:3000", "ws://[::1]:3000", "ws://127.0.0.2:3000",
		"ws://127.0.0.1", "ws://127.0.0.1:0", "ws://127.0.0.1:65536", "ws://127.0.0.1:999999999999",
		"ws://127.0.0.1:3000/path", "ws://127.0.0.1:3000?query", "ws://127.0.0.1:3000#fragment",
	} {
		if got := liveOrigin(raw); got != "" {
			t.Errorf("应拒绝 %q，得到 %q", raw, got)
		}
	}
}

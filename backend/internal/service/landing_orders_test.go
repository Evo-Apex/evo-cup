package service

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
)

func TestLandingDraftAllOrdersKeepEachTeamOncePerRound(t *testing.T) {
	for n := 1; n <= 20; n++ {
		ids := make([]string, n)
		for i := range ids {
			ids[i] = fmt.Sprintf("team%02d", i+1)
		}
		for _, mode := range []string{model.LandingOrderBalanced, model.LandingOrderStraight, model.LandingOrderSnake, model.LandingOrderElo} {
			t.Run(fmt.Sprintf("%s-%02d", mode, n), func(t *testing.T) {
				st := newLandingState(ids, 3, mode)
				if len(st.Rounds) != 3 || !slices.Equal(st.Order, ids) || !slices.Equal(st.Rounds[0], ids) {
					t.Fatal("首轮未保留抽签结果")
				}
				sums := make(map[string]int)
				var expected []string
				for r, row := range st.Rounds {
					sorted := slices.Clone(row)
					slices.Sort(sorted)
					if !slices.Equal(sorted, ids) {
						t.Fatalf("第 %d 轮遗漏或重复 %v", r+1, row)
					}
					if mode != model.LandingOrderBalanced {
						want := slices.Clone(ids)
						if mode == model.LandingOrderSnake && r == 1 {
							slices.Reverse(want)
						}
						if !slices.Equal(want, row) {
							t.Fatalf("顺序 %v，预期 %v", row, want)
						}
					}
					for i, id := range row {
						sums[id] += i + 1
					}
					expected = append(expected, row...)
				}
				if mode == model.LandingOrderBalanced {
					for team, sum := range sums {
						if sum < 3*(n+1)/2 || sum > (3*(n+1)+1)/2 {
							t.Fatalf("%s 三轮之和为 %d", team, sum)
						}
					}
				}
				raw, err := json.Marshal(st)
				if err != nil {
					t.Fatal(err)
				}
				var copy model.LandingState
				if err := json.Unmarshal(raw, &copy); err != nil {
					t.Fatal(err)
				}
				if !nextLandingTurn(&copy, landingT0) || !slices.Equal(playLanding(&copy), expected) {
					t.Fatal("保存、重新加载后的实际选点顺序错误")
				}
				if !reflect.DeepEqual(copy.Rounds, st.Rounds) {
					t.Fatal("推进轮次不应修改初始顺位")
				}
				st.Queue[0] = "changed"
				if st.Rounds[0][0] == "changed" || ids[0] == "changed" {
					t.Fatal("顺位不能与运行队列共用底层数组")
				}
			})
		}
	}
}

func TestLandingBalancedNeedsThreeDistinctMaps(t *testing.T) {
	in := landingInput{Mode: model.LandingDraft, Maps: []string{"olympus", "storm-point", "edistrict"}, Order: model.LandingOrderBalanced, Seconds: 40}
	if got, err := normalizeLanding(in); err != nil || got.Order != in.Order || got.Seconds != 40 {
		t.Fatal(got, err)
	}
	for _, maps := range [][]string{nil, {"olympus"}, {"olympus", "storm-point"}, {"olympus", "storm-point", "olympus"}, {"olympus", "storm-point", "worlds-edge", "edistrict"}} {
		bad := in
		bad.Maps = maps
		if _, err := normalizeLanding(bad); err == nil {
			t.Errorf("应拒绝 %v", maps)
		}
	}
	in.Order = ""
	if got, err := normalizeLanding(in); err != nil || got.Order != model.LandingOrderSnake {
		t.Fatal(got, err)
	}
}

func TestLandingLateSubmissionAndPublicView(t *testing.T) {
	b := &landingBoard{setting: landingInput{Mode: model.LandingDraft, Seconds: 40}, teams: map[string]*model.Team{"a": {CaptainID: "captain"}, "b": {CaptainID: "other"}}}
	st := newLandingState([]string{"a", "b"}, 3, model.LandingOrderStraight)
	nextLandingTurn(st, landingT0)
	end := landingT0.Add(40 * time.Second)
	if err := b.checkTurn(st, "a", &end); err != nil {
		t.Fatal(err)
	}
	if b.checkTurn(st, "b", &end) == nil || b.checkTurn(st, "a", nil) == nil || b.checkTurn(st, "", &end) == nil {
		t.Fatal("队伍和截止时刻须成对校验")
	}
	if !advanceLanding(st, end, b.turn()) || st.Current != "b" {
		t.Fatal(st.Current)
	}
	if b.checkTurn(st, "a", &end) == nil || b.checkTurn(st, "b", &end) == nil {
		t.Fatal("旧代选请求仍然生效")
	}
	if b.lateCaptain(st, "captain", "olympus", end) != "a" || b.lateCaptain(st, "member", "olympus", end) != "" ||
		b.lateCaptain(st, "captain", "olympus", end.Add(56*time.Second)) != "" {
		t.Fatal("宽限越权或超时")
	}
	b.picks = []model.LandingPick{{TeamID: "a", Map: "olympus"}}
	if b.lateCaptain(st, "captain", "olympus", end) != "" {
		t.Fatal("同一张图不能重复使用宽限")
	}
	delete(b.teams, "a")
	if b.lateCaptain(st, "captain", "storm-point", end) != "" {
		t.Fatal("已退赛的队仍能使用宽限")
	}
	own := &LandingView{MyTeamID: "a", Current: "b", CanPick: true, CanManage: true, CanReturn: true}
	shared := own.public()
	if shared.MyTeamID != "" || shared.CanPick || shared.CanManage || shared.CanReturn || shared.Current != "b" || !own.CanPick || own.MyTeamID == "" {
		t.Fatal("公开广播包含个人操作权限，或修改了个人响应")
	}
}

func TestLandingStartedDraftDoesNotRedrawOrAcceptAfterClose(t *testing.T) {
	st := newLandingState([]string{"a", "b", "c"}, 3, model.LandingOrderBalanced)
	nextLandingTurn(st, landingT0)
	before := slices.Clone(st.Queue)
	if !syncLandingTeams(st, []string{"a", "c", "d"}, 3, landingT0) || len(st.Rounds) != 0 || st.Current != "a" {
		t.Fatal("递补不得重新抽签")
	}
	want := append(slices.DeleteFunc(before, func(id string) bool { return id == "b" }), "d", "d", "d")
	if !slices.Equal(st.Queue, want) {
		t.Fatal(st.Queue)
	}
	b := &landingBoard{tournament: &model.Tournament{Status: model.TStatusCheckin}, setting: landingInput{Mode: model.LandingDraft}, draft: &model.LandingProgress{State: st, StartedAt: &landingT0}}
	if _, err := b.picking(); err != nil {
		t.Fatal(err)
	}
	for _, status := range []model.TournamentStatus{model.TStatusCancelled, model.TStatusFinished, model.TStatusOngoing} {
		b.tournament.Status = status
		if _, err := b.picking(); err == nil {
			t.Fatal("不允许修改已停选的比赛", status)
		}
	}
}

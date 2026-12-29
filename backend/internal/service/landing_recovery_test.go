package service

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
)

func TestLandingStartAndRedrawRespectClose(t *testing.T) {
	start := landingT0.Add(time.Hour)
	b := &landingBoard{
		tournament: &model.Tournament{StartsAt: start, Status: model.TStatusCheckin},
		setting:    landingInput{Mode: model.LandingDraft, Lead: 60, Seconds: 40},
		confirmed:  []string{"a", "b"}, draft: &model.LandingProgress{},
	}
	if !b.startAt().Equal(landingT0) {
		t.Fatal("默认报名截止不应改变原定开选时刻")
	}
	if at, err := b.redrawStart(landingT0.Add(-time.Minute)); err != nil || !at.Equal(landingT0) {
		t.Fatal("提前重抽不能提前开选", err)
	}
	closeAt := start.Add(-30 * time.Minute)
	b.tournament.RegistrationDeadline = &closeAt
	if !b.startAt().Equal(closeAt) {
		t.Fatal("开选时间早于实际报名截止")
	}
	if _, err := b.redrawStart(closeAt.Add(-time.Second)); err == nil {
		t.Fatal("报名尚未截止，不能清除现有进度")
	}
	b.draft.StartedAt = &closeAt
	for _, now := range []time.Time{closeAt, closeAt.Add(6 * time.Minute)} {
		at, err := b.redrawStart(now)
		if err != nil || !at.Equal(now) {
			t.Fatal("开选后重抽必须从现在重新计时", err)
		}
		st := newLandingState(b.confirmed, 3, model.LandingOrderBalanced)
		nextLandingTurn(st, at)
		if !advanceLanding(st, now.Add(39*time.Second), b.turn()) || st.Current != "a" || len(st.Miss) != 0 {
			t.Fatal("首队被提前判超时")
		}
	}
	if _, err := b.redrawStart(start.Add(-landingFinishLead)); err == nil {
		t.Fatal("到自动分点时限时不得清空旧选点")
	}
	b.confirmed = nil
	if _, err := b.redrawStart(closeAt); err == nil {
		t.Fatal("无人可抽时不得清空旧选点")
	}
}

func recoveryBoard(maps ...string) *landingBoard {
	return &landingBoard{
		setting: landingInput{Mode: model.LandingDraft, Maps: maps, Seconds: 40},
		teams:   map[string]*model.Team{"a": {ID: "a", CaptainID: "captain"}},
	}
}

func landForTest(t *testing.T, b *landingBoard, st *model.LandingState, team, mapID string, at time.Time) {
	t.Helper()
	if b.picked(team, mapID) {
		t.Fatal("重复选择同一张图")
	}
	b.picks = append(b.picks, model.LandingPick{TeamID: team, Map: mapID})
	b.finishPick(st, team, at)
}

func TestLandingMissCanBeRecoveredOnlyOnce(t *testing.T) {
	for _, how := range []string{"makeup", "deferred", "grace"} {
		t.Run(how, func(t *testing.T) {
			b := recoveryBoard("olympus", "storm-point")
			st := startLanding([]string{"a", "b", "c"}, 2, true)
			end := landingT0.Add(b.turn())
			if !advanceLanding(st, end, b.turn()) || st.Current != "b" {
				t.Fatal("首队未正确顺延")
			}
			if how != "deferred" && (!returnLandingTeam(st, "a") || returnLandingTeam(st, "a")) {
				t.Fatal("补选排队必须去重")
			}
			switch how {
			case "makeup":
				landForTest(t, b, st, "b", "olympus", end.Add(time.Second))
				if st.Current != "a" || !st.Makeup {
					t.Fatal("没有优先进入补选")
				}
			case "deferred":
				landForTest(t, b, st, "b", "olympus", end.Add(time.Second))
				landForTest(t, b, st, "c", "olympus", end.Add(2*time.Second))
				if st.Current != "a" || st.Makeup {
					t.Fatal("没有按原轮次顺延")
				}
			case "grace":
				b.prevCurrent, b.prevTurnAt = "a", landingT0
				if b.lateCaptain(st, "captain", "olympus", end.Add(time.Second)) != "a" {
					t.Fatal("刚超时的队长应有一次提交宽限")
				}
			}
			landForTest(t, b, st, "a", "olympus", end.Add(3*time.Second))
			if how == "grace" && (st.Current != "b" || !st.TurnAt.Equal(end) || !slices.Contains(st.Queue, "a")) {
				t.Fatal("宽限提交不应打断其他队或占用未来轮次")
			}
			if st.Miss["a"] != 1 || st.Recovered["a"] != 1 || slices.Contains(st.Ready, "a") ||
				canReturnLandingTeam(st, "a") || returnLandingTeam(st, "a") ||
				b.lateCaptain(st, "captain", "storm-point", end.Add(4*time.Second)) != "" {
				t.Fatal("同一次轮空被重复使用，或累计轮空被清零")
			}
			raw, err := json.Marshal(st)
			var restored model.LandingState
			if err != nil || json.Unmarshal(raw, &restored) != nil || canReturnLandingTeam(&restored, "a") {
				t.Fatal("进度重新加载后重复获得补选资格")
			}
		})
	}
}

func TestLandingMakeupTimeoutPreservesCredit(t *testing.T) {
	b := recoveryBoard("olympus")
	st := startLanding([]string{"a", "b", "c", "d"}, 1, false)
	end := landingT0.Add(b.turn())
	advanceLanding(st, end, b.turn())
	if !returnLandingTeam(st, "a") {
		t.Fatal("超时后应能排队")
	}
	landForTest(t, b, st, "b", "olympus", end)
	end = end.Add(b.turn())
	advanceLanding(st, end, b.turn())
	if st.Current != "c" || st.Miss["a"] != 1 || !slices.Contains(st.Away, "a") || !returnLandingTeam(st, "a") {
		t.Fatal("补选再次超时后应允许回来，不重复记轮空")
	}
	landForTest(t, b, st, "c", "olympus", end)
	landForTest(t, b, st, "a", "olympus", end.Add(time.Second))
	if st.Current != "d" || returnLandingTeam(st, "a") || !b.pickedAll("a") {
		t.Fatal("单图队伍已补完，不应再获得没有地图可选的空轮")
	}
}

func TestLandingLegacyCompleteTurnsAreSkipped(t *testing.T) {
	b := recoveryBoard("olympus")
	b.picks = []model.LandingPick{{TeamID: "a", Map: "olympus"}}
	for _, current := range []string{"a", "b"} {
		st := &model.LandingState{
			Order: []string{"a", "b", "c"}, Queue: []string{"a", "c"}, Ready: []string{"a"},
			Current: current, TurnAt: landingT0, Miss: map[string]int{"a": 1},
		}
		now := landingT0.Add(5 * time.Second)
		if !b.skipCompleted(st, now) || b.skipCompleted(st, now) || !slices.Equal(st.Order, []string{"a", "b", "c"}) {
			t.Fatal("清理旧版空轮应幂等，不能重新抽签")
		}
		if current == "a" && (st.Current != "c" || !st.TurnAt.Equal(now)) {
			t.Fatal("已选全的当前队应跳过并给下一队完整时间")
		}
		if current == "b" && (st.Current != "b" || !st.TurnAt.Equal(landingT0) || !slices.Equal(st.Queue, []string{"c"})) {
			t.Fatal("不应改变其他队的队列或倒计时")
		}
	}
}

func TestLandingCumulativeMissAndReplacement(t *testing.T) {
	st := startLanding([]string{"a", "b"}, 4, false)
	st.Miss = map[string]int{"a": landingMissLimit - 1}
	st.Recovered = map[string]int{"a": landingMissLimit - 1}
	advanceLanding(st, landingT0.Add(time.Minute), time.Minute)
	if st.Miss["a"] != landingMissLimit || !hasLandingMiss(st, "a") {
		t.Fatal("补选不得冲销三次轮空的系统代选判定")
	}
	if !syncLandingTeams(st, []string{"b", "c"}, 4, landingT0) || st.Recovered["a"] != 0 || st.Miss["a"] != 0 || st.ExpiredTeam != "" {
		t.Fatal("已退赛的队不应保留宽限或补选状态")
	}
}

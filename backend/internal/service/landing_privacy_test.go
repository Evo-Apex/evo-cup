package service

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/events"
	"github.com/YtMour/ApexNexus/backend/internal/model"
)

func privateLandingBoard() *landingBoard {
	now := time.Now().UTC()
	b := &landingBoard{
		tournament: &model.Tournament{
			ID: "event", CreatedBy: "host", Status: model.TStatusCheckin, StartsAt: now.Add(30 * time.Minute),
		},
		setting: landingInput{
			Mode: model.LandingDraft, Maps: []string{"olympus", "storm-point"},
			Order: model.LandingOrderSnake, Lead: 60, Seconds: 40,
		},
		confirmed: []string{"private-blue", "private-gold", "private-green"},
		teams:     make(map[string]*model.Team),
	}
	for _, id := range b.confirmed {
		b.teams[id] = &model.Team{ID: id, Name: id + "-name", Tag: id + "-tag", LogoURL: id + "-logo", CaptainID: id + "-captain"}
	}
	st := newLandingState(b.confirmed, 2, model.LandingOrderSnake)
	nextLandingTurn(st, now)
	finishLandingTurn(st, now)
	b.draft = &model.LandingProgress{TournamentID: "event", State: st, StartedAt: &now}
	b.picks = []model.LandingPick{
		{TeamID: "private-blue", Map: "storm-point", Spot: model.LandingMapByID("storm-point").Spots[0].ID},
		{TeamID: "private-gold", Map: "olympus", Spot: model.LandingMapByID("olympus").Spots[0].ID},
	}
	return b
}

func checkHiddenLanding(t *testing.T, v *LandingView) {
	t.Helper()
	if !v.RosterHidden || v.CanManage || v.CanPick || v.CanReturn || v.CanReset || v.TurnEnds != nil ||
		v.MyTeamID != "" || v.Current != "" || v.Makeup || v.Teams == nil || v.Upcoming == nil ||
		len(v.Teams)+len(v.Upcoming)+len(v.Rounds) != 0 {
		t.Fatal("未公布的名单包含选点身份、顺位或操作能力")
	}
	if len(v.Maps) != 2 {
		t.Fatal("应保留地图预览")
	}
	for _, m := range v.Maps {
		if m.ID == "" || m.Name == "" || m.Spots == nil || len(m.Spots) != 0 {
			t.Fatal("地图预览泄漏了选点或缺少必要字段")
		}
	}
	out, err := json.Marshal(v)
	if err != nil || bytes.Contains(out, []byte("private-")) {
		t.Fatal("公开 JSON 包含队伍身份")
	}
}

func TestLandingUnpublishedAndWithdrawn(t *testing.T) {
	b := privateLandingBoard()
	before, _ := json.Marshal(b.draft.State)
	checkHiddenLanding(t, b.viewFor(nil, nil))
	checkHiddenLanding(t, b.viewFor(&model.User{Role: model.RolePlayer, ID: "visitor"}, []string{"not-selected"}))
	checkHiddenLanding(t, b.viewFor(&model.User{Role: model.RoleOrganizer, ID: "other-host"}, nil))
	now := time.Now().UTC()
	for i := 0; i < 2; i++ {
		b.tournament.RosterPublishedAt = &now
		v := b.viewFor(nil, nil)
		if v.RosterHidden || len(v.Teams) != 3 || v.Teams[1].TeamID != "private-gold" || v.Current != "private-gold" ||
			v.TurnEnds == nil || len(v.Rounds) != 2 || !slices.Equal(v.Rounds[0], b.confirmed) ||
			!slices.Equal(v.Upcoming, b.draft.State.Queue) || v.Teams[0].Picks["storm-point"] != b.picks[0].Spot ||
			len(v.Maps[0].Spots) < 20 || v.CanReset {
			t.Fatal("公布后未完整恢复名单、地图与原选点顺序")
		}
		b.tournament.RosterPublishedAt = nil
		checkHiddenLanding(t, b.viewFor(nil, nil))
	}
	after, _ := json.Marshal(b.draft.State)
	if !bytes.Equal(before, after) {
		t.Fatal("名单展示不应修改选点进度")
	}
}

func TestLandingPrivateTeamViewAndCaptainChoices(t *testing.T) {
	b := privateLandingBoard()
	other := b.viewFor(&model.User{ID: "member", Role: model.RolePlayer}, []string{"private-blue"})
	if len(other.Teams) != 1 || other.MyTeamID != "private-blue" || other.Teams[0].TeamID != other.MyTeamID ||
		other.Current != "" || other.TurnEnds != nil || other.CanPick || other.CanManage || other.CanReset ||
		len(other.Maps[0].Spots) != 0 || len(other.Maps[1].Spots) != 1 || other.Maps[1].Spots[0].ID != b.picks[0].Spot {
		t.Fatal("普通队员仅应看到本队已选点，不能看到其他队提交状态")
	}
	captain := b.viewFor(&model.User{ID: "private-gold-captain", Role: model.RolePlayer}, []string{"private-gold"})
	if !captain.RosterHidden || len(captain.Teams) != 1 || captain.Teams[0].Name == "" || captain.MyTeamID != "private-gold" ||
		captain.Current != captain.MyTeamID || !captain.CanPick || captain.TurnEnds == nil || captain.CanReset ||
		!slices.Equal(captain.Rounds[0], []string{"", "private-gold", ""}) ||
		!slices.Equal(captain.Upcoming, []string{"", "", "private-gold", ""}) {
		t.Fatal("未保留本人顺位或当前队长选点能力")
	}
	if len(captain.Maps[0].Spots) != 1 || captain.Maps[0].Spots[0].ID != b.picks[1].Spot ||
		len(captain.Maps[1].Spots) != len(model.LandingMapByID("storm-point").Spots)-1 ||
		slices.ContainsFunc(captain.Maps[1].Spots, func(s model.LandingSpot) bool { return s.ID == b.picks[0].Spot }) {
		t.Fatal("选点时应保留本队已选点与空闲点")
	}
	out, err := json.Marshal(captain)
	if err != nil || bytes.Contains(out, []byte("private-blue")) || bytes.Contains(out, []byte("private-green")) {
		t.Fatal("队长界面泄漏了其他队身份")
	}
	checkHiddenLanding(t, captain.public())
	b.draft.State.Miss = map[string]int{"private-blue": 1}
	late := b.viewFor(&model.User{ID: "private-blue-captain", Role: model.RolePlayer}, []string{"private-blue"})
	if !late.CanReturn || late.CanPick || late.Current != "" {
		t.Fatal("本队补选能力丢失")
	}
}

func TestLandingCanResetFollowsRedrawWindow(t *testing.T) {
	b := privateLandingBoard()
	admin := &model.User{ID: "admin", Role: model.RoleAdmin}
	for _, actor := range []*model.User{admin, {ID: "host", Role: model.RoleOrganizer}} {
		v := b.viewFor(actor, nil)
		if v.RosterHidden || !v.CanManage || !v.CanPick || !v.CanReset || len(v.Teams) != 3 || v.public().CanReset {
			t.Fatal("合法赛管权限或匿名重抽保护不正确")
		}
	}
	b.setting.Mode = model.LandingRandom
	if b.viewFor(admin, nil).CanReset {
		t.Fatal("随机跳点不提供重抽选点操作")
	}
	b.setting.Mode = model.LandingDraft
	b.tournament.StartsAt = time.Now().Add(5 * time.Minute)
	if b.viewFor(admin, nil).CanReset {
		t.Fatal("已到自动分配时限仍提供重抽")
	}
}

func TestLandingBroadcastOnlySignalsRefresh(t *testing.T) {
	b := privateLandingBoard()
	s := &Service{Hub: events.NewHub()}
	updates, cancel := s.Hub.Subscribe(b.tournament.ID)
	defer cancel()
	now := time.Now().UTC()
	for _, published := range []*time.Time{nil, &now, nil} {
		b.tournament.RosterPublishedAt = published
		if _, err := s.publishLanding(b, nil); err != nil {
			t.Fatal(err)
		}
		select {
		case event := <-updates:
			if event.Type != "landing" || string(event.Data) != "{}" {
				t.Fatal("公开事件应仅提醒刷新，不能带名单、顺位或个人权限")
			}
		default:
			t.Fatal("缺少选点更新提醒")
		}
	}
}

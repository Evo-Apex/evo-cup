package main

import (
	"crypto/rand"
	"fmt"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/YtMour/ApexNexus/backend/internal/scoring"
	"github.com/google/uuid"
)

const (
	tournamentID = "e70ca000-1ab0-4000-8000-000000000001"
	// 停用账号且不写入任何可匹配的 bcrypt 密码。即使误解除停用也没有通用口令。
	lockedHash = "!liveapi-fixture-login-disabled!"
	teamCount  = 20
	teamSize   = 3
)

func seedID(kind string, index int) string {
	return uuid.NewSHA1(uuid.MustParse(tournamentID), []byte(fmt.Sprintf("%s/%d", kind, index))).String()
}

type fixture struct {
	tournament    model.Tournament
	users         []model.User
	teams         []model.Team
	members       []model.TeamMember
	registrations []model.Registration
	progress      model.LandingProgress
	spots         []model.LandingPick
	match         model.Match
	results       []model.MatchResult
	picks         []model.MatchLegendPick
}

// buildFixture 只生成合成数据，不读取现有赛事、账号或游戏记录。
func buildFixture(now time.Time) (*fixture, error) {
	start := now.Add(-25 * time.Minute)
	finish := now.Add(-time.Minute)
	deadline := start.Add(-3 * time.Hour)
	picked := start.Add(-15 * time.Minute)
	f := &fixture{
		tournament: model.Tournament{
			ID: tournamentID, Slug: "liveapi-lab", Title: "LiveAPI 房间演练赛",
			Description: "仅用于隔离测试站。全部队伍、选手和成绩均为模拟数据，不计入 ELO。",
			Kind:        model.KindCommunity, Mode: model.ModeBattleRoyale, Status: model.TStatusOngoing,
			TeamSize: teamSize, MaxTeams: teamCount, TotalMatches: 4,
			Format: model.FormatPoints, ScoringMode: model.ScoringModeALGS, EloEnabled: false,
			StartsAt: start, RegistrationDeadline: &deadline, RosterPublishedAt: &deadline,
			LandingMode: model.LandingDraft, LandingOrder: model.LandingOrderSnake,
			LandingMaps: model.StringList{"storm-point", "worlds-edge", "olympus", "edistrict"},
			CreatedAt:   deadline.Add(-24 * time.Hour),
		},
		progress: model.LandingProgress{
			TournamentID: tournamentID, State: &model.LandingState{Queue: []string{}},
			StartedAt: new(start.Add(-time.Hour)), FinishedAt: &picked, CreatedAt: deadline,
		},
		match: model.Match{
			ID: seedID("match", 1), TournamentID: tournamentID, MatchNumber: 1, MapName: "风暴点",
			Status: model.MatchCompleted, StartedAt: &start, FinishedAt: &finish, CreatedAt: start,
		},
	}
	labels := [teamCount]string{
		"晨星", "流云", "青松", "雪峰", "远帆", "星河", "海风", "虹桥", "云海", "新月",
		"赤焰", "山岚", "白鹿", "长空", "松涛", "静湖", "雨燕", "北辰", "晴川", "飞羽",
	}
	kills := [teamCount]int{9, 7, 6, 5, 5, 4, 4, 3, 3, 2, 2, 2, 1, 1, 1, 1, 1, 0, 0, 0}
	support := []string{"lifeline", "conduit", "loba", "newcastle", "gibraltar"}
	control := []string{"wattson", "catalyst", "rampart", "caustic"}
	rules := scoring.DefaultRules()
	for i, label := range labels {
		n := i + 1
		teamID := seedID("team", n)
		registered := deadline.Add(time.Duration(i-teamCount) * time.Minute)
		reg := model.Registration{
			ID: seedID("registration", n), TournamentID: tournamentID, TeamID: teamID,
			Status: model.RegConfirmed, Slot: model.RegSlotMain, IsCheckedIn: true, CheckedInAt: &deadline, CreatedAt: registered,
		}
		// 探路者 20 队，另两位按不同周期轮换，单局队数已足以独立判定第 2 局。
		lineup := [teamSize]string{"pathfinder", support[i%len(support)], control[i%len(control)]}
		for j, key := range lineup {
			id := i*teamSize + j + 1
			name := fmt.Sprintf("lab_p%02d", id)
			user := model.User{
				ID: seedID("user", id), Username: name, Email: name + "@example.invalid",
				PasswordHash: lockedHash, Status: "suspended", SuspendedAt: &registered, Role: model.RolePlayer,
				Nickname: fmt.Sprintf("演练选手%02d", id), EAID: fmt.Sprintf("LAB_TEST_%02d", id),
				RankTier: model.RankGold, VerifyStatus: model.VerifyApproved, CreatedAt: registered,
			}
			member := model.TeamMember{
				ID: seedID("member", id), TeamID: teamID, UserID: user.ID, Role: model.MemberMember, JoinedAt: registered,
			}
			if j == 0 {
				user.Role = model.RoleCaptain
				member.Role = model.MemberCaptain
			}
			f.users = append(f.users, user)
			f.members = append(f.members, member)
			reg.Roster = append(reg.Roster, model.RosterEntry{
				UserID: user.ID, Nickname: user.Nickname, EAID: user.EAID, RankTier: user.RankTier,
			})
			f.picks = append(f.picks, model.MatchLegendPick{
				ID: seedID("legend", id), TournamentID: tournamentID, MatchID: f.match.ID,
				TeamID: teamID, UserID: user.ID, Legend: key, CreatedAt: finish,
			})
		}
		f.teams = append(f.teams, model.Team{
			ID: teamID, Name: fmt.Sprintf("演练%02d%s", n, label), Tag: fmt.Sprintf("LAB%02d", n),
			CaptainID: reg.Roster[0].UserID, InviteCode: rand.Text()[:8], Status: "active",
			VerifyStatus: model.VerifyApproved, CreatedAt: registered,
		})
		f.registrations = append(f.registrations, reg)
		f.results = append(f.results, model.MatchResult{
			ID: seedID("result", n), TournamentID: tournamentID, MatchID: f.match.ID,
			TeamID: teamID, Placement: n, Kills: kills[i], Points: rules.Points(n, kills[i]), CreatedAt: finish,
		})
		f.progress.State.Order = append(f.progress.State.Order, teamID)
	}
	// 各图轮换分配不同的站内落点 ID。这里只分配点位，实机编号由 apexrules 映射。
	for k, id := range f.tournament.LandingMaps {
		m := model.LandingMapByID(id)
		if m == nil || len(m.Spots) < teamCount {
			return nil, fmt.Errorf("地图 %s 缺少演练所需的 20 个落点", id)
		}
		for i, team := range f.teams {
			spot := m.Spots[(i+k*3)%len(m.Spots)]
			f.spots = append(f.spots, model.LandingPick{
				ID: seedID("spot/"+id, i+1), TournamentID: tournamentID, Map: id,
				TeamID: team.ID, Spot: spot.ID, PickedAt: picked,
			})
		}
	}
	return f, nil
}

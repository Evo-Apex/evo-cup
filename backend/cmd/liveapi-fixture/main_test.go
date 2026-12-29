package main

import (
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/apexcontrol"
	"github.com/YtMour/ApexNexus/backend/internal/apexrules"
	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/YtMour/ApexNexus/backend/internal/scoring"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDedicatedLabOnly(t *testing.T) {
	const lab = "postgres://db.invalid/evo_cup_lab"
	for _, raw := range []string{lab, "postgresql://db.invalid:5432/evo_cup_lab?sslmode=disable&connect_timeout=5"} {
		if err := guard(true, "test", raw); err != nil {
			t.Fatal(err)
		}
	}
	if guard(false, "test", lab) == nil || guard(true, "live", lab) == nil || guard(true, "", lab) == nil {
		t.Fatal("执行开关、测试环境必须同时满足")
	}
	for _, raw := range []string{
		"", "postgres://db.invalid/evo_cup", "postgres://db.invalid/evo_cup_lab_old",
		"postgres:///evo_cup_lab", "mysql://db.invalid/evo_cup_lab", "host=db.invalid dbname=evo_cup_lab",
		lab + "/", lab + "?dbname=evo_cup", lab + "?database=evo_cup", lab + "?%64bname=evo_cup",
		lab + "?search_path=other", lab + "?sslmode=disable&sslmode=require", lab + "?bad=%FG", lab + "#other",
	} {
		if guard(true, "test", raw) == nil {
			t.Fatalf("不应允许连接 %q", raw)
		}
	}
}

func sample(t *testing.T) *fixture {
	t.Helper()
	f, err := buildFixture(time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestEmptyOrUnmodifiedSeedOnly(t *testing.T) {
	admin := account{ID: seedID("admin", 1), Role: model.RoleAdmin}
	for _, state := range []inventory{{}, {users: []account{admin}}} {
		id, exists, err := state.check()
		if err != nil || exists || (len(state.users) > 0 && id != admin.ID) {
			t.Fatalf("空库应允许初始化 %v", err)
		}
	}
	f := sample(t)
	seeded := inventory{events: []string{f.tournament.ID}, users: []account{admin}}
	for _, u := range f.users {
		seeded.users = append(seeded.users, account{ID: u.ID, Role: u.Role, Disabled: u.Status == "suspended" && u.PasswordHash == lockedHash})
	}
	for _, team := range f.teams {
		seeded.teams = append(seeded.teams, team.ID)
	}
	if id, exists, err := seeded.check(); err != nil || !exists || id != admin.ID {
		t.Fatalf("已有演练赛应保持原样 %v", err)
	}
	for _, state := range []inventory{
		{events: []string{seedID("other", 1)}},
		{events: []string{tournamentID, seedID("other", 1)}},
		{teams: []string{seedID("team", 1)}},
		{users: []account{{ID: seedID("other", 2), Role: model.RolePlayer}}},
		{users: []account{admin, {ID: seedID("admin", 2), Role: model.RoleAdmin}}},
		{events: seeded.events, teams: seeded.teams, users: seeded.users[:60]},
		{events: seeded.events, teams: seeded.teams[:19], users: seeded.users},
		{events: seeded.events, teams: seeded.teams, users: append(slices.Clone(seeded.users), account{ID: seedID("other", 3), Role: model.RoleCaptain})},
	} {
		if _, _, err := state.check(); err == nil {
			t.Fatal("意外允许写入非空测试库或不完整的演练数据")
		}
	}
	seeded.users[1].Disabled = false
	if _, _, err := seeded.check(); err == nil {
		t.Fatal("不能忽略已启用的演练账号")
	}
}

func TestClosedAccountsAndConfirmedRosters(t *testing.T) {
	f := sample(t)
	if len(f.users) != 60 || len(f.teams) != 20 || len(f.members) != 60 || len(f.registrations) != 20 || f.tournament.EloEnabled {
		t.Fatal("演练赛应 20 队满员，不影响 ELO")
	}
	if _, err := bcrypt.Cost([]byte(lockedHash)); err == nil {
		t.Fatal("停用账号不应具有可用密码")
	}
	for i, team := range f.teams {
		r := f.registrations[i]
		if r.TeamID != team.ID || r.TournamentID != tournamentID || len(r.Roster) != 3 || team.CaptainID != r.Roster[0].UserID ||
			r.Status != model.RegConfirmed || r.Slot != model.RegSlotMain || len(team.InviteCode) != 8 {
			t.Fatalf("第 %d 队未确认或队长不匹配", i+1)
		}
		for j, entry := range r.Roster {
			u, m := f.users[i*3+j], f.members[i*3+j]
			if u.ID != entry.UserID || m.UserID != u.ID || m.TeamID != team.ID ||
				u.Status != "suspended" || u.SuspendedAt == nil || u.PasswordHash != lockedHash ||
				!strings.HasSuffix(u.Email, "@example.invalid") || (u.Role == model.RoleCaptain) != (j == 0) ||
				(m.Role == model.MemberCaptain) != (j == 0) {
				t.Fatalf("第 %d 队第 %d 人应使用关联的停用测试账号", i+1, j+1)
			}
		}
	}
}

func TestLandingPicksBuildValidRoomPlan(t *testing.T) {
	f := sample(t)
	if len(f.spots) != 80 || f.progress.FinishedAt == nil || len(f.progress.State.Order) != 20 {
		t.Fatal("四图应全部完成选点")
	}
	var roster []apexcontrol.RosterTeam
	for _, team := range f.teams {
		picks := map[string]string{}
		for _, p := range f.spots {
			if p.TeamID == team.ID {
				if p.TournamentID != tournamentID || p.Spot == "" {
					t.Fatal("落点关联错误")
				}
				picks[p.Map] = p.Spot
			}
		}
		if len(picks) != 4 {
			t.Fatalf("%s 缺少落点", team.Name)
		}
		roster = append(roster, apexcontrol.RosterTeam{TeamID: team.ID, Name: team.Name, Tag: team.Tag, Picks: picks})
	}
	plan := apexcontrol.NewPlan(roster, f.tournament.TotalMatches, f.tournament.LandingMaps)
	if err := plan.Validate(roster); err != nil {
		t.Fatal(err)
	}
	if len(plan.Rounds) != 4 || plan.Rounds[0].Playlist != "tropic_new_spawn_pm" || plan.Rounds[1].Playlist != "des_new_spawn_pm" {
		t.Fatal("前两局应为风暴点、世界尽头")
	}
	for _, slot := range plan.Slots {
		if len(slot.Spots) != 5 || slot.Spots["district_night_new_spawn_pm"] == "" ||
			slot.Spots["district_night_new_spawn_pm"] != slot.Spots["district_new_spawn_pm"] {
			t.Fatal("电力区昼夜应从同一站内选点初始化")
		}
	}
}

func TestGameOneAutomaticallyBansPathfinder(t *testing.T) {
	f := sample(t)
	if len(f.results) != 20 || len(f.picks) != 60 || f.match.Status != model.MatchCompleted || f.match.MatchNumber != 1 {
		t.Fatal("首局完整成绩缺失")
	}
	game := apexrules.Game{Number: f.match.MatchNumber}
	for i, r := range f.results {
		if r.TournamentID != tournamentID || r.MatchID != f.match.ID || r.TeamID != f.teams[i].ID ||
			r.Placement != i+1 || r.Points != scoring.DefaultRules().Points(r.Placement, r.Kills) {
			t.Fatalf("第 %d 队成绩错误", i+1)
		}
		team := apexrules.Team{Score: r.Points, Place: r.Placement}
		for _, p := range f.picks {
			if p.TeamID == r.TeamID {
				if p.MatchID != f.match.ID || p.TournamentID != tournamentID ||
					!slices.ContainsFunc(f.registrations[i].Roster, func(e model.RosterEntry) bool { return e.UserID == p.UserID }) {
					t.Fatalf("第 %d 队传奇与参赛名单不匹配", i+1)
				}
				team.Players = append(team.Players, apexrules.Player{Key: p.Legend})
			}
		}
		if len(team.Players) != 3 {
			t.Fatalf("第 %d 队没有 3 条传奇记录", i+1)
		}
		game.Teams = append(game.Teams, team)
	}
	report, err := apexrules.Calculate([]apexrules.Game{game})
	if err != nil || !report.CanApply || !slices.Equal(report.Bans, []string{"pathfinder"}) || report.Steps[0].Count != 20 {
		t.Fatalf("首局应能推导第 2 局禁用探路者 %+v / %v", report, err)
	}
}

// 只让 GORM 生成 SQL，使用没有驱动、没有连接的空句柄，不读取 DATABASE_URL。
func TestInsertStatementsAreCreateOnly(t *testing.T) {
	for _, admin := range []string{"", seedID("admin", 1)} {
		db, err := gorm.Open(postgres.New(postgres.Config{Conn: &sql.DB{}}), &gorm.Config{
			DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		var tables []string
		err = db.Callback().Create().After("gorm:create").Register("fixture:check", func(tx *gorm.DB) {
			statement := tx.Statement.SQL.String()
			tables = append(tables, tx.Statement.Table)
			if !strings.HasPrefix(statement, "INSERT INTO ") || strings.Contains(statement, "ON CONFLICT") {
				t.Errorf("%s 不应覆盖记录", tx.Statement.Table)
			}
			if tx.Statement.Table == "tournaments" && strings.Contains(statement, "created_by") != (admin != "") {
				t.Error("未创建管理员时应省略空 UUID")
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		f := sample(t)
		f.tournament.CreatedBy = admin
		if err := insert(db, f); err != nil {
			t.Fatal(err)
		}
		want := []string{"users", "teams", "team_members", "tournaments", "registrations",
			"landing_progress", "landing_picks", "matches", "match_results", "match_legend_picks"}
		if !slices.Equal(tables, want) {
			t.Fatalf("写入表顺序或范围不对 %v", tables)
		}
	}
}

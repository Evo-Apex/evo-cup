package main

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/apexcontrol"
	"github.com/YtMour/ApexNexus/backend/internal/model"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestExplicitDraftOptions(t *testing.T) {
	if o, err := parseOptions([]string{"--seed-lab"}); err != nil || !o.lab || o.order != "" || o.renew {
		t.Fatal("原 20 队模式应独立运行")
	}
	if o, err := parseOptions([]string{"--seed-draft"}); err != nil || o.lab || o.order != "snake" {
		t.Fatal("双队演练默认蛇形")
	}
	for _, order := range []string{"straight", "snake", "balanced"} {
		if o, err := parseOptions([]string{"--seed-draft", "--draft-order=" + order, "--renew-draft"}); err != nil || o.order != order || !o.renew {
			t.Fatalf("无法选择演练顺序 %s", order)
		}
	}
	value := rand.Text()
	for _, args := range [][]string{nil, {"--seed-lab", "--seed-draft"}, {"--draft-order=straight"}, {"--renew-draft"},
		{"--seed-lab", "--draft-order=snake"}, {"--seed-lab", "--renew-draft"}, {"--seed-draft", "--draft-order=" + value},
		{"--seed-draft", "--password=" + value}, {"--seed-draft", value}} {
		if _, err := parseOptions(args); err == nil || strings.Contains(err.Error(), value) {
			t.Fatal("应拒绝无效开关，且不能回显参数")
		}
	}
}

func testPasswords(a, b string) func(string) string {
	return func(key string) string {
		switch key {
		case "LIVEAPI_LAB_CAPTAIN_A_PASSWORD":
			return a
		case "LIVEAPI_LAB_CAPTAIN_B_PASSWORD":
			return b
		default:
			panic("不应读取其他环境变量")
		}
	}
}

func TestIndependentCaptainPasswords(t *testing.T) {
	a, b := rand.Text(), rand.Text()
	for _, read := range []func(string) string{testPasswords("", b), testPasswords(a, ""), testPasswords(a, a), testPasswords(a, b[:7]), testPasswords(" "+a, b), testPasswords(a, strings.Repeat(b, 4))} {
		if _, err := captainHashes(read); err == nil || strings.Contains(err.Error(), a) || strings.Contains(err.Error(), b) {
			t.Fatal("空、相同、首尾空格、过短或过长密码应拒绝且不得回显")
		}
	}
	hashes, err := captainHashes(testPasswords(a, b))
	if err != nil {
		t.Fatal(err)
	}
	f, err := buildDraft(time.Now().UTC(), "snake", hashes)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range []string{a, b} {
		u := f.users[i*teamSize]
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(p)) != nil ||
			u.Role != model.RoleCaptain || u.Username != draftCaptains[i] || u.Status != "active" || u.SuspendedAt != nil ||
			f.teams[i].CaptainID != u.ID || f.members[i*teamSize].Role != model.MemberCaptain {
			t.Fatal("测试队长应具备独立登录与本队选点身份")
		}
	}
	for _, u := range f.users {
		if u.Role != model.RoleCaptain && (u.Status != "suspended" || u.PasswordHash != lockedHash || u.SuspendedAt == nil) {
			t.Fatal("普通演练队员必须保持停用")
		}
	}
	var out bytes.Buffer
	for _, o := range []seedOptions{{order: "straight"}, {order: "snake"}, {order: "balanced", renew: true}} {
		printDraft(&out, o, false)
		printDraft(&out, o, true)
	}
	for _, s := range []string{a, b, hashes[0], hashes[1], f.teams[0].InviteCode, f.teams[1].InviteCode} {
		if strings.Contains(out.String(), s) {
			t.Fatal("演练命令泄漏凭据")
		}
	}
}

func sampleDraft(t *testing.T, order string) *fixture {
	t.Helper()
	var hashes [2]string
	for i := range hashes {
		hash, err := bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		hashes[i] = string(hash)
	}
	f, err := buildDraft(time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC), order, hashes)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestDraftReadyForNormalLanding(t *testing.T) {
	events, registrations := map[string]bool{}, map[string]bool{}
	for _, order := range []string{"straight", "snake", "balanced"} {
		f := sampleDraft(t, order)
		ev := f.tournament
		now := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
		if ev.ID == tournamentID || events[ev.ID] || ev.Status != model.TStatusCheckin || ev.Mode != model.ModeBattleRoyale ||
			ev.LandingMode != model.LandingDraft || ev.LandingOrder != order || ev.LandingSeconds != 90 ||
			ev.RegistrationDeadline == nil || !ev.RegistrationDeadline.Before(now) || ev.RosterPublishedAt == nil ||
			!ev.StartsAt.Add(-time.Duration(ev.LandingLead)*time.Minute).Equal(now) || now.After(ev.StartsAt.Add(-10*time.Minute)) {
			t.Fatalf("演练 %s 的选点时间或模式不符合要求", order)
		}
		events[ev.ID] = true
		if len(f.teams) != 2 || len(f.users) != 6 || len(f.members) != 6 || len(f.registrations) != 2 ||
			len(f.spots) != 0 || f.progress.State != nil || f.match.ID != "" || !slices.Equal(ev.LandingMaps, model.StringList{"worlds-edge", "storm-point", "olympus"}) {
			t.Fatal("只应建两支满员正选队，保留原生抽签和三图选点流程")
		}
		var roster []apexcontrol.RosterTeam
		for i, team := range f.teams {
			r := f.registrations[i]
			if r.TournamentID != ev.ID || registrations[r.ID] || r.TeamID != team.ID || team.ID != seedID("draft-team", i+1) ||
				r.Status != model.RegConfirmed || r.Slot != model.RegSlotMain || r.ReviewStatus != "" || len(r.Roster) != 3 ||
				team.CaptainID != r.Roster[0].UserID {
				t.Fatal("三场应共用两支正选战队，报名记录独立")
			}
			registrations[r.ID] = true
			for j, entry := range r.Roster {
				at := i*teamSize + j
				if entry.UserID != f.users[at].ID || entry.UserID != f.members[at].UserID || f.members[at].TeamID != team.ID {
					t.Fatal("选手、队员、参赛名单未对应")
				}
			}
			roster = append(roster, apexcontrol.RosterTeam{TeamID: team.ID, Name: team.Name, Tag: team.Tag})
		}
		p := apexcontrol.NewPlan(roster, ev.TotalMatches, ev.LandingMaps)
		if err := p.Validate(roster); err != nil || len(p.Rounds) != 3 || len(p.Slots) != 2 {
			t.Fatalf("场控无法读取名单 %v", err)
		}
	}
}

func draftInventory(f *fixture) inventory {
	s := inventory{events: []string{f.tournament.ID}}
	for _, u := range f.users {
		s.users = append(s.users, account{
			ID: u.ID, Role: u.Role, Disabled: u.Status == "suspended" && u.PasswordHash == lockedHash,
			Active: u.Status == "active" && u.PasswordHash != lockedHash, DraftName: u.Username,
		})
	}
	for _, team := range f.teams {
		s.teams = append(s.teams, team.ID)
	}
	return s
}

func TestKnownDraftsOnlyAndMainSeedStaysProtected(t *testing.T) {
	f := sampleDraft(t, "snake")
	state := draftInventory(f)
	if _, lab, err := state.check(); err != nil || lab {
		t.Fatal("选点赛可在无 20 队演练赛的独立库使用")
	}
	state.events = append(state.events, draftModes["balanced"].id, draftModes["straight"].id, tournamentID)
	main := sample(t)
	for _, u := range main.users {
		state.users = append(state.users, account{ID: u.ID, Role: u.Role, Disabled: true})
	}
	for _, team := range main.teams {
		state.teams = append(state.teams, team.ID)
	}
	state.users = append(state.users, account{ID: seedID("admin", 1), Role: model.RoleAdmin})
	if _, lab, err := state.check(); err != nil || !lab {
		t.Fatalf("两种演练应安全共存 %v", err)
	}
	for _, edit := range []func(*inventory){
		func(s *inventory) { s.events = append(s.events, seedID("other", 1)) },
		func(s *inventory) { s.events = nil },
		func(s *inventory) { s.users[0].Role = model.RoleAdmin },
		func(s *inventory) { s.users[0].DraftName = "other" },
		func(s *inventory) { s.users[0].Active = false },
		func(s *inventory) { s.users[1].Disabled = false },
		func(s *inventory) {
			s.users = append(s.users, account{ID: seedID("other", 2), Role: model.RolePlayer, Active: true})
		},
		func(s *inventory) { s.users = s.users[:5] },
		func(s *inventory) { s.teams = s.teams[:1] },
		func(s *inventory) { s.teams = append(s.teams, seedID("other", 3)) },
	} {
		s := draftInventory(f)
		edit(&s)
		if _, _, err := s.check(); err == nil {
			t.Fatal("意外允许不完整的演练库或非演练账号")
		}
	}
}

func TestDraftRenewalOnlyAfterCutoff(t *testing.T) {
	expected := sampleDraft(t, "straight").tournament
	cutoff := expected.StartsAt.Add(-10 * time.Minute)
	if allowRenew(expected, expected, cutoff.Add(-time.Nanosecond)) || !allowRenew(expected, expected, cutoff) {
		t.Fatal("仅可在正常选点窗口结束后续开")
	}
	for _, edit := range []func(*model.Tournament){
		func(t *model.Tournament) { t.ID = tournamentID },
		func(t *model.Tournament) { t.Slug = "other" },
		func(t *model.Tournament) { t.MaxTeams = teamCount },
		func(t *model.Tournament) { t.EloEnabled = true },
		func(t *model.Tournament) { t.Status = model.TStatusFinished },
		func(t *model.Tournament) { t.Status = model.TStatusCancelled },
		func(t *model.Tournament) { t.LandingMode = model.LandingRandom },
		func(t *model.Tournament) { t.LandingOrder = "snake" },
		func(t *model.Tournament) { t.LandingMaps = nil },
	} {
		current := expected
		edit(&current)
		if allowRenew(current, expected, cutoff) {
			t.Fatal("不能为无关或改过配置的赛事续开")
		}
	}
}

func TestDraftSQLNoConnection(t *testing.T) {
	for _, reuse := range []bool{false, true} {
		db, err := gorm.Open(postgres.New(postgres.Config{Conn: &sql.DB{}}), &gorm.Config{
			DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		var tables []string
		if err = db.Callback().Create().After("gorm:create").Register("fixture:draft", func(tx *gorm.DB) {
			tables = append(tables, tx.Statement.Table)
			if !strings.HasPrefix(tx.Statement.SQL.String(), "INSERT INTO ") {
				t.Fatal("创建时不可修改已有行")
			}
		}); err != nil {
			t.Fatal(err)
		}
		var accountQuery string
		if err = db.Callback().Query().After("gorm:query").Register("fixture:inspect", func(tx *gorm.DB) {
			if tx.Statement.Table == "users" {
				accountQuery = tx.Statement.SQL.String()
			}
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := inspect(db); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(accountQuery, "CASE WHEN id IN (") || !strings.Contains(accountQuery, "END AS draft_name") || strings.Contains(accountQuery, "SELECT *") {
			t.Fatal("只应按已知演练 ID 提取用于核对的用户名")
		}
		if err := insertDraft(db, sampleDraft(t, "balanced"), reuse); err != nil {
			t.Fatal(err)
		}
		want := []string{"users", "teams", "team_members", "tournaments", "registrations"}
		if reuse {
			want = want[3:]
		}
		if !slices.Equal(tables, want) {
			t.Fatalf("写入表不符 %v", tables)
		}
	}
}

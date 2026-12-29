package service

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/YtMour/ApexNexus/backend/internal/model"
)

// 波 P129：报名审核「近 3 场」。战队按报名记录、选手按阵容快照两个口径，
// 其余赛事按开赛时间倒序截 3 条；没打过的人 / 队不出现在 map 里。
func TestRegistrationHistory(t *testing.T) {
	dsn := os.Getenv("EP_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("未指定 EP_TEST_DATABASE_URL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	s := &Service{DB: db}

	now := time.Now()
	mk := func(title string, days int) string {
		tid := uuid.NewString()
		if err := db.Create(&model.Tournament{
			ID: tid, Title: title, Slug: "hist-" + uuid.NewString(), CreatedBy: uuid.NewString(),
			StartsAt: now.AddDate(0, 0, -days), Status: model.TStatusFinished,
		}).Error; err != nil {
			t.Fatalf("create tournament: %v", err)
		}
		return tid
	}
	mkTeam := func(captainID string) string {
		tid := uuid.NewString()
		if err := db.Create(&model.Team{
			ID: tid, Name: "历史队 " + tid[:8], Tag: strings.ToUpper(tid[:4]), InviteCode: uuid.NewString()[:8], CaptainID: captainID,
		}).Error; err != nil {
			t.Fatalf("create team: %v", err)
		}
		return tid
	}
	mkUser := func() string {
		uid := uuid.NewString()
		if err := db.Create(&model.User{
			ID: uid, Username: "hist-" + uid[:8], Email: uid + "@example.invalid", PasswordHash: "disabled",
		}).Error; err != nil {
			t.Fatalf("create user: %v", err)
		}
		return uid
	}

	tourA := mk("近 3 场 · 本场", 0)
	tourB := mk("近 3 场 · 旧场一", 30)
	tourC := mk("近 3 场 · 旧场二", 60)
	tourD := mk("近 3 场 · 旧场三", 90)
	tourE := mk("近 3 场 · 旧场四", 120)
	tourF := mk("近 3 场 · 旧场五", 150)
	u1 := mkUser()
	u2 := mkUser()
	t1 := mkTeam(u1)
	t2 := mkTeam(u1)

	reg := func(tournamentID, teamID string, users ...string) {
		roster := make([]model.RosterEntry, 0, len(users))
		for _, u := range users {
			roster = append(roster, model.RosterEntry{UserID: u})
		}
		if err := db.Create(&model.Registration{
			ID: uuid.NewString(), TournamentID: tournamentID, TeamID: teamID, Roster: roster,
		}).Error; err != nil {
			t.Fatalf("create registration %s/%s: %v", tournamentID, teamID, err)
		}
	}
	// 本场：队 1 与队 2 都报名，u1 在两队阵容里，u2 只在队 2。
	reg(tourA, t1, u1)
	reg(tourA, t2, u1, u2)
	// 旧场：队 1 打过四场旧赛（u1 随队），队 2 只在旧场四露过阵容（u2）。
	reg(tourB, t1, u1)
	reg(tourC, t1, u1)
	reg(tourD, t1, u1)
	reg(tourF, t1, u1)
	reg(tourE, t2, u2)

	t.Cleanup(func() {
		db.Where("tournament_id IN ?", []string{tourA, tourB, tourC, tourD, tourE, tourF}).Delete(&model.Registration{})
		db.Where("id IN ?", []string{tourA, tourB, tourC, tourD, tourE, tourF}).Delete(&model.Tournament{})
		db.Where("id IN ?", []string{t1, t2}).Delete(&model.Team{})
		db.Where("id IN ?", []string{u1, u2}).Delete(&model.User{})
	})

	out, err := s.RegistrationHistory(tourA)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if got := out.Teams[t1]; len(got) != 3 || got[0].Title != "近 3 场 · 旧场一" {
		t.Fatalf("team1 history = %+v", got)
	}
	if got := out.Teams[t2]; len(got) != 1 || got[0].Title != "近 3 场 · 旧场四" {
		t.Fatalf("team2 history = %+v", got)
	}
	if got := out.Users[u1]; len(got) != 3 || got[0].Title != "近 3 场 · 旧场一" {
		t.Fatalf("user1 history = %+v", got)
	}
	if got := out.Users[u2]; len(got) != 1 {
		t.Fatalf("user2 history = %+v", got)
	}
	if _, ok := out.Teams["hist-team-none"]; ok {
		t.Fatal("unknown team leaked")
	}
}

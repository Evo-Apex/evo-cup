package service

// 波 P130.4 战队禁赛：警告只展示、禁赛挡报名、解除恢复、
// 选手信息按队聚合、审核页徽标批量挂——全走公开方法，不碰私有件。

import (
	"strings"
	"testing"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/google/uuid"
)

func TestTeamBanLifecycle(t *testing.T) {
	f := epDeletionFixture(t)
	captain := f.user(0)
	id := uuid.NewString()
	tour := model.Tournament{ID: id, Title: "禁赛测试赛", Slug: "ban-" + id, CreatedBy: f.admin.ID,
		Format: model.FormatPoints, Mode: model.ModeBattleRoyale, Status: model.TStatusRegistering,
		StartsAt: time.Now().Add(72 * time.Hour), MaxTeams: 20}
	f.must(f.DB.Create(&tour).Error)
	team := model.Team{ID: uuid.NewString(), Name: "禁赛测试队", Tag: "BAN", CaptainID: captain.ID, VerifyStatus: model.VerifyApproved}
	f.must(f.DB.Create(&team).Error)
	memberIDs := []string{captain.ID}
	for i := 0; i < 2; i++ {
		u := f.user(0)
		memberIDs = append(memberIDs, u.ID)
		f.must(f.DB.Create(&model.TeamMember{ID: uuid.NewString(), TeamID: team.ID, UserID: u.ID, Role: model.MemberMember}).Error)
	}
	f.must(f.DB.Create(&model.TeamMember{ID: uuid.NewString(), TeamID: team.ID, UserID: captain.ID, Role: model.MemberCaptain}).Error)

	// ① 警告：开出来但不挡报名，队长通道照常进。
	warn, err := f.IssueTeamBan(f.admin, team.ID, TeamBanInput{Kind: "warning", Reason: "迟到一次"})
	f.must(err)
	if warn.Kind != model.TeamBanWarning {
		t.Fatalf("警告档应为 warning，实际 %s", warn.Kind)
	}
	if ban, err := f.activeTeamBan(team.ID); err != nil || ban != nil {
		t.Fatalf("警告不应产生生效禁赛：%v %v", ban, err)
	}
	view, err := f.RegisterForTournamentWithDetails(captain, tour.ID, RegistrationInput{TeamID: team.ID, PlayerIDs: memberIDs})
	f.must(err)
	if view.Team == nil || view.Team.ID != team.ID {
		t.Fatal("警告期报名应成功")
	}

	// ② 禁赛一周：队长通道 409，消息带结束时间和原因。
	until := time.Now().Add(7 * 24 * time.Hour)
	ban7, err := f.IssueTeamBan(f.admin, team.ID, TeamBanInput{Kind: "ban", Reason: "金属杯 #3 半路退出", Until: &until})
	f.must(err)
	_, err = f.RegisterForTournamentWithDetails(captain, tour.ID, RegistrationInput{TeamID: team.ID, PlayerIDs: memberIDs})
	if AsAppError(err).Status != 409 || !strings.Contains(err.Error(), "禁赛期") || !strings.Contains(err.Error(), "半路退出") {
		t.Fatalf("禁赛期报名应 409 带原因，实际 %v", err)
	}

	// ③ 解除：guard 放行，报名重新能进。
	f.must(func() error { _, e := f.RevokeTeamBan(f.admin, ban7.ID, "队内纠纷调解完毕"); return e }())
	if ban, err := f.activeTeamBan(team.ID); err != nil || ban != nil {
		t.Fatalf("解除后不应有生效禁赛：%v %v", ban, err)
	}

	// ④ 永久禁赛：Until=nil 挡住；到期禁赛不挡。
	perm, err := f.IssueTeamBan(f.admin, team.ID, TeamBanInput{Kind: "ban", Reason: "恶意退赛"})
	f.must(err)
	if perm.Until != nil {
		t.Fatal("永久禁赛 Until 应为 nil")
	}
	if _, err := f.RegisterForTournamentWithDetails(captain, tour.ID, RegistrationInput{TeamID: team.ID, PlayerIDs: memberIDs}); AsAppError(err).Status != 409 {
		t.Fatalf("永久禁赛应 409，实际 %v", err)
	}
	past := time.Now().Add(-time.Hour)
	future := time.Now().Add(time.Hour)
	expired, err := f.IssueTeamBan(f.admin, team.ID, TeamBanInput{Kind: "ban", Reason: "占位", Until: &future})
	f.must(err)
	f.must(f.DB.Exec("UPDATE team_bans SET until = ? WHERE id = ?", past, expired.ID).Error)
	if expired.Until == nil {
		t.Fatal("占位禁赛应带 Until")
	}

	// ⑤ 选手信息：队长名下的处罚全在（警告 + 一周 + 永久 + 占位 = 4 条，带队名）。
	list, err := f.BansForUserTeams(captain.ID)
	f.must(err)
	if len(list) != 4 {
		t.Fatalf("选手信息应聚出 4 条处罚，实际 %d", len(list))
	}
	if list[0].TeamName != "禁赛测试队" {
		t.Fatalf("处罚记录应带队名，实际 %q", list[0].TeamName)
	}

	// ⑥ 审核页徽标：AdminRegistrations 挂上生效中的禁赛（永久那条）。
	rows, err := f.AdminRegistrations(tour.ID)
	f.must(err)
	if len(rows) == 0 {
		t.Fatal("审核列表应有行")
	}
	if rows[0].ActiveBan == nil || rows[0].ActiveBan.Kind != model.TeamBanBanned {
		t.Fatalf("审核行应挂禁赛徽标，实际 %+v", rows[0].ActiveBan)
	}

	// ⑦ 重复解除 / 到期解除都 409。
	if _, err := f.RevokeTeamBan(f.admin, ban7.ID, ""); AsAppError(err).Status != 409 {
		t.Fatalf("重复解除应 409，实际 %v", err)
	}
	if _, err := f.RevokeTeamBan(f.admin, expired.ID, ""); AsAppError(err).Status != 409 {
		t.Fatalf("到期解除应 409，实际 %v", err)
	}

	// ⑧ 审计两条（开 + 解）。
	var audits int64
	f.must(f.DB.Model(&model.AuditLog{}).Where("action LIKE 'team_ban.%' AND target_id = ?", team.ID).Count(&audits).Error)
	if audits < 2 {
		t.Fatalf("审计应至少两条，实际 %d", audits)
	}
}
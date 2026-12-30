package service

// 波 P137 队伍签到：名单跟着已确认报名走、队员签自己队、外人 403、
// 管理员签任何队、幂等、撤销、清空。

import (
	"testing"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/google/uuid"
)

func TestTeamCheckinLifecycle(t *testing.T) {
	f := epDeletionFixture(t)
	captain := f.user(0)
	id, err := SeedEPDemoTournament(f.Service, captain.ID)
	f.must(err)
	var reg model.Registration
	f.must(f.DB.Where("tournament_id = ? AND status = ?", id, model.RegConfirmed).Order("created_at ASC").First(&reg).Error)
	// 演示种子只建了阵容不建队员表——补一条队员关系（ep_deletion_test 同款）。
	f.must(f.DB.Create(&model.TeamMember{ID: uuid.NewString(), TeamID: reg.TeamID, UserID: captain.ID, Role: model.MemberCaptain}).Error)

	// ① 初始：两支队（碧空信标 / 寒锋），全未签。
	view, err := f.TournamentCheckinView(id)
	f.must(err)
	if view.Total != 2 || view.CheckedIn != 0 {
		t.Fatalf("初始应 2 队 0 签，实际 %d/%d", view.Total, view.CheckedIn)
	}

	// ② 队员签自己队。
	teamMember := &model.User{ID: captain.ID, Username: captain.Username, Role: model.RolePlayer}
	view, err = f.TeamCheckin(teamMember, id, reg.TeamID, false)
	f.must(err)
	if view.CheckedIn != 1 {
		t.Fatalf("签到后应 1 签，实际 %d", view.CheckedIn)
	}
	firstAt := view.Rows[0].CheckedInAt

	// ③ 重复签到幂等——时间不变。
	view, err = f.TeamCheckin(teamMember, id, reg.TeamID, false)
	f.must(err)
	if view.CheckedIn != 1 || !view.Rows[0].CheckedInAt.Equal(*firstAt) {
		t.Fatalf("幂等签到应保留首次时间，实际 %v", view.Rows[0].CheckedInAt)
	}

	// ④ 外人（非队员非管理员）403。
	outsider := f.user(0)
	if _, err := f.TeamCheckin(outsider, id, reg.TeamID, false); AsAppError(err).Status != 403 {
		t.Fatalf("外人签到应 403，实际 %v", err)
	}

	// ⑤ 撤销回 0。
	view, err = f.TeamCheckin(teamMember, id, reg.TeamID, true)
	f.must(err)
	if view.CheckedIn != 0 {
		t.Fatalf("撤销后应 0 签，实际 %d", view.CheckedIn)
	}

	// ⑥ 管理员签任何队（寒锋，不是他的队）。
	var other model.Registration
	f.must(f.DB.Where("tournament_id = ? AND status = ? AND team_id <> ?", id, model.RegConfirmed, reg.TeamID).
		Order("created_at ASC").First(&other).Error)
	view, err = f.TeamCheckin(f.admin, id, other.TeamID, false)
	f.must(err)
	if view.CheckedIn != 1 {
		t.Fatalf("管理员代签应 1 签，实际 %d", view.CheckedIn)
	}

	// ⑦ 清空。
	view, err = f.ClearTeamCheckins(f.admin, id)
	f.must(err)
	if view.CheckedIn != 0 || view.Total != 2 {
		t.Fatalf("清空后应 0/2，实际 %d/%d", view.CheckedIn, view.Total)
	}

	// ⑧ 审计三条（签 / 撤 / 清）。
	var audits int64
	f.must(f.DB.Model(&model.AuditLog{}).Where("action LIKE 'checkin.%' AND target_id = ?", id).Count(&audits).Error)
	if audits < 3 {
		t.Fatalf("审计应至少三条，实际 %d", audits)
	}
}
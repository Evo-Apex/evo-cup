package service

// 波 P130.4 战队禁赛：半路退出、影响比赛的队，后台「赛事战队管理」里开处罚。
// 两档——警告（warning）只记录展示，禁赛（ban）在禁赛期内挡住该队报名：
// 队长通道 RegisterForTournamentWithDetails 和重新提交 ResubmitRegistration 都拦，
// 后台手动添加是显式管理动作、只展示徽标不拦。选手信息与报名审核页展示处罚记录。
//
// 时长由前端折算：一周 / 一月给 Until，永久 Until=nil，自定义日期直接给 Until。

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// TeamBanInput 是 POST /api/admin/teams/:id/bans 的入参。
type TeamBanInput struct {
	Kind   string     `json:"kind"`
	Reason string     `json:"reason"`
	Until  *time.Time `json:"until"` // nil = 永久（仅 ban 档有意义）
}

// IssueTeamBan 给战队开一条处罚。警告不挡报名；禁赛在 Until 前挡住队长通道报名。
func (s *Service) IssueTeamBan(actor *model.User, teamID string, in TeamBanInput) (*model.TeamBan, error) {
	if err := s.RequirePermissionForUser(actor, PermTournamentsManage); err != nil {
		return nil, err
	}
	teamID = strings.TrimSpace(teamID)
	if teamID == "" {
		return nil, BadRequest("请选择要处罚的战队")
	}
	var team model.Team
	if err := s.DB.First(&team, "id = ?", teamID).Error; err != nil {
		return nil, NotFound("战队不存在")
	}
	kind := model.TeamBanKind(strings.TrimSpace(in.Kind))
	if kind != model.TeamBanWarning && kind != model.TeamBanBanned {
		return nil, BadRequest("处罚类型只有警告和禁赛两种")
	}
	reason := strings.TrimSpace(in.Reason)
	if utf8.RuneCountInString(reason) < 1 || utf8.RuneCountInString(reason) > 200 {
		return nil, BadRequest("处罚原因要写 1～200 字，选手可见")
	}
	ban := &model.TeamBan{
		ID:        uuid.NewString(),
		TeamID:    teamID,
		Kind:      kind,
		Reason:    reason,
		CreatedBy: actor.ID,
		CreatedAt: time.Now().UTC(),
	}
	if kind == model.TeamBanBanned && in.Until != nil {
		until := in.Until.UTC()
		if !until.After(time.Now().UTC()) {
			return nil, BadRequest("禁赛结束时间要在现在之后")
		}
		ban.Until = &until
		// Until 保持 nil = 永久。
	}
	if err := s.DB.Create(ban).Error; err != nil {
		return nil, err
	}
	s.writeTeamBanAudit(actor, "team_ban.issue", ban, team.Name)
	return ban, nil
}

// ListTeamBans 是战队处罚历史（新到旧，最多 50 条）。战队管理弹窗与选手信息共用。
func (s *Service) ListTeamBans(teamID string) ([]model.TeamBan, error) {
	var bans []model.TeamBan
	if err := s.DB.Where("team_id = ?", teamID).Order("created_at DESC").Limit(50).Find(&bans).Error; err != nil {
		return nil, err
	}
	return bans, nil
}

// RevokeTeamBan 提前解除一条处罚（已解除或已到期再解会 409）。
func (s *Service) RevokeTeamBan(actor *model.User, banID string, reason string) (*model.TeamBan, error) {
	if err := s.RequirePermissionForUser(actor, PermTournamentsManage); err != nil {
		return nil, err
	}
	var ban model.TeamBan
	if err := s.DB.First(&ban, "id = ?", strings.TrimSpace(banID)).Error; err != nil {
		return nil, NotFound("处罚记录不存在")
	}
	if ban.RevokedAt != nil {
		return nil, Conflict("这条处罚已经解除过了")
	}
	if ban.Kind == model.TeamBanBanned && ban.Until != nil && !ban.Until.After(time.Now().UTC()) {
		return nil, Conflict("禁赛已到期，无需解除")
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 200 {
		return nil, BadRequest("解除原因最多 200 字")
	}
	now := time.Now().UTC()
	updates := map[string]any{"revoked_at": now, "revoke_reason": reason}
	if err := s.DB.Model(&ban).Updates(updates).Error; err != nil {
		return nil, err
	}
	ban.RevokedAt = &now
	ban.RevokeReason = reason
	s.writeTeamBanAudit(actor, "team_ban.revoke", &ban, "")
	return &ban, nil
}

func (s *Service) writeTeamBanAudit(actor *model.User, action string, ban *model.TeamBan, teamName string) {
	detail := ban.Reason
	if teamName != "" {
		detail = teamName + "：" + detail
	}
	if ban.Until == nil && ban.Kind == model.TeamBanBanned {
		detail += "（永久）"
	}
	s.DB.Create(&model.AuditLog{
		ID: uuid.NewString(), ActorID: actor.ID, ActorName: actor.Username,
		Action: action, TargetType: "team", TargetID: ban.TeamID, Detail: clipRunes(detail, auditDetailMax),
	})
}

// activeTeamBan 是战队当前生效的禁赛（没有则 nil）。警告不算。
func (s *Service) activeTeamBan(teamID string) (*model.TeamBan, error) {
	var ban model.TeamBan
	err := s.DB.Where("team_id = ? AND kind = ? AND revoked_at IS NULL AND (until IS NULL OR until > ?)",
		teamID, model.TeamBanBanned, time.Now().UTC()).
		Order("created_at DESC").First(&ban).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &ban, nil
}

// guardTeamBan 是队长通道与重新提交的拦截：禁赛期内报名直接 409，
// 把结束时间和原因带给人看。警告与后台手动添加不经过这里。
func (s *Service) guardTeamBan(team *model.Team) error {
	ban, err := s.activeTeamBan(team.ID)
	if err != nil {
		return err
	}
	if ban == nil {
		return nil
	}
	if ban.Until == nil {
		return Conflict("战队「%s」处于永久禁赛期（%s 起），禁赛期内不能报名——原因：%s",
			team.Name, ban.CreatedAt.Format("2006 年 1 月 2 日"), ban.Reason)
	}
	return Conflict("战队「%s」处于禁赛期，到 %s 才能报名——原因：%s",
		team.Name, ban.Until.Format("2006 年 1 月 2 日 15:04"), ban.Reason)
}

// TeamBanBrief 是报名审核 / 选手信息里随队展示的处罚摘要。
type TeamBanBrief struct {
	ID     string          `json:"id"`
	Kind   model.TeamBanKind `json:"kind"`
	Reason string          `json:"reason"`
	Until  *time.Time      `json:"until"`
}

// AttachActiveTeamBans 给后台报名行批量挂生效中的处罚徽标：一次 IN 查询，
// 不是一行一条。警告也挂（kind 区分），审核员要看见全部生效处罚。
func (s *Service) AttachActiveTeamBans(views []*AdminRegistrationView) error {
	if len(views) == 0 {
		return nil
	}
	ids := make([]string, 0, len(views))
	for _, v := range views {
		if v.Team != nil {
			ids = append(ids, v.Team.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var bans []model.TeamBan
	if err := s.DB.Where("team_id IN ? AND revoked_at IS NULL AND (kind = ? OR (kind = ? AND (until IS NULL OR until > ?)))",
		ids, model.TeamBanBanned, model.TeamBanWarning, time.Now().UTC()).
		Order("created_at DESC").Find(&bans).Error; err != nil {
		return err
	}
	byTeam := map[string]*TeamBanBrief{}
	for i := range bans {
		b := &bans[i]
		if _, ok := byTeam[b.TeamID]; !ok {
			byTeam[b.TeamID] = &TeamBanBrief{ID: b.ID, Kind: b.Kind, Reason: b.Reason, Until: b.Until}
		}
	}
	for _, v := range views {
		if v.Team == nil {
			continue
		}
		if brief, ok := byTeam[v.Team.ID]; ok {
			v.ActiveBan = brief
		}
	}
	return nil
}

// UserTeamBan 是选手信息里的单条处罚（带队名）。
type UserTeamBan struct {
	model.TeamBan
	TeamName string `json:"teamName"`
}

// BansForUserTeams 是选手信息里的处罚记录：用户所在（含曾任队长）战队的全部处罚，
// 带队名，新到旧。单人单查，选手信息页一次调用。
func (s *Service) BansForUserTeams(userID string) ([]UserTeamBan, error) {
	var memberTeamIDs []string
	if err := s.DB.Model(&model.TeamMember{}).Where("user_id = ?", userID).
		Pluck("team_id", &memberTeamIDs).Error; err != nil {
		return nil, err
	}
	var captainTeamIDs []string
	if err := s.DB.Model(&model.Team{}).Where("captain_id = ?", userID).
		Pluck("id", &captainTeamIDs).Error; err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var teamIDs []string
	for _, id := range append(memberTeamIDs, captainTeamIDs...) {
		if !seen[id] {
			seen[id] = true
			teamIDs = append(teamIDs, id)
		}
	}
	if len(teamIDs) == 0 {
		return nil, nil
	}
	type row struct {
		model.TeamBan
		TeamName string `json:"team_name"`
	}
	var rows []row
	if err := s.DB.Table("team_bans").
		Select("team_bans.*, teams.name AS team_name").
		Joins("JOIN teams ON teams.id::text = team_bans.team_id").
		Where("team_bans.team_id IN ?", teamIDs).
		Order("team_bans.created_at DESC").Limit(50).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]UserTeamBan, 0, len(rows))
	for i := range rows {
		out = append(out, UserTeamBan{TeamBan: rows[i].TeamBan, TeamName: rows[i].TeamName})
	}
	return out, nil
}
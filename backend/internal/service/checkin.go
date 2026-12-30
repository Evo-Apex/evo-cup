package service

// 波 P137 队伍签到：合并自独立的签到页（server.py + index.html，20 队硬编码名单）。
// 搬进站内后的差别——名单不硬编码也不快照：读的时候从「已确认报名」现算，
// 签到行只在落笔时存。队长 / 队员签自己队，管理员签任何队、撤销、清空；
// 公开面只读（赛事页的签到墙），写要登录。

import (
	"errors"
	"strings"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// CheckinRow 是签到墙的一行：队伍信息 + 签到状态。
type CheckinRow struct {
	TeamID      string     `json:"teamId"`
	Name        string     `json:"name"`
	Tag         string     `json:"tag"`
	LogoURL     string     `json:"logoUrl"`
	Roster      int        `json:"roster"`
	CheckedIn   bool       `json:"checkedIn"`
	CheckedInAt *time.Time `json:"checkedInAt"`
	CheckedInBy string     `json:"checkedInBy,omitempty"`
}

// CheckinView 是 GET /api/tournaments/:id/checkin 的响应。
type CheckinView struct {
	TournamentID string       `json:"tournamentId"`
	Title        string       `json:"title"`
	Status       string       `json:"status"`
	Rows         []CheckinRow `json:"rows"`
	CheckedIn    int          `json:"checkedIn"`
	Total        int          `json:"total"`
	ServerTime   time.Time    `json:"serverTime"`
}

// TournamentCheckinView 签到墙：已确认报名 × 签到行。按报名顺序排，
// 前端自己筛「全部 / 已签到 / 未签到」。
func (s *Service) TournamentCheckinView(tournamentID string) (*CheckinView, error) {
	t, err := s.loadTournament(tournamentID)
	if err != nil {
		return nil, err
	}
	var regs []model.Registration
	if err := s.DB.Preload("Team").
		Where("tournament_id = ? AND status = ?", t.ID, model.RegConfirmed).
		Order("created_at ASC").Find(&regs).Error; err != nil {
		return nil, err
	}
	var checkins []model.TournamentCheckin
	if err := s.DB.Where("tournament_id = ?", t.ID).Find(&checkins).Error; err != nil {
		return nil, err
	}
	byTeam := map[string]model.TournamentCheckin{}
	for _, c := range checkins {
		byTeam[c.TeamID] = c
	}
	view := &CheckinView{TournamentID: t.ID, Title: t.Title, Status: string(t.Status), ServerTime: time.Now().UTC()}
	seen := map[string]bool{}
	for _, reg := range regs {
		if reg.Team == nil || seen[reg.TeamID] {
			continue
		}
		seen[reg.TeamID] = true
		row := CheckinRow{
			TeamID: reg.TeamID, Name: reg.Team.Name, Tag: reg.Team.Tag, LogoURL: reg.Team.LogoURL,
			Roster: len(reg.Roster),
		}
		if c, ok := byTeam[reg.TeamID]; ok {
			row.CheckedIn = true
			row.CheckedInAt = &c.CheckedInAt
			row.CheckedInBy = c.CheckedInBy
		}
		view.Rows = append(view.Rows, row)
	}
	if view.Rows == nil {
		view.Rows = []CheckinRow{}
	}
	for _, row := range view.Rows {
		if row.CheckedIn {
			view.CheckedIn++
		}
	}
	view.Total = len(view.Rows)
	return view, nil
}

// TeamCheckin 签到 / 撤销一支队伍。队长通道：队员本人签自己队；
// 管理员（或 tournaments.manage）签任何队。重复签到保留首次时间。
func (s *Service) TeamCheckin(actor *model.User, tournamentID, teamID string, undo bool) (*CheckinView, error) {
	if actor == nil || strings.TrimSpace(actor.ID) == "" {
		return nil, Unauthorized("请先登录")
	}
	t, err := s.loadTournament(tournamentID)
	if err != nil {
		return nil, err
	}
	teamID = strings.TrimSpace(teamID)
	if teamID == "" {
		return nil, BadRequest("请选择要签到的队伍")
	}
	var team model.Team
	if err := s.DB.First(&team, "id = ?", teamID).Error; err != nil {
		return nil, NotFound("战队不存在")
	}
	if !s.canCheckin(actor, &team) {
		return nil, Forbidden("只有本队队员或赛事管理员能签到")
	}
	if t.Status == model.TStatusCancelled {
		return nil, Conflict("赛事已取消，签到没有意义")
	}
	var existing model.TournamentCheckin
	err = s.DB.Where("tournament_id = ? AND team_id = ?", t.ID, teamID).First(&existing).Error
	switch {
	case err == nil && undo:
		if err := s.DB.Delete(&model.TournamentCheckin{}, "id = ?", existing.ID).Error; err != nil {
			return nil, err
		}
		s.auditCheckin(actor, "checkin.undo", t.ID, team.Name)
	case err == nil:
		// 已签到——保留首次时间，幂等返回。
	case isNotFoundCheckin(err):
		row := model.TournamentCheckin{
			ID: uuid.NewString(), TournamentID: t.ID, TeamID: teamID,
			CheckedInAt: time.Now().UTC(), CheckedInBy: actor.ID,
		}
		if err := s.DB.Create(&row).Error; err != nil {
			return nil, err
		}
		s.auditCheckin(actor, "checkin.sign", t.ID, team.Name)
	default:
		return nil, err
	}
	return s.TournamentCheckinView(t.ID)
}

// ClearTeamCheckins 管理员清空本场签到（二次确认在前端做）。
func (s *Service) ClearTeamCheckins(actor *model.User, tournamentID string) (*CheckinView, error) {
	t, err := s.loadTournament(tournamentID)
	if err != nil {
		return nil, err
	}
	if err := s.RequirePermissionForUser(actor, PermTournamentsManage); err != nil {
		return nil, err
	}
	if err := s.DB.Where("tournament_id = ?", t.ID).Delete(&model.TournamentCheckin{}).Error; err != nil {
		return nil, err
	}
	s.auditCheckin(actor, "checkin.clear", t.ID, "")
	return s.TournamentCheckinView(t.ID)
}

// canCheckin 是签到闸：管理员（或 tournaments.manage）全通，其余只签自己队——
// 队员关系看 team_members（雇佣兵不在队员表里，签不了，算设计内）。
func (s *Service) canCheckin(actor *model.User, team *model.Team) bool {
	if actor == nil {
		return false
	}
	if actor.Role == model.RoleAdmin || s.RequirePermissionForUser(actor, PermTournamentsManage) == nil {
		return true
	}
	var count int64
	s.DB.Model(&model.TeamMember{}).Where("team_id = ? AND user_id = ?", team.ID, actor.ID).Count(&count)
	return count > 0
}

func (s *Service) auditCheckin(actor *model.User, action, tournamentID, teamName string) {
	detail := teamName
	if tournamentID != "" {
		detail = teamName + " · " + tournamentID
	}
	s.DB.Create(&model.AuditLog{
		ID: uuid.NewString(), ActorID: actor.ID, ActorName: actor.Username,
		Action: action, TargetType: "tournament", TargetID: tournamentID, Detail: clipRunes(detail, auditDetailMax),
	})
}

func isNotFoundCheckin(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
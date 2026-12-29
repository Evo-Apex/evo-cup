package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var draftModes = map[string]struct{ id, label string }{
	model.LandingOrderStraight: {"e70ca000-1ab0-4000-8000-000000000011", "顺序"},
	model.LandingOrderSnake:    {"e70ca000-1ab0-4000-8000-000000000012", "蛇形"},
	model.LandingOrderBalanced: {"e70ca000-1ab0-4000-8000-000000000013", "三图均衡"},
}

var draftCaptains = [2]string{"lab_captain_a", "lab_captain_b"}

func isDraftEvent(id string) bool {
	for _, mode := range draftModes {
		if mode.id == id {
			return true
		}
	}
	return false
}

func captainHashes(getenv func(string) string) ([2]string, error) {
	passwords := [2]string{getenv("LIVEAPI_LAB_CAPTAIN_A_PASSWORD"), getenv("LIVEAPI_LAB_CAPTAIN_B_PASSWORD")}
	for _, p := range passwords {
		if !utf8.ValidString(p) || utf8.RuneCountInString(p) < 8 || len(p) > 72 || strings.TrimSpace(p) != p || passwords[0] == passwords[1] {
			return [2]string{}, errors.New("请分别设置 LIVEAPI_LAB_CAPTAIN_A_PASSWORD 和 LIVEAPI_LAB_CAPTAIN_B_PASSWORD，密码不能相同，至少 8 个字符、最多 72 字节，首尾不留空格")
		}
	}
	var hashes [2]string
	for i, p := range passwords {
		hash, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
		if err != nil {
			return [2]string{}, errors.New("生成测试账号密码哈希失败")
		}
		hashes[i] = string(hash)
	}
	return hashes, nil
}

func draftUserIDs() []string {
	ids := make([]string, len(draftCaptains)*teamSize)
	for i := range ids {
		ids[i] = seedID("draft-user", i+1)
	}
	return ids
}

func draftUsername(i int) string {
	if i%teamSize == 0 {
		return draftCaptains[i/teamSize]
	}
	return fmt.Sprintf("lab_draft_p%02d", i+1)
}

func validDraftAccount(u account, i int) bool {
	if u.DraftName != draftUsername(i) {
		return false
	}
	if i%teamSize == 0 {
		return u.Role == model.RoleCaptain && u.Active && !u.Disabled
	}
	return u.Role == model.RolePlayer && u.Disabled && !u.Active
}

// 各顺序使用独立赛事，共用两支测试队。只建已确认的正选名单，抽签、推进、超时和重置都交给站内选点服务。
func buildDraft(now time.Time, order string, hashes [2]string) (*fixture, error) {
	mode, ok := draftModes[order]
	if !ok || hashes[0] == "" || hashes[1] == "" {
		return nil, errors.New("选点演练缺少有效顺序或队长密码")
	}
	start := now.Add(120 * time.Minute)
	deadline := start.Add(-3 * time.Hour)
	f := &fixture{tournament: model.Tournament{
		ID: mode.id, Slug: "liveapi-draft-" + order, Title: "队长选点演练 · " + mode.label,
		Description: "隔离测试站，两支虚构队伍。队长轮流选点，裁判核对后同步到房间。",
		Kind:        model.KindCommunity, Mode: model.ModeBattleRoyale, Status: model.TStatusCheckin,
		TeamSize: teamSize, MaxTeams: len(draftCaptains), TotalMatches: 3,
		Format: model.FormatPoints, ScoringMode: model.ScoringModeALGS, EloEnabled: false,
		StartsAt: start, RegistrationDeadline: &deadline, RosterPublishedAt: &deadline,
		LandingMode: model.LandingDraft, LandingOrder: order, LandingLead: 120, LandingSeconds: 90,
		LandingMaps: model.StringList{"worlds-edge", "storm-point", "olympus"},
		CreatedAt:   deadline.Add(-time.Hour),
	}}
	ids := draftUserIDs()
	for i, label := range []string{"演练蓝队", "演练橙队"} {
		teamID := seedID("draft-team", i+1)
		registered := deadline.Add(time.Duration(i-3) * time.Minute)
		reg := model.Registration{
			ID: seedID("draft-registration/"+order, i+1), TournamentID: mode.id, TeamID: teamID,
			Status: model.RegConfirmed, Slot: model.RegSlotMain, CreatedAt: registered,
		}
		for j := range teamSize {
			index := i*teamSize + j
			name := draftUsername(index)
			user := model.User{
				ID: ids[index], Username: name, Email: name + "@example.invalid",
				Nickname: fmt.Sprintf("%s队员%d", label, j+1), EAID: fmt.Sprintf("DRAFT_TEST_%02d", index+1),
				Role: model.RolePlayer, Status: "suspended", SuspendedAt: &registered, PasswordHash: lockedHash,
				RankTier: model.RankGold, VerifyStatus: model.VerifyApproved, CreatedAt: registered,
			}
			member := model.TeamMember{
				ID: seedID("draft-member", index+1), TeamID: teamID, UserID: user.ID, Role: model.MemberMember, JoinedAt: registered,
			}
			if j == 0 {
				user.Nickname = label + "队长"
				user.Role, user.Status, user.SuspendedAt, user.PasswordHash = model.RoleCaptain, "active", nil, hashes[i]
				member.Role = model.MemberCaptain
			}
			f.users = append(f.users, user)
			f.members = append(f.members, member)
			reg.Roster = append(reg.Roster, model.RosterEntry{UserID: user.ID, Nickname: user.Nickname, EAID: user.EAID, RankTier: user.RankTier})
		}
		f.teams = append(f.teams, model.Team{
			ID: teamID, Name: label, Tag: []string{"LABBLUE", "LABORNG"}[i], CaptainID: reg.Roster[0].UserID,
			InviteCode: rand.Text()[:8], Status: "active", VerifyStatus: model.VerifyApproved, CreatedAt: registered,
		})
		f.registrations = append(f.registrations, reg)
	}
	return f, nil
}

func seedDraft(tx *gorm.DB, state inventory, admin string, options seedOptions, hashes [2]string, now time.Time) (bool, error) {
	f, err := buildDraft(now, options.order, hashes)
	if err != nil {
		return false, err
	}
	f.tournament.CreatedBy = admin
	exists := slices.Contains(state.events, f.tournament.ID)
	reuse := slices.ContainsFunc(state.events, isDraftEvent)
	if options.renew && !exists {
		return false, errors.New("选点演练赛尚不存在，请先去掉 --renew-draft 创建")
	}
	if reuse {
		for _, team := range f.teams {
			var n int64
			if err := tx.Model(&model.Team{}).Where("id = ? AND captain_id = ? AND status = 'active'", team.ID, team.CaptainID).Count(&n).Error; err != nil || n != 1 {
				return false, errors.New("选点演练队伍的状态或队长已变动，拒绝写入")
			}
		}
	}
	if exists {
		if !options.renew {
			return false, nil
		}
		return false, renewDraft(tx, f, now)
	}
	return true, insertDraft(tx, f, reuse)
}

func insertDraft(tx *gorm.DB, f *fixture, reuse bool) error {
	if !reuse {
		if err := insertRows(tx, f, &f.users, &f.teams, &f.members); err != nil {
			return err
		}
	}
	return insertRows(tx, f, &f.tournament, &f.registrations)
}

// 只续已过选点截止时间且还没录入对局的指定演练赛。保留选点、轮次、密码和已保存的场控配置。
// 需要重新抽签时，管理员在赛事页走正常的 ResetLanding 确认流程。
func allowRenew(current, expected model.Tournament, now time.Time) bool {
	return isDraftEvent(current.ID) && current.ID == expected.ID && current.Slug == expected.Slug &&
		current.Kind == expected.Kind && current.MaxTeams == expected.MaxTeams && current.TeamSize == expected.TeamSize &&
		current.TotalMatches == expected.TotalMatches && !current.EloEnabled &&
		current.Mode == model.ModeBattleRoyale && current.LandingMode == model.LandingDraft &&
		current.LandingOrder == expected.LandingOrder && current.LandingLead == expected.LandingLead &&
		current.LandingSeconds == expected.LandingSeconds && slices.Equal(current.LandingMaps, expected.LandingMaps) &&
		(current.Status == model.TStatusCheckin || current.Status == model.TStatusOngoing) &&
		!now.Before(current.StartsAt.Add(-10*time.Minute))
}

func renewDraft(tx *gorm.DB, f *fixture, now time.Time) error {
	target := f.tournament
	var current model.Tournament
	if err := tx.Where("id = ?", target.ID).First(&current).Error; err != nil || !allowRenew(current, target, now) {
		return errors.New("只可续开已过选点截止时间、仍保留原设置的选点演练赛")
	}
	if err := tx.Exec("LOCK TABLE matches IN SHARE ROW EXCLUSIVE MODE NOWAIT").Error; err != nil {
		return errors.New("对局表正在使用，已停止续开")
	}
	var count int64
	if err := tx.Model(&model.Match{}).Where("tournament_id = ?", target.ID).Count(&count).Error; err != nil || count != 0 {
		return errors.New("演练赛已有对局或无法核对，拒绝续开")
	}
	result := tx.Model(&model.Tournament{}).Where("id = ? AND slug = ?", target.ID, target.Slug).Updates(map[string]any{
		"status": model.TStatusCheckin, "starts_at": target.StartsAt, "registration_deadline": target.RegistrationDeadline,
	})
	if result.Error != nil || result.RowsAffected != 1 {
		return errors.New("续开选点演练赛失败")
	}
	return nil
}

func printDraft(out io.Writer, options seedOptions, created bool) {
	switch {
	case created:
		fmt.Fprintln(out, "已创建双队三图选点演练赛，选点从现在开始。已有队长账号沿用原密码。")
	case options.renew:
		fmt.Fprintln(out, "已续开选点时间，原选点和账号不变。请管理员在赛事页重新抽签。")
	default:
		fmt.Fprintln(out, "选点演练赛已存在，未改动账号、选点或配置。若已过选点截止时间，可加 --renew-draft 续开。")
	}
	fmt.Fprintf(out, "演练蓝队 %s，演练橙队 %s。每轮 90 秒。\n", draftCaptains[0], draftCaptains[1])
	fmt.Fprintln(out, "LIVEAPI_FIXTURE_TOURNAMENT="+draftModes[options.order].id)
}

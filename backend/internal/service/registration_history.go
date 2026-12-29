package service

import (
	"sort"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
)

// 波 P129：报名审核页的「近 3 场」。审核新队新人的时候，最想知道的不是他 QQ 多少，
// 而是这支战队 / 这名选手最近有没有在打——没打过或很少打过的，正是想放进来的新人，
// 也是混进雇佣兵的老油条藏身处。两个口径：战队按报名记录，选手按阵容快照。
const registrationHistoryLimit = 3

// RecentMatch 是历史场次摘要：列表只露标题 + 开赛时间，点进去看详情。
type RecentMatch struct {
	Title    string    `json:"title"`
	Slug     string    `json:"slug"`
	StartsAt time.Time `json:"startsAt"`
	Status   string    `json:"status"`
}

// RegistrationHistory 是审核页一次拉全的地图：战队 id → 近 N 场，用户 id → 近 N 场。
// 两个 map 都可能是空（新队新人），前端按空数组渲染「0 场」。
type RegistrationHistory struct {
	Teams map[string][]RecentMatch `json:"teams"`
	Users map[string][]RecentMatch `json:"users"`
}

// RegistrationHistory 汇总一场赛事的参赛历史：本场所有报名战队 + 阵容选手，
// 在其余赛事里的最近 registrationHistoryLimit 场（按开赛时间倒序）。
// 数据量按后台口径算：单场最多几十支队、几百名选手，历史报名全表也就千行级，
// 一次查完在内存里分组，比 jsonb 包含查询拼 OR 便宜得多。
func (s *Service) RegistrationHistory(tournamentID string) (*RegistrationHistory, error) {
	var tour model.Tournament
	if err := s.DB.First(&tour, "id::text = ? OR slug = ?", tournamentID, tournamentID).Error; err != nil {
		return nil, NotFound("赛事不存在")
	}
	var current []model.Registration
	if err := s.DB.Where("tournament_id = ?", tour.ID).Find(&current).Error; err != nil {
		return nil, err
	}
	teamSet := map[string]bool{}
	userSet := map[string]bool{}
	for _, reg := range current {
		if reg.TeamID != "" {
			teamSet[reg.TeamID] = true
		}
		for _, entry := range reg.Roster {
			if entry.UserID != "" {
				userSet[entry.UserID] = true
			}
		}
	}
	out := &RegistrationHistory{Teams: map[string][]RecentMatch{}, Users: map[string][]RecentMatch{}}
	if len(teamSet) == 0 && len(userSet) == 0 {
		return out, nil
	}
	// 其余赛事的报名行：战队命中与阵容命中一趟扫完。
	var past []model.Registration
	if err := s.DB.Select("tournament_id", "team_id", "roster").
		Where("tournament_id <> ?", tour.ID).Find(&past).Error; err != nil {
		return nil, err
	}
	tourIDs := map[string]bool{}
	type hit struct {
		reg   model.Registration
		team  bool
		users []string
	}
	hits := make([]hit, 0, len(past))
	for _, reg := range past {
		isTeam := teamSet[reg.TeamID]
		matched := make([]string, 0, 2)
		for _, entry := range reg.Roster {
			if entry.UserID != "" && userSet[entry.UserID] {
				matched = append(matched, entry.UserID)
			}
		}
		if !isTeam && len(matched) == 0 {
			continue
		}
		tourIDs[reg.TournamentID] = true
		hits = append(hits, hit{reg: reg, team: isTeam, users: matched})
	}
	if len(hits) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(tourIDs))
	for id := range tourIDs {
		ids = append(ids, id)
	}
	var metas []model.Tournament
	if err := s.DB.Select("id", "title", "slug", "starts_at", "status").
		Where("id IN ?", ids).Find(&metas).Error; err != nil {
		return nil, err
	}
	byID := map[string]RecentMatch{}
	for _, m := range metas {
		byID[m.ID] = RecentMatch{Title: m.Title, Slug: m.Slug, StartsAt: m.StartsAt, Status: string(m.Status)}
	}
	// 分组后按开赛时间倒序截断。
	grouped := map[string][]RecentMatch{}
	add := func(key string, m RecentMatch) { grouped[key] = append(grouped[key], m) }
	for _, h := range hits {
		m, ok := byID[h.reg.TournamentID]
		if !ok {
			continue
		}
		if h.team {
			add(h.reg.TeamID, m)
		}
		for _, uid := range h.users {
			add(uid, m)
		}
	}
	for key, list := range grouped {
		seen := map[string]bool{}
		uniq := make([]RecentMatch, 0, len(list))
		for _, m := range list {
			id := m.Slug + "|" + m.Title
			if seen[id] {
				continue
			}
			seen[id] = true
			uniq = append(uniq, m)
		}
		sort.Slice(uniq, func(i, j int) bool { return uniq[i].StartsAt.After(uniq[j].StartsAt) })
		if len(uniq) > registrationHistoryLimit {
			uniq = uniq[:registrationHistoryLimit]
		}
		if _, ok := teamSet[key]; ok {
			out.Teams[key] = uniq
		} else {
			out.Users[key] = uniq
		}
	}
	return out, nil
}

// OrganizerRegistrationHistory 是队长 / 组织者工作台的同口径入口：归属闸先过 loadOrgTournament。
func (s *Service) OrganizerRegistrationHistory(actor *model.User, tournamentID string) (*RegistrationHistory, error) {
	if _, err := s.loadOrgTournament(actor, tournamentID); err != nil {
		return nil, err
	}
	return s.RegistrationHistory(tournamentID)
}

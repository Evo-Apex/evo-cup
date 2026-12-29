package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/YtMour/ApexNexus/backend/internal/apexcontrol"
	"github.com/YtMour/ApexNexus/backend/internal/apexrules"
	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/YtMour/ApexNexus/backend/internal/service"
)

type liveReport struct {
	apexrules.Report
	Problem string `json:"problem,omitempty"`
}

type liveEvent struct {
	ID        string                   `json:"id"`
	Title     string                   `json:"title"`
	Status    model.TournamentStatus   `json:"status"`
	Format    model.Format             `json:"format"`
	Threshold int                      `json:"threshold"`
	Total     int                      `json:"total"`
	Roster    []apexcontrol.RosterTeam `json:"roster"`
	Source    string                   `json:"source"`
	Suggested []apexcontrol.Slot       `json:"suggested"`
	Landing   liveLanding              `json:"landing"`
	Plan      apexcontrol.Plan         `json:"plan"`
	Next      int                      `json:"next"`
	Reports   []liveReport             `json:"reports"`
}

type liveLanding struct {
	Mode  string             `json:"mode"`
	Order string             `json:"order"`
	Maps  []string           `json:"maps"`
	Done  bool               `json:"done"`
	Slots []apexcontrol.Slot `json:"slots"`
}

func liveRoster(db *gorm.DB, t *model.Tournament) ([]apexcontrol.RosterTeam, error) {
	var regs []model.Registration
	if err := service.LandingRegistrations(db, t).Select("id", "team_id", "created_at").Preload("Team", func(tx *gorm.DB) *gorm.DB { return tx.Select("id", "name", "tag") }).
		Order("created_at ASC, id ASC").Find(&regs).Error; err != nil {
		return nil, err
	}
	var picks []model.LandingPick
	if err := db.Where("tournament_id = ?", t.ID).Find(&picks).Error; err != nil {
		return nil, err
	}
	byTeam := map[string]map[string]string{}
	random := map[string]map[string]bool{}
	for _, p := range picks {
		if byTeam[p.TeamID] == nil {
			byTeam[p.TeamID] = map[string]string{}
		}
		byTeam[p.TeamID][p.Map] = p.Spot
		if p.Random {
			if random[p.TeamID] == nil {
				random[p.TeamID] = map[string]bool{}
			}
			random[p.TeamID][p.Map] = true
		}
	}
	out := make([]apexcontrol.RosterTeam, 0, len(regs))
	for _, r := range regs {
		if r.Team == nil {
			return nil, service.Conflict("正选队伍资料不完整，请先核对报名名单。")
		}
		picks := byTeam[r.TeamID]
		if picks == nil {
			picks = map[string]string{}
		}
		out = append(out, apexcontrol.RosterTeam{TeamID: r.TeamID, Name: r.Team.Name, Tag: r.Team.Tag, Picks: picks, Random: random[r.TeamID]})
	}
	return out, nil
}

// 按每局之前的有效成绩重算。站内录入的是整队击杀，不能当作单个英雄的击杀或伤害。
func liveReports(db *gorm.DB, t *model.Tournament, roster []apexcontrol.RosterTeam) ([]liveReport, int, error) {
	var matches []model.Match
	if err := db.Where("tournament_id = ? AND status = ?", t.ID, model.MatchCompleted).Order("match_number ASC").Find(&matches).Error; err != nil {
		return nil, 0, err
	}
	var results []model.MatchResult
	var picks []model.MatchLegendPick
	if len(matches) > 0 {
		if err := db.Where("tournament_id = ?", t.ID).Order("placement, team_id").Find(&results).Error; err != nil {
			return nil, 0, err
		}
		if err := db.Where("tournament_id = ?", t.ID).Find(&picks).Error; err != nil {
			return nil, 0, err
		}
	}
	byMatch := map[string][]model.MatchResult{}
	byTeam := map[[2]string][]apexrules.Player{}
	for _, result := range results {
		byMatch[result.MatchID] = append(byMatch[result.MatchID], result)
	}
	for _, p := range picks {
		key := [2]string{p.MatchID, p.TeamID}
		byTeam[key] = append(byTeam[key], apexrules.Player{Key: apexrules.LegendKey(p.Legend)})
	}
	first, _ := apexrules.Calculate(nil)
	reports := []liveReport{{Report: first}}
	games := []apexrules.Game{}
	next := 1
	size := t.TeamSize
	if size <= 0 || size > 3 {
		size = 3
	}
	problem := ""
	for i, m := range matches {
		next = max(next, m.MatchNumber+1)
		if m.MatchNumber != i+1 {
			problem = "已完成的局序不连续或有重复，请核对录分。"
			for len(reports) < min(next, 32) {
				reports = append(reports, liveReport{Problem: problem})
			}
			if len(reports) > 1 {
				reports[len(reports)-1] = liveReport{Problem: problem}
			}
			continue
		}
		game := apexrules.Game{Number: m.MatchNumber}
		rows := byMatch[m.ID]
		seen := map[string]bool{}
		if len(rows) == 0 || len(rows) != len(roster) {
			problem = fmt.Sprintf("第 %d 局有缺失成绩，或与现正选名单数量不符。", m.MatchNumber)
		}
		for _, r := range rows {
			players := byTeam[[2]string{m.ID, r.TeamID}]
			if seen[r.TeamID] || !slices.ContainsFunc(roster, func(team apexcontrol.RosterTeam) bool { return team.TeamID == r.TeamID }) {
				problem = fmt.Sprintf("第 %d 局参赛名单与现正选队伍不一致，请人工核对。", m.MatchNumber)
			}
			if len(players) != size {
				problem = fmt.Sprintf("第 %d 局英雄记录不完整，每队需 %d 人。", m.MatchNumber, size)
			}
			seen[r.TeamID] = true
			game.Teams = append(game.Teams, apexrules.Team{Score: r.Points, Place: r.Placement, Players: players})
		}
		games = append(games, game)
		if problem != "" {
			reports = append(reports, liveReport{Problem: problem})
			continue
		}
		report, err := apexrules.Calculate(games)
		if err != nil {
			problem = err.Error()
		}
		reports = append(reports, liveReport{Report: report, Problem: problem})
	}
	return reports, next, nil
}

func loadLiveEvent(db *gorm.DB, id string) (*liveEvent, error) {
	return loadLiveData(db, id, true)
}

func loadLiveData(db *gorm.DB, id string, reports bool) (*liveEvent, error) {
	var data liveEvent
	err := db.Transaction(func(tx *gorm.DB) error {
		t, err := liveTournament(tx, id)
		if err != nil {
			return err
		}
		roster, err := liveRoster(tx, t)
		if err != nil {
			return err
		}
		data = liveEvent{ID: t.ID, Title: t.Title, Status: t.Status, Format: t.Format, Threshold: t.MatchPointThreshold, Total: t.TotalMatches, Roster: roster, Source: apexcontrol.Source(roster)}
		var saved model.ApexPlan
		res := tx.Where("tournament_id = ?", id).Limit(1).Find(&saved)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			if err = json.Unmarshal([]byte(saved.Content), &data.Plan); err != nil {
				return err
			}
			data.Plan.Revision = saved.Revision
		} else {
			data.Plan = apexcontrol.NewPlan(roster, t.TotalMatches, t.LandingMaps)
		}
		data.Suggested = apexcontrol.Reconcile(roster, data.Plan.Slots)
		data.Landing = liveLanding{Mode: t.LandingMode, Order: t.LandingOrder, Maps: t.LandingMaps}
		if t.LandingMode == model.LandingDraft {
			var progress model.LandingProgress
			if err := tx.Select("finished_at").Where("tournament_id = ?", id).Limit(1).Find(&progress).Error; err != nil {
				return err
			}
			data.Landing.Done = progress.FinishedAt != nil
			data.Landing.Slots = data.Plan.SiteSlots(roster, t.LandingMaps)
		}
		if reports {
			data.Reports, data.Next, err = liveReports(tx, t, roster)
		}
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return &data, err
}

func (h *liveHandler) event(c *gin.Context) {
	data, err := loadLiveEvent(h.svc.DB.WithContext(c.Request.Context()), c.Param("id"))
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, 200, data)
}

func saveLivePlan(db *gorm.DB, id, actor string, p apexcontrol.Plan) error {
	return db.Transaction(func(tx *gorm.DB) error {
		t, err := liveTournament(tx.Clauses(clause.Locking{Strength: "UPDATE"}), id)
		if err != nil {
			return err
		}
		roster, err := liveRoster(tx, t)
		if err != nil {
			return err
		}
		if err = p.Validate(roster); err != nil {
			return service.BadRequest("%s", err)
		}
		revision := p.Revision
		if revision < 0 {
			return service.BadRequest("版本号无效。")
		}
		p.Revision++
		p.RememberNames(roster)
		body, err := json.Marshal(p)
		if err != nil {
			return err
		}
		row := model.ApexPlan{TournamentID: id, Revision: p.Revision, UpdatedBy: actor, Content: string(body)}
		var res *gorm.DB
		if revision == 0 {
			res = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		} else {
			res = tx.Model(&model.ApexPlan{}).Where("tournament_id = ? AND revision = ?", id, revision).Updates(map[string]any{"content": row.Content, "revision": p.Revision, "updated_by": actor})
		}
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return service.Conflict("其他管理员刚保存了新版本，请刷新后核对。")
		}
		return nil
	})
}

func (h *liveHandler) save(c *gin.Context) {
	var p apexcontrol.Plan
	if !bindJSON(c, &p) {
		return
	}
	id, actor := c.Param("id"), currentUser(c)
	if err := saveLivePlan(h.svc.DB.WithContext(c.Request.Context()), id, actor.ID, p); err != nil {
		respondError(c, err)
		return
	}
	manual := []string{}
	for i, r := range p.Rounds {
		if r.Manual {
			manual = append(manual, fmt.Sprintf("第 %d 局 %s", i+1, r.Reason))
		}
	}
	h.svc.RecordAudit(actor, "liveapi.save", "tournament", id, fmt.Sprintf("版本 %d，%d 队，%d 局。%s", p.Revision+1, len(p.Slots), len(p.Rounds), strings.Join(manual, "，")))
	respondOK(c, 200, gin.H{"revision": p.Revision + 1})
}

type roomRequest struct {
	Action       string   `json:"action"`
	Ticket       string   `json:"ticket"`
	Event        string   `json:"event"`
	JobID        string   `json:"jobId"`
	Game         int      `json:"game"`
	Scope        string   `json:"scope"`
	Source       string   `json:"source"`
	Playlist     string   `json:"playlist"`
	Revision     int      `json:"revision"`
	ExpectedBans []string `json:"expectedBans"`
	Announcement string   `json:"announcement"`
	ReplaceStale bool     `json:"replaceStale"`
}

func (data *liveEvent) config(body roomRequest) (apexcontrol.Config, error) {
	p := data.Plan
	cfg := apexcontrol.Config{}
	switch body.Scope {
	case apexcontrol.All, apexcontrol.Names, apexcontrol.Drops, apexcontrol.Bans, apexcontrol.Lineup:
	default:
		return cfg, service.BadRequest("无效的操作范围。")
	}
	if data.Status == model.TStatusCancelled || data.Status == model.TStatusFinished {
		return cfg, service.Conflict("已结束或取消的赛事不允许推送。")
	}
	if p.Revision == 0 || body.Revision != p.Revision {
		return cfg, service.Conflict("请先保存配置，或刷新查看最新版本。")
	}
	if err := p.Validate(data.Roster); err != nil {
		return cfg, service.Conflict("%s", err)
	}
	if body.Scope == apexcontrol.Lineup {
		return data.lineup(body)
	}
	if body.Game < 1 || body.Game > len(p.Rounds) {
		return cfg, service.BadRequest("请选择有效局次。")
	}
	r := p.Rounds[body.Game-1]
	cfg = apexcontrol.Config{Game: body.Game, Scope: body.Scope, Slots: p.Slots, Playlist: r.Playlist}
	if body.Scope == apexcontrol.All || body.Scope == apexcontrol.Bans {
		if r.Manual {
			cfg.Bans = r.Bans
		} else {
			if body.Game > len(data.Reports) || !data.Reports[body.Game-1].CanApply {
				return cfg, service.Conflict("前局成绩或英雄记录不足，请核对录分或改用人工禁用。")
			}
			cfg.Bans = data.Reports[body.Game-1].Bans
		}
		if !slices.Equal(cfg.Bans, body.ExpectedBans) {
			return cfg, service.Conflict("禁用建议已更新，请刷新后核对。")
		}
	}
	return cfg, nil
}

// lineup 只认本场已完成的选点和裁判核对过的队号，不依赖录分局数或 BP。
// 客户端选择的是预览地图，待发送的每一个值都由服务器重读。
func (data *liveEvent) lineup(body roomRequest) (apexcontrol.Config, error) {
	var cfg apexcontrol.Config
	if data.Landing.Mode != model.LandingDraft || !data.Landing.Done || len(data.Roster) == 0 {
		return cfg, service.Conflict("请先完成本场站内选点，并核对正选名单。")
	}
	if body.Source == "" || body.Source != data.Source {
		return cfg, service.Conflict("名单或选点已更新，请重新读取站内选点。")
	}
	m, ok := apexrules.FindMap(body.Playlist)
	if !ok || !slices.Contains(data.Landing.Maps, m.ID) {
		return cfg, service.Conflict("预览地图不在本场选点范围内。")
	}
	picks := make(map[string]string, len(data.Roster))
	for _, r := range data.Roster {
		picks[r.TeamID] = r.Picks[m.ID]
	}
	for _, s := range data.Plan.Slots {
		if pick := picks[s.TeamID]; pick == "" || pick != s.Spots[m.Playlist] {
			return cfg, service.Conflict("第 %d 队缺少本站选点或与已保存的落点不一致，请重新读取后保存。", s.Slot)
		}
	}
	return apexcontrol.Config{Scope: apexcontrol.Lineup, Playlist: m.Playlist, Slots: data.Plan.Slots, ReplaceStale: body.ReplaceStale}, nil
}

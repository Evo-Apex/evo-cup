package service

// 波 P139 删队重排的管理链路：预览（不写库）→ 确认（退役旧导入行、
// 写新导入行、整场替换积分榜、全时间线重放 ELO、留版本）→ 回滚。
//
// 幂等靠 BatchHash（赛事 + 名次清单 + 规则 + 源文件）：相同输入重复提交
// 返回原版本，不再写一遍。已结算赛事重算回到原赛前快照——ELO 本来就是
// 全时间线重放，退役旧行再重建新行，重放自然从赛前算起，不在现分上累加；
// 后续已结算赛事由重放按时间顺序带上。

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/YtMour/ApexNexus/backend/internal/overstat"
	"github.com/YtMour/ApexNexus/backend/internal/scoring"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ReflowInput 是一次删队重排的入参：八张表 + 可选原始名次清单 + 删队集合。
type ReflowInput struct {
	TournamentID string          `json:"tournamentId"`
	Label        string          `json:"label"`
	Mode         string          `json:"mode"`
	DQTeams      []string        `json:"dqTeams"`
	Orders       [][]string      `json:"orders"`
	Files        []overstat.File `json:"files"`
}

// ReflowPreviewOut 是预览回包：核对表 + ELO 差异预览 + 批次哈希。
type ReflowPreviewOut struct {
	Problem  *overstat.Problem `json:"problem"`
	Result   *ReflowResult     `json:"result"`
	Elo      []model.ReflowEloDiffRow `json:"elo"`
	BatchHash string           `json:"batchHash"`
	PrevImportID string        `json:"prevImportId"`
	Affected []string          `json:"affected"`
	Teams    []model.ReflowTeamSummary `json:"teams"`
}

// PreviewEloReflow 只算不写：解析 → 重排 → ELO 差异预览（前缀重放当赛前、
// 换 Match 全重放当赛后）。
func (s *Service) PreviewEloReflow(actor *model.User, in ReflowInput) (*ReflowPreviewOut, error) {
	if err := s.RequirePermissionForUser(actor, PermEloManage); err != nil {
		return nil, err
	}
	if len(in.Files) == 0 {
		return nil, BadRequest("八张 CSV 一张都没传")
	}
	plan, err := s.planOverstatImport(OverstatImportInput{
		TournamentID: in.TournamentID,
		Files:        in.Files,
		Final:        true,
		Reflow:       &ReflowRequest{DQTeams: in.DQTeams, Mode: in.Mode, Orders: in.Orders},
	})
	if err != nil {
		return nil, err
	}
	out := &ReflowPreviewOut{Problem: plan.preview.Problem, Elo: []model.ReflowEloDiffRow{}, Affected: []string{}}
	if out.Problem != nil || plan.reflow == nil {
		return out, nil
	}
	out.Result = plan.reflow
	out.Teams = plan.reflow.Summary
	out.BatchHash = reflowBatchHash(in)
	var cur model.OverstatImport
	if in.TournamentID != "" {
		if err := s.DB.Where("tournament_id = ? AND final = ?", in.TournamentID, true).
			Order("played_at desc").First(&cur).Error; err == nil {
			out.PrevImportID = cur.ID
			out.Elo = s.reflowEloPreview(cur.ID, plan.reflow.Match)
			var later []model.OverstatImport
			s.DB.Where("tournament_id <> ? AND final = ? AND played_at > ?", in.TournamentID, true, cur.PlayedAt).
				Order("played_at asc").Find(&later)
			for _, row := range later {
				out.Affected = append(out.Affected, row.Title)
			}
		}
	}
	return out, nil
}

// reflowEloPreview 两次重放夹出本场差异：前缀（不含本场）= 赛前状态，
// 换上新 Match 的全量 = 赛后状态。
func (s *Service) reflowEloPreview(importID string, newMatch *overstat.Match) []model.ReflowEloDiffRow {
	events, binding, err := loadEloTimeline(s.DB)
	if err != nil {
		return nil
	}
	params := loadEloParams(s.DB)
	idx := -1
	for i := range events {
		if events[i].ID == importID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil
	}
	prefix, err := replayFrom(events[:idx], binding, nil, params)
	if err != nil {
		return nil
	}
	swapped := append([]eloEvent(nil), events...)
	swapped[idx].Match = newMatch
	full, err := replayFrom(swapped, binding, nil, params)
	if err != nil {
		return nil
	}
	rows := []model.ReflowEloDiffRow{}
	for _, p := range newMatch.Players {
		if p.Games <= 0 {
			continue
		}
		key := eloKeyOf(binding, p.ID)
		before := scoring.EloInitRating
		if st := prefix.States[key]; st != nil {
			before = st.Rating
		}
		after := before
		if st := full.States[key]; st != nil {
			after = st.Rating
		}
		rows = append(rows, model.ReflowEloDiffRow{OverstatID: p.ID, Name: p.Name, Team: p.Team,
			Before: before, Delta: after - before, After: after})
	}
	return rows
}

// reflowBatchHash 标识同一批结算：赛事 + 名次清单 + 规则 + 源文件。
func reflowBatchHash(in ReflowInput) string {
	parts := []string{in.TournamentID, in.Mode}
	dq := append([]string(nil), in.DQTeams...)
	sort.Strings(dq)
	parts = append(parts, strings.Join(dq, ","))
	names := []string{}
	for _, f := range in.Files {
		names = append(names, f.Name)
	}
	sort.Strings(names)
	byName := map[string]string{}
	for _, f := range in.Files {
		byName[f.Name] = f.Text
	}
	joined := []string{}
	for _, name := range names {
		sum := sha256.Sum256([]byte(byName[name]))
		joined = append(joined, name+":"+fmt.Sprintf("%x", sum[:8]))
	}
	parts = append(parts, strings.Join(joined, "|"))
	raw, err := json.Marshal(in.Orders)
	if err != nil {
		raw = []byte("[]")
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|") + "|" + string(raw)))
	return fmt.Sprintf("%x", sum)
}

// ApplyEloReflow 确认结算：退役旧导入行、写新导入行、整场替换积分榜、
// 全时间线重放 ELO、留版本。BatchHash 已 applied 的重复提交返回原版本。
func (s *Service) ApplyEloReflow(actor *model.User, in ReflowInput) (*ReflowPreviewOut, *model.EloReflowVersion, error) {
	if err := s.RequirePermissionForUser(actor, PermEloManage); err != nil {
		return nil, nil, err
	}
	if len(in.Files) == 0 {
		return nil, nil, BadRequest("八张 CSV 一张都没传")
	}
	plan, err := s.planOverstatImport(OverstatImportInput{
		TournamentID: in.TournamentID,
		Files:        in.Files,
		Final:        true,
		Reflow:       &ReflowRequest{DQTeams: in.DQTeams, Mode: in.Mode, Orders: in.Orders},
	})
	if err != nil {
		return nil, nil, err
	}
	if plan.preview.Problem != nil {
		return nil, nil, BadRequest("%s", plan.preview.Problem.Error())
	}
	result := plan.reflow
	if result == nil {
		return nil, nil, BadRequest("这份赛果没有逐局数据，重排不了——传八张表（六局 + 两张总表）")
	}
	batchHash := reflowBatchHash(in)
	now := time.Now().UTC()
	previewOut := &ReflowPreviewOut{Result: result, Elo: []model.ReflowEloDiffRow{}, Affected: []string{}, Teams: result.Summary}
	var version model.EloReflowVersion

	err = s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", eloRebuildLock).Error; err != nil {
			return err
		}
		// 幂等：同一批已结算过，直接返回原版本。
		var existing model.EloReflowVersion
		if err := tx.Where("batch_hash = ? AND status = ?", batchHash, "applied").First(&existing).Error; err == nil {
			version = existing
			previewOut.PrevImportID = existing.PrevImportID
			previewOut.Elo = existing.EloDiff
			return nil
		}
		var cur model.OverstatImport
		if err := tx.Where("tournament_id = ? AND final = ?", in.TournamentID, true).
			Order("played_at desc").First(&cur).Error; err != nil {
			return BadRequest("这场还没有已结算的赛果——先正常导入一次再重排")
		}
		// 结算前的流水（差异预览的旧端）。
		var beforeRows []model.EloHistory
		if err := tx.Where("tournament_id = ?", in.TournamentID).Find(&beforeRows).Error; err != nil {
			return err
		}
		// 退役旧行：退出 ELO 时间线，行留着（回滚的锚 + 原始数据版本）。
		if err := tx.Model(&model.OverstatImport{}).Where("id = ?", cur.ID).
			Updates(map[string]any{"final": false, "elo_enabled": false}).Error; err != nil {
			return err
		}
		newRecord := cur
		newRecord.ID = uuid.NewString()
		newRecord.Data = result.Match
		newRecord.Fingerprint = reflowFingerprint(in, result)
		newRecord.CreatedBy, newRecord.CreatedAt, newRecord.UpdatedAt = actor.ID, now, now
		if err := tx.Create(&newRecord).Error; err != nil {
			return err
		}
		plan.record = &newRecord
		previewOut.PrevImportID = cur.ID
		if err := saveOverstatPlayers(tx, plan, actor.ID, now); err != nil {
			return err
		}
		if err := writeOverstatStandings(tx, plan, now); err != nil {
			return err
		}
		view, err := (&Service{DB: tx}).ComputeStandings(in.TournamentID)
		if err != nil {
			return err
		}
		if err := finishOverstatStandings(tx, view, &newRecord); err != nil {
			return err
		}
		// 发过 EP 的场次才走 EP 核验（重排换了赛果源，EP 要能重新认出来）；
		// 没发过的场 previewEP 的 sourceFingerprint 本来就空，不是错误。
		if _, paid, err := lockEPEvent(tx, in.TournamentID); err != nil {
			return err
		} else if paid {
			epPreview, err := previewEP(tx, in.TournamentID, nil, false, nil, nil)
			if err != nil {
				return err
			}
			if epPreview != nil && epPreview.sourceFingerprint == "" {
				texts := make([]string, 0, len(epPreview.Issues))
				for _, issue := range epPreview.Issues {
					texts = append(texts, issue.Text)
				}
				return Conflict("重排未通过 EP 核验：%s", strings.Join(texts, "；"))
			}
		}
		// 全时间线重放 ELO——重排后的数据从原赛前快照算起。
		if err := rebuildElo(tx); err != nil {
			return err
		}
		// 结算后流水 → 逐人差异。
		var afterRows []model.EloHistory
		if err := tx.Where("tournament_id = ?", in.TournamentID).Find(&afterRows).Error; err != nil {
			return err
		}
		beforeByUser := map[string]model.EloHistory{}
		for _, row := range beforeRows {
			beforeByUser[row.UserID] = row
		}
		names := map[string]model.ReflowEloDiffRow{}
		var players []model.OverstatPlayer
		tx.Find(&players)
		for _, p := range players {
			names[p.UserID] = model.ReflowEloDiffRow{OverstatID: p.OverstatID, Name: p.Name, Team: p.Team}
		}
		diff := []model.ReflowEloDiffRow{}
		for _, row := range afterRows {
			base, ok := names[row.UserID]
			if !ok {
				continue
			}
			old := beforeByUser[row.UserID]
			base.Before = old.RatingAfter
			base.Delta = row.RatingAfter - old.RatingAfter
			base.After = row.RatingAfter
			diff = append(diff, base)
		}
		sort.Slice(diff, func(i, j int) bool { return diff[i].Delta < diff[j].Delta })
		// 后续已结算赛事名单。
		var later []model.OverstatImport
		tx.Where("tournament_id <> ? AND final = ? AND played_at > ?", in.TournamentID, true, cur.PlayedAt).
			Order("played_at asc").Find(&later)
		affected := []string{}
		for _, row := range later {
			affected = append(affected, row.Title)
		}
		version = model.EloReflowVersion{
			ID: uuid.NewString(), TournamentID: in.TournamentID, ImportID: newRecord.ID, PrevImportID: cur.ID,
			Label: in.Label, BatchHash: batchHash, Mode: orMode(in.Mode),
			DQTeams: model.StringList(in.DQTeams), Orders: model.OrderList(result.Orders), OrderHash: result.OrderHash,
			SourceFiles: reflowSourceFiles(in.Files), Audit: result.Audit, Summary: result.Summary,
			EloDiff: diff, Affected: model.StringList(affected), Status: "applied",
			CreatedBy: actor.ID, CreatedAt: now,
		}
		if err := tx.Create(&version).Error; err != nil {
			return err
		}
		previewOut.Elo = diff
		previewOut.Affected = affected
		return nil
	})
	if err != nil {
		return nil, nil, ErrFromDB(err, "重排结算失败")
	}
	if err := s.afterOverstatChange(plan.tournament, true, nil); err != nil {
		return nil, nil, err
	}
	s.RecordAudit(actor, "elo.reflow", "elo_reflow_version", version.ID,
		fmt.Sprintf("删队重排《%s》：%d 队、模式 %s、删 %s、批次 %s",
			plan.record.Title, len(version.DQTeams), version.Mode,
			strings.Join(version.DQTeams, "、"), version.BatchHash[:12]))
	return previewOut, &version, nil
}

// EloReflowVersions 一场的版本列表（新在前）。
func (s *Service) EloReflowVersions(tournamentID string) ([]model.EloReflowVersion, error) {
	var rows []model.EloReflowVersion
	if err := s.DB.Where("tournament_id = ?", tournamentID).Order("created_at desc").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// RollbackEloReflow 回滚：退役版本写的新行、把旧行请回来、整场重写、重放。
func (s *Service) RollbackEloReflow(actor *model.User, versionID string) error {
	if err := s.RequirePermissionForUser(actor, PermEloManage); err != nil {
		return err
	}
	var version model.EloReflowVersion
	if err := s.DB.First(&version, "id = ?", versionID).Error; err != nil {
		return NotFound("版本不存在")
	}
	if version.Status != "applied" {
		return Conflict("这版已经回滚过了")
	}
	now := time.Now().UTC()
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", eloRebuildLock).Error; err != nil {
			return err
		}
		var oldRow model.OverstatImport
		if err := tx.First(&oldRow, "id = ?", version.PrevImportID).Error; err != nil {
			return NotFound("回滚锚（旧导入行）不在了")
		}
		if err := tx.Model(&model.OverstatImport{}).Where("id = ?", version.ImportID).
			Updates(map[string]any{"final": false, "elo_enabled": false}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.OverstatImport{}).Where("id = ?", oldRow.ID).
			Updates(map[string]any{"final": true, "elo_enabled": oldRow.EloEnabled || true}).Error; err != nil {
			return err
		}
		oldRow.EloEnabled = true
		oldRow.Final = true
		plan := reflowRollbackPlan(tx, &oldRow)
		if err := saveOverstatPlayers(tx, plan, actor.ID, now); err != nil {
			return err
		}
		if err := writeOverstatStandings(tx, plan, now); err != nil {
			return err
		}
		view, err := (&Service{DB: tx}).ComputeStandings(oldRow.TournamentID)
		if err != nil {
			return err
		}
		if err := finishOverstatStandings(tx, view, &oldRow); err != nil {
			return err
		}
		if err := rebuildElo(tx); err != nil {
			return err
		}
		return tx.Model(&model.EloReflowVersion{}).Where("id = ?", version.ID).
			Update("status", "rolled-back").Error
	})
	if err != nil {
		return ErrFromDB(err, "回滚失败")
	}
	if err := s.afterOverstatChange(nil, true, nil); err != nil {
		return err
	}
	s.RecordAudit(actor, "elo.reflow.rollback", "elo_reflow_version", version.ID,
		fmt.Sprintf("回滚删队重排《%s》版本 %s", version.Label, version.ID[:8]))
	return nil
}

// reflowRollbackPlan 拿旧导入行拼一个能喂 saveOverstatPlayers /
// writeOverstatStandings 的 plan：绑定和 prior 都从库里现读。
func reflowRollbackPlan(tx *gorm.DB, row *model.OverstatImport) *overstatPlan {
	players := row.Data.Players
	prior := map[string]model.OverstatPlayer{}
	binding := map[string]string{}
	rows := make([]model.OverstatPlayer, 0, len(players))
	ids := make([]string, 0, len(players))
	for _, p := range players {
		ids = append(ids, p.ID)
	}
	if len(ids) > 0 {
		tx.Where("overstat_id IN ?", ids).Find(&rows)
	}
	for _, p := range rows {
		prior[p.OverstatID] = p
		binding[p.OverstatID] = p.UserID
	}
	previewRows := make([]OverstatPlayerRow, 0, len(players))
	for _, p := range players {
		previewRows = append(previewRows, OverstatPlayerRow{OverstatID: p.ID, Name: p.Name, Team: p.Team,
			UserID: binding[p.ID], Source: "bound"})
	}
	var tour model.Tournament
	if row.TournamentID != "" {
		tx.First(&tour, "id = ?", row.TournamentID)
	}
	return &overstatPlan{
		preview:   &OverstatPreview{Players: previewRows},
		tournament: &tour,
		record:    row,
		prior:     prior,
		binding:   binding,
		standings: true,
	}
}

func reflowSourceFiles(files []overstat.File) []model.ReflowSourceFile {
	out := make([]model.ReflowSourceFile, 0, len(files))
	for _, f := range files {
		out = append(out, model.ReflowSourceFile{Name: f.Name, Text: f.Text})
	}
	return out
}

func reflowFingerprint(in ReflowInput, result *ReflowResult) string {
	parts := []string{in.TournamentID, result.OrderHash, orMode(in.Mode)}
	dq := append([]string(nil), in.DQTeams...)
	sort.Strings(dq)
	parts = append(parts, strings.Join(dq, ","))
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return fmt.Sprintf("%x", sum)
}

func orMode(mode string) string {
	if mode == "" {
		return "reflow"
	}
	return mode
}
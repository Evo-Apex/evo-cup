package service

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/YtMour/ApexNexus/backend/internal/overstat"
	"github.com/YtMour/ApexNexus/backend/internal/scoring"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type EPPreview struct {
	model.EPSettlement
	DefaultMultiplier float64 `json:"defaultMultiplier"`
	// Profile 是本场命中的倍率 profile 名（regular / match_point / metal /
	// metal_match_point），Bases 是本场用的名次段基础分——都进快照与前端展示。
	Profile string `json:"profile"`
	Bases   []int  `json:"bases"`
	// Issues 是拦截确认的问题：Key 空的拦全场；有 Key 的是某一队或某一人的出场
	// 问题，前端可以勾「跳过」 waive 掉再确认（波 P128）。
	Issues []EPIssue `json:"issues"`
	// Notes 是提醒不拦确认，比如名字像金属杯但免审开关没开。
	Notes             []string `json:"notes,omitempty"`
	CanConfirm        bool     `json:"canConfirm"`
	sourceFingerprint string
}

// EPIssue 一条结算问题。Key 是 waive 的凭据：出场局数 games:<编号>、
// 队伍没匹配到排名 rank:<队伍ID>、未绑定 bind:<编号>、多编号 multi:<编号>、
// 不在报名阵容 roster:<编号>。
type EPIssue struct {
	Key        string `json:"key,omitempty"`
	Text       string `json:"text"`
	OverstatID string `json:"overstatId,omitempty"`
	TeamID     string `json:"teamId,omitempty"`
	Name       string `json:"name,omitempty"`
	// Warn 波 P140：提示不挡发放——前端照摆横幅，canConfirm 和 token 照给。
	Warn bool `json:"warn,omitempty"`
}

// hasBlockingIssue 只有非 Warn 的 issue 才挡核验和发放。
func hasBlockingIssue(issues []EPIssue) bool {
	for _, issue := range issues {
		if !issue.Warn {
			return true
		}
	}
	return false
}

type EPConfirmation struct {
	Token      string   `json:"token"`
	Multiplier *float64 `json:"multiplier"`
	Reason     string   `json:"reason"`
	// Waived 是勾了跳过的出场问题键；Ranks 是手工补的最终排名（队伍 ID → 名次）。
	Waived []string       `json:"waived"`
	Ranks  map[string]int `json:"ranks"`
}

func sortedWaived(waive map[string]bool) []string {
	if len(waive) == 0 {
		return nil
	}
	keys := make([]string, 0, len(waive))
	for k := range waive {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func waiveSet(waived []string) map[string]bool {
	set := make(map[string]bool, len(waived))
	for _, k := range waived {
		if k != "" {
			set[k] = true
		}
	}
	return set
}

// EPEvent 是管理员选场时需要的摘要，不加载赛事完整赛果和选手信息。
type EPEvent struct {
	ID       string                 `json:"id"`
	Slug     string                 `json:"slug"`
	Title    string                 `json:"title"`
	StartsAt time.Time              `json:"startsAt"`
	Status   model.TournamentStatus `json:"status"`
	Format   model.Format           `json:"format"`
	Revision int                    `json:"revision"`
	Played   int                    `json:"played"`
}

func (s *Service) EPEvents(actor *model.User) ([]EPEvent, error) {
	if !s.CanManageEP(actor) {
		return nil, Forbidden("无权查看 EP 结算赛事")
	}
	events := []EPEvent{}
	err := s.DB.Table("tournaments AS t").Select(`
		t.id, t.slug, t.title, t.starts_at, t.status, t.format,
		COALESCE((SELECT MAX(revision) FROM ep_settlements WHERE tournament_id = t.id), 0) AS revision,
		COALESCE((SELECT (data ->> 'played')::int FROM overstat_imports
			WHERE tournament_id = t.id AND final ORDER BY updated_at DESC LIMIT 1), 0) AS played`).
		// 波 P129：只看 status=finished 会漏掉导了终局赛果还没关场的赛事——
		// 生产就漏了一场「EVO 赛点制常规赛 #1」。有终局导入或已有结算快照的都进列表。
		// 波 P129.7：P129 的括号漏了右半边——AND 比 OR 绑得紧，实际执行的是
		// `finished OR imports OR (settlements AND reward=EP)`。
		// 波 P129.7 修二：补上括号后 reward=EP 罩住全部分支，可 evo-1-3718 的
		// reward_type 是 custom（生产实查）——照样进不来。入选条件改成看
		// 「EP 结算信号」而不是奖励类型设置：左半边收 evo_points / 终局导入 /
		// 结算快照三者任一，右半边收 finished / 终局导入 / 结算快照三者任一。
		// finished 的纯训练赛（无导入无结算）两边都不沾，照旧不进。
		Where(`(t.reward_type = ?
				OR EXISTS (SELECT 1 FROM overstat_imports i WHERE i.tournament_id = t.id AND i.final)
				OR EXISTS (SELECT 1 FROM ep_settlements es WHERE es.tournament_id = t.id))
			AND (t.status = ?
				OR EXISTS (SELECT 1 FROM overstat_imports i WHERE i.tournament_id = t.id AND i.final)
				OR EXISTS (SELECT 1 FROM ep_settlements es WHERE es.tournament_id = t.id))`,
			model.RewardTypeEvoPoints, model.TStatusFinished).
		Order("t.starts_at DESC, t.id DESC").Scan(&events).Error
	// 波 P129.7：同 slug 两行（误重复建档）在下拉里并排出现两条一样的——
	// 排序是 starts_at DESC，同 slug 保留最新的那条。
	if err != nil {
		return events, err
	}
	seen := make(map[string]bool, len(events))
	deduped := events[:0]
	for _, e := range events {
		if e.Slug != "" && seen[e.Slug] {
			continue
		}
		if e.Slug != "" {
			seen[e.Slug] = true
		}
		deduped = append(deduped, e)
	}
	return deduped, err
}

func epRate(def float64, last float64, input *float64) (float64, error) {
	if input == nil {
		if last > 0 {
			return last, nil
		}
		return def, nil
	}
	n := *input
	if math.IsNaN(n) || n < 0.01 || n > 100 || math.Round(n*100)/100 != n {
		return 0, BadRequest("EP 倍率需为 0.01 到 100，最多两位小数")
	}
	return n, nil
}

// epAward 名次段基础分查表，乘 profile 倍率，再按出场局数占比折算：
// 中间过程保留精度，只对最后的整数 EP 四舍五入。分母是终局实际总局数。
func epAward(r *model.EPResult, played int, multiplier float64, bases []int) {
	if len(bases) != 9 {
		// 设置行残缺或测试直接构造 preview 时的兜底。
		bases = DefaultEPSetting().Bases
	}
	r.Base = int64(bases[epBand(r.Rank)])
	r.Bonus = 0
	// played 是队打的局数（波 P140.1 起不再传全场局数）：冠军队定冠收工的
	// 5/5 出场拿满 base，同队板凳席才按 count/played 折。
	scaled := (r.Base + r.Bonus) * int64(r.Games) * int64(math.Round(multiplier*100))
	denominator := int64(played) * 100
	r.Points = (scaled + denominator/2) / denominator
}

func (s *Service) PreviewEP(actor *model.User, tournamentID string, multiplier *float64, waive []string, ranks map[string]int) (*EPPreview, error) {
	if !s.CanManageEP(actor) {
		return nil, Forbidden("无权结算 EP")
	}
	var p *EPPreview
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		p, err = previewEP(tx, tournamentID, multiplier, false, waive, ranks)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return p, err
}

// 预览只读。确认时重算，不接受前端传来的名单、分数或旧版本。
func previewEP(tx *gorm.DB, id string, multiplier *float64, lock bool, waived []string, rankOverrides map[string]int) (*EPPreview, error) {
	var event model.Tournament
	q := tx.Where("id::text = ? OR slug = ?", id, id)
	if lock {
		// 与 Overstat 导入、账号绑定共用锁，避免结算读到一半换了数据。
		if err := tx.Exec("SELECT pg_advisory_xact_lock_shared(?)", eloRebuildLock).Error; err != nil {
			return nil, err
		}
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.First(&event).Error; err != nil {
		return nil, err
	}
	var last model.EPSettlement
	if err := tx.Where("tournament_id = ?", event.ID).Order("revision DESC").Limit(1).Find(&last).Error; err != nil {
		return nil, err
	}
	set := loadEPSetting(tx)
	profile := epProfile(event.Format, event.MetalExemptionEnabled)
	def := set.Multipliers[profile]
	rate, err := epRate(def, last.Multiplier, multiplier)
	if err != nil {
		return nil, err
	}
	waive := waiveSet(waived)
	ranks := make(map[string]int, len(rankOverrides))
	for team, v := range rankOverrides {
		if team == "" || v < 1 || v > 99 {
			return nil, BadRequest("手工补的最终排名要在 1 到 99")
		}
		ranks[team] = v
	}
	p := &EPPreview{EPSettlement: model.EPSettlement{
		TournamentID: event.ID, Title: event.Title, Revision: last.Revision, Multiplier: rate, Rows: []model.EPResult{},
		Waived: sortedWaived(waive), RankOverrides: ranks,
	}, DefaultMultiplier: def, Profile: profile, Bases: epEffectiveBases(set, profile), Issues: []EPIssue{}}
	if strings.Contains(event.Title, "金属杯") && (profile == "regular" || profile == "match_point") {
		p.Notes = append(p.Notes, fmt.Sprintf("标题看着是金属杯，但「金属杯免审」开关没开，profile 命中了 %s——要在赛事上开开关或单场覆盖倍率", profile))
	}
	if (profile == "metal" || profile == "metal_match_point") && !strings.Contains(event.Title, "金属杯") {
		// 波 P130.4：反向情况——标题是常规赛但免审开关开着，基础分表整个换成金属杯口径
		//（约为常规赛制的 8 折），管理员以为「倍率被按 0.8 算」。明说这不是倍率的锅。
		p.Notes = append(p.Notes, fmt.Sprintf("标题没有「金属杯」，但赛事的「金属杯免审」开着，profile 命中了 %s——基础分表按金属杯口径取（约为常规赛制的 8 折），不是倍率算错；要改就在赛事上关掉免审，或单场覆盖倍率补回", profile))
	}
	if event.RewardType != model.RewardTypeEvoPoints {
		// key 给结算页的「设为 EP 奖励」按钮定位用（波 P130.1）。
		p.Issues = append(p.Issues, EPIssue{Key: "reward_type", Text: "这场比赛未配置 EP 奖励"})
	}
	if event.Status != model.TStatusFinished {
		p.Issues = append(p.Issues, EPIssue{Text: "请先完成赛事结算"})
	}
	if event.Mode != model.ModeBattleRoyale {
		p.Issues = append(p.Issues, EPIssue{Text: "目前仅支持大逃杀赛果"})
	}
	// 波 P139：一场可能留着退役的旧导入行（删队重排的版本锚）——
	// 先捞 final 的那行，别让 EP 核验认到退役行头上。
	var imp model.OverstatImport
	if err := tx.Where("tournament_id = ?", event.ID).Order("final DESC, created_at DESC").Limit(1).Find(&imp).Error; err != nil {
		return nil, err
	}
	if !imp.Final || imp.Data == nil || imp.Data.Played <= 0 {
		p.Issues = append(p.Issues, EPIssue{Text: "请导入最终 Overstat 赛果"})
	} else {
		if imp.Fingerprint == "" {
			imp.Fingerprint = overstatFingerprint(imp.Data)
		}
		if used, err := epSourceTaken(tx, imp.Fingerprint, event.ID); err != nil {
			return nil, err
		} else if used {
			p.Issues = append(p.Issues, EPIssue{Text: epSourceUsed})
		}
		p.Played = imp.Data.Played
		if len(imp.Data.Games) != p.Played {
			p.Issues = append(p.Issues, EPIssue{Text: "请补齐逐局 CSV，EP 不能按全员打满估算"})
		}
	}
	if hasBlockingIssue(p.Issues) {
		return p, nil
	}

	// 结算时锁住已确认名册及可被判罚置零的单局成绩，预览则在只读快照上查。
	regs := tx.Select("team_id, roster").Where("tournament_id = ? AND status = ?", event.ID, model.RegConfirmed)
	if lock {
		regs = regs.Clauses(clause.Locking{Strength: "SHARE"})
		var results []model.MatchResult
		if err := tx.Select("id").Where("tournament_id = ?", event.ID).
			Clauses(clause.Locking{Strength: "SHARE"}).Find(&results).Error; err != nil {
			return nil, err
		}
	}
	var roster []model.Registration
	if err := regs.Find(&roster).Error; err != nil {
		return nil, err
	}
	var numbers []int
	if err := tx.Model(&model.Match{}).Where("tournament_id = ? AND status = ?", event.ID, model.MatchCompleted).
		Order("match_number").Pluck("match_number", &numbers).Error; err != nil {
		return nil, err
	}
	if len(numbers) != p.Played {
		p.Issues = append(p.Issues, EPIssue{Text: "站内已完成局数与 Overstat 不符"})
		return p, nil
	}
	for i, n := range numbers {
		if n != i+1 || imp.Data.Games[i].Number != n {
			p.Issues = append(p.Issues, EPIssue{Text: "逐局序号重复或不完整，请核对导入文件"})
			return p, nil
		}
	}
	view, err := (&Service{DB: tx}).ComputeStandingsFull(event.ID)
	if err != nil {
		return nil, err
	}
	// 波 P130.4：四个条件原来挤成一句「请先核实站内最终排名、冠军和实际局数」，
	// 管理员对着已结束、冠军也设了的赛事干瞪眼。拆开说清是哪一种。
	// 波 P140：局数不一致降级为提示——赛点制积分榜冻结在冠军局是展示口径，
	// Full 榜已经吃全局；真缺局（冻结口径之外还差）也只提示不锁发放。
	roundsMismatch := view.RoundsPlayed != p.Played
	if roundsMismatch || view.Champion == nil || len(view.Rows) == 0 || !view.Rows[0].Champion {
		switch {
		case roundsMismatch:
			p.Issues = append(p.Issues, EPIssue{Warn: true, Text: fmt.Sprintf("站内积分局数 %d 与 Overstat 总局数 %d 不一致——核对逐局记录或重新导入赛果（赛点制定冠冻结只提示，不挡发放）", view.RoundsPlayed, p.Played)})
		case view.Champion == nil:
			p.Issues = append(p.Issues, EPIssue{Text: "积分榜里没有冠军——在赛事编辑里设置冠军队伍，或确认积分第一就是冠军"})
			return p, nil
		case len(view.Rows) == 0:
			p.Issues = append(p.Issues, EPIssue{Text: "积分榜没有任何队伍——冠军队和其它战队都要是「已确认」报名才计入（候补 / 退赛 / 取消资格不计）"})
			return p, nil
		default:
			p.Issues = append(p.Issues, EPIssue{Text: fmt.Sprintf("冠军「%s」不在积分榜的已确认队伍里——检查它的报名状态（候补 / 退赛 / 取消资格 / 报名被删？）", view.Champion.Name)})
			return p, nil
		}
	}
	ids := make([]string, 0, len(imp.Data.Players))
	for _, pl := range imp.Data.Players {
		ids = append(ids, pl.ID)
	}
	var users []epBinding
	if err := tx.Table("overstat_players p").Select("p.overstat_id, u.id AS user_id, COALESCE(NULLIF(u.nickname, ''),u.username) AS name").
		Joins("JOIN users u ON u.id=p.user_id").Where("p.overstat_id IN ?", ids).Scan(&users).Error; err != nil {
		return nil, err
	}
	p.fillRows(imp, roster, users, view.Rows, waive, ranks)
	if hasBlockingIssue(p.Issues) {
		return p, nil
	}
	// 到此赛果本身已通过核验。重导允许保存正确的赛果，即便扣回所需的余额暂时不足。
	p.sourceFingerprint = imp.Fingerprint
	p.differences(last.Rows)
	debits := make([]string, 0)
	for _, row := range p.Rows {
		if row.Delta < 0 {
			debits = append(debits, row.UserID)
		}
	}
	if len(debits) > 0 {
		var accounts []model.EPAccount
		if err := tx.Where("user_id IN ?", debits).Find(&accounts).Error; err != nil {
			return nil, err
		}
		available := map[string]int64{}
		for _, a := range accounts {
			available[a.UserID] = a.Available
		}
		for _, row := range p.Rows {
			if row.Delta < 0 && available[row.UserID] < -row.Delta {
				p.Issues = append(p.Issues, EPIssue{Text: fmt.Sprintf("%s 可用 EP 不足以扣回 %d EP，请先处理差额", row.Name, -row.Delta), Name: row.Name})
			}
		}
	}
	if hasBlockingIssue(p.Issues) {
		p.CanConfirm = false
	}
	if p.CanConfirm {
		// 版本含上次确认次数、导入版本和将实际到账的逐人明细。
		b, err := json.Marshal([]any{p.EPSettlement, p.DefaultMultiplier, imp.ID, imp.UpdatedAt, imp.Fingerprint})
		if err != nil {
			return nil, err
		}
		hash := sha256.Sum256(b)
		p.Token = hex.EncodeToString(hash[:])
	}
	return p, nil
}

type epBinding struct{ OverstatID, UserID, Name string }

// 按逐局选手 ID 计数，不读传奇记录（传奇名未知也算出场），不按同名猜账号。
// 绑定、报名快照、已确认排名三者必须指向同一位选手和同一支参赛队。
// 波 P128：waive 里勾过的出场问题不再拦全场；ranks 给没匹配到最终排名的队伍
// 手工补一个名次，补过的队按补的名次发。
func (p *EPPreview) fillRows(imp model.OverstatImport, roster []model.Registration, users []epBinding, standings []scoring.Row, waive map[string]bool, ranks map[string]int) {
	standingsByID := map[string]scoring.Row{}
	for _, r := range standings {
		standingsByID[r.TeamID] = r
	}
	byTeam := map[string]map[string]bool{}
	for _, reg := range roster {
		byTeam[reg.TeamID] = map[string]bool{}
		for _, member := range reg.Roster {
			byTeam[reg.TeamID][member.UserID] = true
		}
	}
	bind := map[string]epBinding{}
	for _, user := range users {
		bind[user.OverstatID] = user
	}
	players := map[string]overstat.Player{}
	for _, pl := range imp.Data.Players {
		players[pl.ID] = pl
	}
	games := map[string]int{}
	for _, g := range imp.Data.Games {
		seen := map[string]bool{}
		sizes := map[string]int{}
		for _, member := range g.Players {
			pl, ok := players[member.ID]
			sizes[member.Team]++
			if !ok || pl.Team != member.Team || seen[member.ID] || sizes[member.Team] > overstat.TeamSize {
				p.Issues = append(p.Issues, EPIssue{Text: fmt.Sprintf("第 %d 局 %s 出场记录异常，请检查逐局文件", g.Number, member.Name)})
				return
			}
			seen[member.ID] = true
			games[member.ID]++
		}
	}
	used := map[string]bool{}
	// 波 P140.1：每支队实际打了几局——出场折算的分母。赛点制冠军第 5 把
	// 定冠收工，全队 5/5 出场不该被 p.Played=6 折成 5/6；只有同队有人
	// 坐板凳（count < 队局数）才折。
	teamGames := map[string]int{}
	for _, g := range imp.Data.Games {
		seen := map[string]bool{}
		for _, member := range g.Players {
			if seen[member.Team] {
				continue
			}
			seen[member.Team] = true
			teamGames[member.Team]++
		}
	}
	skip := func(key, text, overstatID, teamID, name string) {
		if waive[key] {
			return
		}
		p.Issues = append(p.Issues, EPIssue{Key: key, Text: text, OverstatID: overstatID, TeamID: teamID, Name: name})
	}
	for _, pl := range imp.Data.Players {
		id := imp.Teams[pl.Team]
		user := bind[pl.ID]
		count := games[pl.ID]
		rank, patched := standingsByID[id]
		if ov, ok := ranks[id]; ok {
			rounds := count
			if rounds == 0 {
				rounds = 1
			}
			rank = scoring.Row{TeamID: id, Name: pl.Team, Rank: ov, Rounds: rounds}
			patched = true
		}
		switch {
		case count == 0 && pl.Games == 0:
			continue
		case count != pl.Games || count <= 0 || count > p.Played:
			skip("games:"+pl.ID, pl.Name+" 出场局数不一致", pl.ID, id, pl.Name)
			continue
		case id == "" || (!patched && (rank.Rank < 1 || rank.Rounds == 0)):
			skip("rank:"+id, pl.Team+" 未匹配有效的最终排名，请核对参赛队伍", pl.ID, id, pl.Team)
			continue
		case user.UserID == "":
			skip("bind:"+pl.ID, pl.Name+" 未绑定有效账号", pl.ID, id, pl.Name)
			continue
		case used[user.UserID]:
			skip("multi:"+pl.ID, user.Name+" 匹配到多个 Overstat 编号，请核对", pl.ID, id, pl.Name)
			continue
		case !byTeam[id][user.UserID]:
			skip("roster:"+pl.ID, user.Name+" 不在「"+rank.Name+"」报名阵容中", pl.ID, id, rank.Name)
			continue
		default:
			used[user.UserID] = true
			row := model.EPResult{UserID: user.UserID, Name: user.Name, TeamID: id, TeamName: rank.Name, Rank: rank.Rank, Games: count}
			denom := teamGames[pl.Team]
			if denom <= 0 {
				denom = p.Played
			}
			epAward(&row, denom, p.Multiplier, p.Bases)
			p.Rows = append(p.Rows, row)
		}
	}
	if len(p.Rows) == 0 && len(p.Issues) == 0 {
		p.Issues = append(p.Issues, EPIssue{Text: "未找到有效出场记录"})
	}
}

func (p *EPPreview) differences(last []model.EPResult) {
	previous := map[string]model.EPResult{}
	for _, row := range last {
		if row.Points > 0 {
			previous[row.UserID] = row
		}
	}
	for i := range p.Rows {
		r := &p.Rows[i]
		r.Previous = previous[r.UserID].Points
		r.Delta = r.Points - r.Previous
		p.CanConfirm = p.CanConfirm || r.Delta != 0
		delete(previous, r.UserID)
	}
	// 重导后不再上场的选手也要展示并扣回原奖励，不得漏掉负差额。
	for _, row := range previous {
		p.Rows = append(p.Rows, model.EPResult{UserID: row.UserID, Name: row.Name, TeamID: row.TeamID, TeamName: row.TeamName, Previous: row.Points, Delta: -row.Points})
		p.CanConfirm = true
	}
	sort.Slice(p.Rows, func(i, j int) bool {
		a, b := p.Rows[i], p.Rows[j]
		if a.Rank != b.Rank {
			return a.Rank < b.Rank
		}
		return a.UserID < b.UserID
	})
}

func (s *Service) ConfirmEP(actor *model.User, id string, in EPConfirmation) (*EPPreview, error) {
	if !s.CanManageEP(actor) {
		return nil, Forbidden("无权结算 EP")
	}
	if in.Token == "" {
		return nil, BadRequest("请先预览本场 EP")
	}
	in.Reason = strings.TrimSpace(in.Reason)
	var result *EPPreview
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		p, err := previewEP(tx, id, in.Multiplier, true, in.Waived, in.Ranks)
		if err != nil {
			return err
		}
		if !p.CanConfirm || p.Token != in.Token {
			return Conflict("预览已失效或已经结算，请刷新确认名单")
		}
		if utf8.RuneCountInString(in.Reason) > 200 {
			return BadRequest("EP 结算原因最多 200 字")
		}
		if in.Reason == "" && (p.Revision > 0 || p.Multiplier != p.DefaultMultiplier || len(p.Waived) > 0 || len(p.RankOverrides) > 0) {
			return BadRequest("更正 EP、变更默认倍率、跳过出场问题或手工补排名须填写 1～200 字原因，选手可见")
		}
		p.Revision++
		p.ActorID = actor.ID
		p.Reason = firstNonBlank(in.Reason, "按赛事终局发放")
		if err := claimEPSource(tx, p.sourceFingerprint, p.TournamentID); err != nil {
			return err
		}
		if err := tx.Create(&p.EPSettlement).Error; err != nil {
			return err
		}
		if err := p.post(tx, actor); err != nil {
			return err
		}
		p.CanConfirm = false
		p.Token = ""
		result = p
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (p *EPPreview) post(tx *gorm.DB, actor *model.User) error {
	svc := &Service{DB: tx}
	// 多场比赛或多名管理员并发确认时，以相同顺序锁账户。
	rows := append([]model.EPResult{}, p.Rows...)
	sort.Slice(rows, func(i, j int) bool { return rows[i].UserID < rows[j].UserID })
	kind, title := "settlement", "赛事 EP 到账"
	if p.Revision > 1 {
		kind, title = "correction", "赛事 EP 更正"
	}
	for _, r := range rows {
		if r.Delta == 0 {
			continue
		}
		reason := fmt.Sprintf("「%s」第 %d 名，出场 %d/%d 局，倍率 ×%g", p.Title, r.Rank, r.Games, p.Played, p.Multiplier)
		if r.Games == 0 {
			reason = fmt.Sprintf("「%s」更正后无出场记录，倍率 ×%g", p.Title, p.Multiplier)
		}
		if p.Multiplier != p.DefaultMultiplier {
			reason += fmt.Sprintf("（默认 ×%g）", p.DefaultMultiplier)
		}
		if p.Revision > 1 || p.Multiplier != p.DefaultMultiplier {
			reason += "，" + p.Reason
		}
		changed, err := changeEPTx(tx, EPChange{
			UserID: r.UserID, Kind: kind, Key: fmt.Sprintf("event:%s:%d:%s", p.TournamentID, p.Revision, r.UserID),
			Reference: p.TournamentID, Reason: reason, ActorID: actor.ID, AvailableDelta: r.Delta,
		})
		if err != nil {
			return err
		}
		if !changed {
			return Conflict("本场 EP 已处理，请刷新")
		}
		body := fmt.Sprintf("%+d EP，%s", r.Delta, reason)
		if utf8.RuneCountInString(body) > notificationBodyMax {
			// 长赛事名与原因同时出现时，保留完整说明，赛果明细仍可查流水。
			body = fmt.Sprintf("%+d EP，倍率 ×%g，%s。详情见 EP 流水。", r.Delta, p.Multiplier, p.Reason)
		}
		if err := svc.Notify(r.UserID, "ep_settled", title, body, "/store/ep"); err != nil {
			return err
		}
	}
	audit := fmt.Sprintf("第 %d 次确认，倍率 ×%g（默认 ×%g），%s", p.Revision, p.Multiplier, p.DefaultMultiplier, p.Reason)
	if len(p.Waived) > 0 {
		audit += fmt.Sprintf("，跳过 %d 项出场问题", len(p.Waived))
	}
	if len(p.RankOverrides) > 0 {
		audit += fmt.Sprintf("，手工补排名 %d 队", len(p.RankOverrides))
	}
	svc.RecordAudit(actor, "ep.settle", "tournament", p.TournamentID, audit)
	return nil
}

package service

import (
	"log"
	"math/rand"
	"slices"
	"sort"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 落点：跳伞 / 随机跳点 / 选点（2026-12-16 维护者定的，代替原来的跳点板）。规则引擎在 landing_draft.go。
//
// 时间线：报名截止时抽签（随机跳点这时就出结果，选点只抽顺序）→ 开赛前 LandingLead 分钟开始选点
// → 开赛前 landingFinishLead 还没选完的，剩下的随机分。
// 没有单独的定时器：每次有人看、有人选，以及后台任务每 30 秒扫一遍时，都把进度推到现在。

const (
	landingFinishLead     = 10 * time.Minute
	defaultLandingLead    = 60 // 分钟
	defaultLandingSeconds = 60
)

// 能选的开始时间（开赛前几分钟）和每队时限（秒）。
var (
	landingLeads   = []int{30, 60, 90, 120}
	landingSeconds = []int{30, 40, 60, 90}
)

// landingInput 是建赛和编辑时关于落点的几项；空的按默认。
type landingInput struct {
	Mode    string
	Maps    []string
	Order   string
	Lead    int
	Seconds int
}

// normalizeLanding 校验并补默认值（纯函数）。
func normalizeLanding(in landingInput) (landingInput, error) {
	if in.Mode == "" {
		in.Mode = model.LandingShip
	}
	if !slices.Contains([]string{model.LandingShip, model.LandingRandom, model.LandingDraft}, in.Mode) {
		return in, BadRequest("落点方式只能是跳伞、随机跳点或选点")
	}
	maps := make([]string, 0, len(in.Maps))
	for _, id := range in.Maps {
		if model.LandingMapByID(id) == nil {
			return in, BadRequest("没有这张地图的落点：%s", id)
		}
		if slices.Contains(maps, id) {
			return in, BadRequest("地图重复了")
		}
		maps = append(maps, id)
	}
	in.Maps = maps
	if in.Mode == model.LandingShip {
		in.Maps = []string{}
	} else if len(maps) == 0 {
		return in, BadRequest("请选择这场比赛打哪几张地图")
	}
	if in.Order == "" {
		in.Order = model.LandingOrderSnake
	}
	switch in.Order {
	case model.LandingOrderStraight, model.LandingOrderSnake, model.LandingOrderElo:
	case model.LandingOrderBalanced:
		if in.Mode == model.LandingDraft && len(in.Maps) != 3 {
			return in, BadRequest("三图均衡需要选择三张不同的地图")
		}
	default:
		return in, BadRequest("选点顺序只能是顺序、蛇形、三图均衡或按平均 ELO")
	}
	if in.Lead == 0 {
		in.Lead = defaultLandingLead
	}
	if in.Seconds == 0 {
		in.Seconds = defaultLandingSeconds
	}
	if !slices.Contains(landingLeads, in.Lead) || !slices.Contains(landingSeconds, in.Seconds) {
		return in, BadRequest("选点的开始时间或时限不对")
	}
	return in, nil
}

// landingOf 读赛事上的落点设置；以前建的赛事是空的，按跳伞算。
func landingOf(t *model.Tournament) landingInput {
	in, err := normalizeLanding(landingInput{Mode: t.LandingMode, Maps: t.LandingMaps, Order: t.LandingOrder, Lead: t.LandingLead, Seconds: t.LandingSeconds})
	if err != nil {
		return landingInput{Mode: model.LandingShip, Maps: []string{}, Order: model.LandingOrderSnake, Lead: defaultLandingLead, Seconds: defaultLandingSeconds}
	}
	return in
}

// landingPatch 把编辑里改到的几项合进现有设置，返回要写的列；没改到落点时返回 nil。
func landingPatch(t *model.Tournament, patch TournamentPatch, now time.Time) (map[string]any, error) {
	if patch.LandingMode == nil && patch.LandingMaps == nil && patch.LandingOrder == nil && patch.LandingLead == nil && patch.LandingSeconds == nil {
		return nil, nil
	}
	open := t.Status == model.TStatusDraft || (t.Status == model.TStatusRegistering && now.Before(effectiveRegistrationClose(t)))
	if !open {
		return nil, Conflict("报名已经截止，落点方式不能再改")
	}
	next := landingOf(t)
	if patch.LandingMode != nil {
		next.Mode = *patch.LandingMode
	}
	if patch.LandingMaps != nil {
		next.Maps = *patch.LandingMaps
	}
	if patch.LandingOrder != nil {
		next.Order = *patch.LandingOrder
	}
	if patch.LandingLead != nil {
		next.Lead = *patch.LandingLead
	}
	if patch.LandingSeconds != nil {
		next.Seconds = *patch.LandingSeconds
	}
	next, err := normalizeLanding(next)
	if err != nil {
		return nil, err
	}
	return map[string]any{"landing_mode": next.Mode, "landing_maps": model.StringList(next.Maps), "landing_order": next.Order,
		"landing_lead": next.Lead, "landing_seconds": next.Seconds}, nil
}

// LandingTeamView 是选点顺序里的一支队；Picks 是 地图编号 → 落点编号。
type LandingTeamView struct {
	TeamID  string `json:"teamId"`
	Name    string `json:"name"`
	Tag     string `json:"tag"`
	LogoURL string `json:"logoUrl"`
	Away    bool   `json:"away"`
	// Miss 是轮到没选的次数（轮空）；满 landingMissLimit 系统代选。
	Miss  int               `json:"miss"`
	Picks map[string]string `json:"picks"`
	// Random 里是网站分的那几张图。
	Random []string `json:"random"`
}

// LandingView 是 GET /api/tournaments/:id/landing 的响应。
type LandingView struct {
	Mode string `json:"mode"`
	// Phase：open 还在报名 / scheduled 顺序已抽、等开始 / picking 正在选 / done 已经定了；跳伞的是 ship。
	Phase    string             `json:"phase"`
	Maps     []model.LandingMap `json:"maps"`
	Order    string             `json:"order"`
	Seconds  int                `json:"seconds"`
	DrawAt   time.Time          `json:"drawAt"`  // 抽签的时间（报名截止）
	StartAt  time.Time          `json:"startAt"` // 选点开始的时间
	Now      time.Time          `json:"now"`     // 服务器时间，倒计时按它校准
	Teams    []LandingTeamView  `json:"teams"`
	Current  string             `json:"current"`
	Makeup   bool               `json:"makeup"`
	TurnEnds *time.Time         `json:"turnEnds"`
	Upcoming []string           `json:"upcoming"` // 接下来轮到的队，含补选
	Rounds   [][]string         `json:"rounds,omitempty"`
	MyTeamID string             `json:"myTeamId"`
	// CanPick：现在能替当前这支队选（它的队长，或管理员、主办人）；CanReturn：我是队长、我的队被标成离开。
	CanPick   bool `json:"canPick"`
	CanReturn bool `json:"canReturn"`
	CanManage bool `json:"canManage"`
	CanReset  bool `json:"canReset"`
	// RosterHidden 表示当前观看者只能查看自己的队伍或地图预览。
	RosterHidden bool `json:"rosterHidden"`
}

// landingBoard 是一次读取到的全部内容。
type landingBoard struct {
	tournament *model.Tournament
	setting    landingInput
	draft      *model.LandingProgress
	picks      []model.LandingPick
	teams      map[string]*model.Team
	confirmed  []string
	// prevCurrent / prevTurnAt 是本次读取「推进超时之前」的轮次归属（波 P16）：
	// 队长在倒计时边界提交时，POST 到达时轮次可能刚好被超时顺延或系统代选，
	// PickLanding 用这两值做宽限判定，不再把合法提交当成「还没轮到你们队」吞掉。
	prevCurrent string
	prevTurnAt  time.Time
}

func (b *landingBoard) startAt() time.Time {
	start := b.tournament.StartsAt.Add(-time.Duration(b.setting.Lead) * time.Minute)
	// 报名截止才有抽签结果，不能把还在报名的时间算作队长超时。
	if closeAt := effectiveRegistrationClose(b.tournament); closeAt.After(start) {
		return closeAt
	}
	return start
}

func (b *landingBoard) turn() time.Duration { return time.Duration(b.setting.Seconds) * time.Second }

func (b *landingBoard) picked(team, mapID string) bool {
	return slices.ContainsFunc(b.picks, func(p model.LandingPick) bool { return p.TeamID == team && p.Map == mapID })
}

func (b *landingBoard) pickedAll(team string) bool {
	return len(b.setting.Maps) > 0 && !slices.ContainsFunc(b.setting.Maps, func(id string) bool { return !b.picked(team, id) })
}

// 旧版进度和宽限提交都可能留下已选齐队伍的空轮。保留初始顺位及其他队的计时。
func (b *landingBoard) skipCompleted(st *model.LandingState, now time.Time) bool {
	if len(b.picks) == 0 {
		return false
	}
	complete := make(map[string]bool)
	for _, id := range st.Order {
		if b.pickedAll(id) {
			complete[id] = true
		}
	}
	if len(complete) == 0 {
		return false
	}
	changed := false
	for _, list := range []*[]string{&st.Queue, &st.Ready, &st.Away, &st.Owed} {
		before := len(*list)
		*list = slices.DeleteFunc(*list, func(id string) bool { return complete[id] })
		changed = changed || len(*list) != before
	}
	if complete[st.Current] {
		nextLandingTurn(st, now)
		changed = true
	}
	return changed
}

func (b *landingBoard) finishPick(st *model.LandingState, picker string, now time.Time) bool {
	if picker == st.Current {
		finishLandingTurn(st, now)
	} else {
		// 宽限提交不推进正在选的队，也不能再用同一次超时排队补选。
		recoverLandingMiss(st, picker)
		if !hasLandingMiss(st, picker) && !slices.Contains(st.Owed, picker) {
			st.Ready = slices.DeleteFunc(st.Ready, func(id string) bool { return id == picker })
			st.Away = slices.DeleteFunc(st.Away, func(id string) bool { return id == picker })
		}
	}
	b.skipCompleted(st, now)
	return st.Current != ""
}

// freeSpots 是这张图上还没人选的落点。
func (b *landingBoard) freeSpots(mapID string) []string {
	var free []string
	for _, spot := range model.LandingMapByID(mapID).Spots {
		if !slices.ContainsFunc(b.picks, func(p model.LandingPick) bool { return p.Map == mapID && p.Spot == spot.ID }) {
			free = append(free, spot.ID)
		}
	}
	return free
}

func (b *landingBoard) addPick(tx *gorm.DB, team, mapID, spot string, random bool, now time.Time) error {
	pick := model.LandingPick{ID: uuid.NewString(), TournamentID: b.tournament.ID, Map: mapID, TeamID: team, Spot: spot, Random: random, PickedAt: now}
	if err := tx.Create(&pick).Error; err != nil {
		return err
	}
	b.picks = append(b.picks, pick)
	return nil
}

// fillRandom 给还没有落点的队，从剩下的点里随机分。
func (b *landingBoard) fillRandom(tx *gorm.DB, now time.Time) error {
	teams := slices.Clone(b.confirmed)
	for _, mapID := range b.setting.Maps {
		rand.Shuffle(len(teams), func(i, j int) { teams[i], teams[j] = teams[j], teams[i] })
		free := b.freeSpots(mapID)
		rand.Shuffle(len(free), func(i, j int) { free[i], free[j] = free[j], free[i] })
		for _, team := range teams {
			if b.picked(team, mapID) {
				continue
			}
			if len(free) == 0 {
				return nil // 队伍比落点多：分完为止
			}
			if err := b.addPick(tx, team, mapID, free[0], true, now); err != nil {
				return err
			}
			free = free[1:]
		}
	}
	return nil
}

// autoAssign 系统替 team 选一个：它没选过的图里随机拿一个落点；只剩一个落点就是被动拿最后一个。
// 返回选了哪张图、哪个点。它没图可选了（都选过了）返回 false。
func (b *landingBoard) autoAssign(tx *gorm.DB, team string, now time.Time) (string, string, bool) {
	for _, mapID := range b.setting.Maps {
		if b.picked(team, mapID) {
			continue
		}
		free := b.freeSpots(mapID)
		if len(free) == 0 {
			continue
		}
		rand.Shuffle(len(free), func(i, j int) { free[i], free[j] = free[j], free[i] })
		if err := b.addPick(tx, team, mapID, free[0], true, now); err != nil {
			return "", "", false
		}
		return mapID, free[0], true
	}
	return "", "", false
}

// resolveAutoPicks 轮到就轮空满 landingMissLimit 次的队：不给窗口，系统直接代选，选完接着往下轮。
// 在 advanceLandingBoard 和 PickLanding 里调；纯函数引擎只管数轮空，落点在这里写。
func (s *Service) resolveAutoPicks(b *landingBoard, tx *gorm.DB, st *model.LandingState, now time.Time) {
	for st.Current != "" && !st.Makeup && st.Miss[st.Current] >= landingMissLimit {
		team := st.Current
		if mapID, spot, ok := b.autoAssign(tx, team, now); ok {
			s.notifyLandingAuto(b, team, mapID, spot)
		}
		b.finishPick(st, team, now)
	}
}

// notifyLandingAuto 告诉队长：轮到没选，轮空满三次了，系统替你们队选了。
func (s *Service) notifyLandingAuto(b *landingBoard, team, mapID, spot string) {
	t := b.teams[team]
	if t == nil || t.CaptainID == "" {
		return
	}
	mapName, spotName := mapID, spot
	if m := model.LandingMapByID(mapID); m != nil {
		mapName = m.Name
		for _, s := range m.Spots {
			if s.ID == spot {
				spotName = s.Name
			}
		}
	}
	s.notify(t.CaptainID, NotifyLanding, "系统替你们队选了落点",
		"轮到没选，轮空满三次了。"+mapName+" 自动选了「"+spotName+"」。",
		"/tournaments/"+b.tournament.ID+"#landing")
}

// withLanding 锁住这场比赛的落点，推进到现在，再执行 act（可以为空）。
func (s *Service) withLanding(identifier string, act func(tx *gorm.DB, b *landingBoard, now time.Time) error) (*landingBoard, error) {
	t, err := s.loadTournament(identifier)
	if err != nil {
		return nil, err
	}
	b := &landingBoard{tournament: t, setting: landingOf(t)}
	if b.setting.Mode == model.LandingShip {
		if act != nil {
			return nil, Conflict("这场比赛是跳伞，不用选点")
		}
		return b, nil
	}
	now := time.Now().UTC()
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", "landing:"+t.ID).Error; err != nil {
			return err
		}
		if b.confirmed, b.teams, err = s.confirmedLandingTeams(tx, t); err != nil {
			return err
		}
		if err := tx.Where("tournament_id = ?", t.ID).Order("picked_at, id").Find(&b.picks).Error; err != nil {
			return err
		}
		var draft model.LandingProgress
		if err := tx.Where("tournament_id = ?", t.ID).Limit(1).Find(&draft).Error; err != nil {
			return err
		}
		if draft.TournamentID != "" {
			b.draft = &draft
		}
		// 波 P16：记下推进前的轮次归属，PickLanding 的宽限判定要用。
		if b.draft != nil && b.draft.State == nil {
			return Conflict("选点进度不完整，请先由赛管核对")
		}
		if b.draft != nil {
			b.prevCurrent = b.draft.State.Current
			b.prevTurnAt = b.draft.State.TurnAt
		}
		if err := s.advanceLandingBoard(tx, b, now, b.startAt()); err != nil {
			return err
		}
		if act != nil {
			if err := act(tx, b, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, ErrFromDB(err, "读取落点失败")
	}
	return b, nil
}

// advanceLandingBoard 到点抽签、到点开始、超时跳过、收尾随机分，都在这里。
func (s *Service) advanceLandingBoard(tx *gorm.DB, b *landingBoard, now, firstTurn time.Time) error {
	t := b.tournament
	live := t.Status == model.TStatusRegistering || t.Status == model.TStatusCheckin
	if !live || now.Before(effectiveRegistrationClose(t)) || len(b.confirmed) == 0 {
		return nil // 还在报名，或者比赛已经开始、结束：不再变
	}
	if b.draft == nil {
		order, err := s.drawLandingOrder(tx, b)
		if err != nil {
			return err
		}
		b.draft = &model.LandingProgress{TournamentID: t.ID, CreatedAt: now,
			State: newLandingState(order, len(b.setting.Maps), b.setting.Order)}
		if b.setting.Mode == model.LandingRandom {
			// 波 P32：随机跳点 = 游戏自己随机。网站不再抽签分点、不发
			// 「落点抽好」通知——报名截止只落一行进度记录。
			b.draft.FinishedAt = &now
		}
		if err := tx.Create(b.draft).Error; err != nil {
			return err
		}
		if b.setting.Mode != model.LandingRandom {
			s.notifyLandingDrawn(b)
		}
	}
	st := b.draft.State
	dirty := syncLandingTeams(st, b.confirmed, len(b.setting.Maps), now)
	if dirty {
		if b.setting.Mode == model.LandingDraft && b.draft.StartedAt == nil && b.draft.FinishedAt == nil && len(b.picks) == 0 {
			// 开选前发生递补，保留首轮相对次序，仅对新名单重算后续轮次。
			st = newLandingState(st.Order, len(b.setting.Maps), b.setting.Order)
			b.draft.State = st
		}
		// 退赛的队把点让出来
		if err := tx.Where("tournament_id = ? AND team_id NOT IN ?", t.ID, b.confirmed).Delete(&model.LandingPick{}).Error; err != nil {
			return err
		}
		b.picks = slices.DeleteFunc(b.picks, func(p model.LandingPick) bool { return !slices.Contains(b.confirmed, p.TeamID) })
	}
	if b.draft.FinishedAt == nil && b.setting.Mode == model.LandingDraft {
		if b.draft.StartedAt == nil && !now.Before(firstTurn) {
			b.draft.StartedAt, dirty = &firstTurn, true
			nextLandingTurn(st, firstTurn)
		}
		if b.draft.StartedAt != nil {
			dirty = b.skipCompleted(st, now) || dirty
			before := st.TurnAt
			open := advanceLanding(st, now, b.turn())
			s.resolveAutoPicks(b, tx, st, now) // 轮到就轮空满三次的：系统代选
			if st.Current == "" {
				open = false
			}
			dirty = dirty || !st.TurnAt.Equal(before) || !open
			if !open || !now.Before(t.StartsAt.Add(-landingFinishLead)) {
				b.draft.FinishedAt, dirty = &now, true
				st.Current, st.Queue, st.Ready = "", nil, nil
			}
		}
	}
	if b.draft.FinishedAt != nil && b.setting.Mode == model.LandingDraft {
		if err := b.fillRandom(tx, now); err != nil { // 没来的、后来补进来的
			return err
		}
	}
	if dirty {
		return tx.Save(b.draft).Error
	}
	return nil
}

// drawLandingOrder 抽顺序：随机，或者按上场名单的平均 ELO 从高到低。
func (s *Service) drawLandingOrder(tx *gorm.DB, b *landingBoard) ([]string, error) {
	order := slices.Clone(b.confirmed)
	rand.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	if b.setting.Order != model.LandingOrderElo {
		return order, nil
	}
	var regs []model.Registration
	if err := tx.Where("tournament_id = ? AND status = ?", b.tournament.ID, model.RegConfirmed).Find(&regs).Error; err != nil {
		return nil, err
	}
	average := map[string]float64{}
	for _, reg := range regs {
		var ids []string
		for _, entry := range reg.Roster {
			if entry.UserID != "" {
				ids = append(ids, entry.UserID)
			}
		}
		var users []model.User
		if len(ids) > 0 {
			if err := tx.Select("id, elo_rating, elo_games").Where("id IN ?", ids).Find(&users).Error; err != nil {
				return nil, err
			}
		}
		average[reg.TeamID] = averageElo(users)
	}
	sort.SliceStable(order, func(i, j int) bool { return average[order[i]] > average[order[j]] }) // 同分的按抽签先后
	return order, nil
}

// LandingRegistrations 让队长选点页和裁判控房使用同一份已审核正选名单。
func LandingRegistrations(tx *gorm.DB, t *model.Tournament) *gorm.DB {
	allowed := []string{model.RegReviewApproved}
	if !t.ReviewRequired {
		allowed = append(allowed, "")
	}
	return tx.Where("tournament_id = ? AND status = ? AND slot = ? AND review_status IN ?", t.ID, model.RegConfirmed, model.RegSlotMain, allowed)
}

// confirmedLandingTeams 读已确认报名的战队，按报名先后。
func (s *Service) confirmedLandingTeams(tx *gorm.DB, t *model.Tournament) ([]string, map[string]*model.Team, error) {
	var regs []model.Registration
	if err := LandingRegistrations(tx, t).Preload("Team").
		Order("created_at, id").Find(&regs).Error; err != nil {
		return nil, nil, err
	}
	ids := make([]string, 0, len(regs))
	teams := make(map[string]*model.Team, len(regs))
	for i := range regs {
		if regs[i].Team != nil {
			ids = append(ids, regs[i].TeamID)
			teams[regs[i].TeamID] = regs[i].Team
		}
	}
	return ids, teams, nil
}

// notifyLandingDrawn 抽签后告诉每支队的队长。
func (s *Service) notifyLandingDrawn(b *landingBoard) {
	title, body := "落点已经抽好", "「"+b.tournament.Title+"」的落点已经抽好，去赛事页看你们队跳哪里。"
	if b.setting.Mode == model.LandingDraft {
		start := b.startAt().In(time.FixedZone("CST", 8*3600)).Format("1 月 2 日 15:04")
		title, body = "选点顺序已确定", "「"+b.tournament.Title+"」"+start+"（北京时间）开始选点，到时请队长在赛事页上等着选。"
	}
	for _, team := range b.teams {
		s.notify(team.CaptainID, NotifyLanding, title, body, "/tournaments/"+b.tournament.ID+"#landing")
	}
}

// Landing 返回一场比赛的落点。
func (s *Service) Landing(identifier string, viewer *model.User) (*LandingView, error) {
	b, err := s.withLanding(identifier, nil)
	if err != nil {
		return nil, err
	}
	return s.landingView(b, viewer)
}

// PickLanding 替正在选的队选一个落点：它的队长，或管理员、主办人代选。
func (s *Service) PickLanding(user *model.User, identifier, mapID, spot string) (*LandingView, error) {
	return s.PickLandingTurn(user, identifier, mapID, spot, "", nil)
}

func (b *landingBoard) checkTurn(st *model.LandingState, expectedTeam string, turnEnds *time.Time) error {
	if expectedTeam == "" && turnEnds == nil {
		return nil
	}
	if expectedTeam != st.Current || turnEnds == nil || !turnEnds.Equal(st.TurnAt.Add(b.turn())) {
		return Conflict("当前选点队伍或轮次已变化，请核对后重新选择")
	}
	return nil
}

// 超时宽限只能让刚被推走的队长提交一次自己的选择。普通成员和退赛队不能使用。
func (b *landingBoard) lateCaptain(st *model.LandingState, userID, mapID string, now time.Time) string {
	grace := b.turn() + 15*time.Second
	for _, id := range []string{b.prevCurrent, st.ExpiredTeam} {
		team := b.teams[id]
		if id == "" || id == st.Current || team == nil || team.CaptainID != userID || !hasLandingMiss(st, id) || b.picked(id, mapID) {
			continue
		}
		justHere := id == b.prevCurrent && !b.prevTurnAt.IsZero() && now.Sub(b.prevTurnAt) <= grace
		justThere := id == st.ExpiredTeam && !st.ExpiredAt.IsZero() && now.Sub(st.ExpiredAt) <= grace
		if justHere || justThere {
			return id
		}
	}
	return ""
}

// PickLandingTurn 可选地核对页面看到的轮次，避免代选时网络延迟导致给下一支队落点。
func (s *Service) PickLandingTurn(user *model.User, identifier, mapID, spot, expectedTeam string, turnEnds *time.Time) (*LandingView, error) {
	if user == nil {
		return nil, Unauthorized("请先登录")
	}
	b, err := s.withLanding(identifier, func(tx *gorm.DB, b *landingBoard, now time.Time) error {
		st, err := b.picking()
		if err != nil {
			return err
		}
		if err := b.checkTurn(st, expectedTeam, turnEnds); err != nil {
			return err
		}
		// 波 P16：谁在选。正常是 st.Current 那支的队长（或主办 / 管理员代选）；
		// 如果这次请求的超时推进把轮次刚推走，而请求方正是被推走那支、它还没选
		// 这张图、超时不超过一个轮次时限加 15 秒宽限，就认它——边界提交不再被吞。
		picker := st.Current
		current := b.teams[st.Current]
		if current == nil {
			return Conflict("当前队伍已不在正选名单，请刷新后核对")
		}
		if current.CaptainID != user.ID && AuthorizeTournamentManage(user, b.tournament) != nil {
			picker = b.lateCaptain(st, user.ID, mapID, now)
			if picker == "" {
				return Forbidden("还没轮到你们队，或者你不是队长")
			}
		}
		if picker == "" {
			return Conflict("选点已经结束")
		}
		if !slices.Contains(b.setting.Maps, mapID) || !model.LandingMapByID(mapID).HasSpot(spot) {
			return BadRequest("没有这个落点")
		}
		if b.picked(picker, mapID) {
			return Conflict("这张图已经选过了，请换一张图")
		}
		if !slices.Contains(b.freeSpots(mapID), spot) {
			return Conflict("这个落点刚被别的队选走了，请换一个")
		}
		if err := b.addPick(tx, picker, mapID, spot, false, now); err != nil {
			return err
		}
		if b.finishPick(st, picker, now) {
			s.resolveAutoPicks(b, tx, st, now)
		}
		if st.Current == "" {
			b.draft.FinishedAt = &now
			if err := b.fillRandom(tx, now); err != nil {
				return err
			}
		}
		return tx.Save(b.draft).Error
	})
	if err != nil {
		return nil, err
	}
	return s.publishLanding(b, user)
}

// publishLanding 渲染视图并广播（波 P16）：选点 / 回来 / 重抽之后各客户端的板子
// 立刻换新轮次，不再等 2 秒轮询——旧板子上连点会撞「还没轮到你们队」。
func (s *Service) publishLanding(b *landingBoard, viewer *model.User) (*LandingView, error) {
	view, err := s.landingView(b, viewer)
	if err != nil {
		return nil, err
	}
	// 赛事频道也有匿名观众。只通知页面重新按身份读取，不缓存可能已撤回的名单。
	s.publish(b.tournament.ID, "landing", struct{}{})
	return view, nil
}

// 匿名视图不含个人身份和操作权限。未公布时仅保留各张地图的预览信息。
func (v *LandingView) public() *LandingView {
	out := *v
	out.MyTeamID = ""
	out.CanPick, out.CanManage, out.CanReturn, out.CanReset = false, false, false, false
	if v.RosterHidden {
		out.Current, out.Makeup, out.TurnEnds = "", false, nil
		out.Teams, out.Upcoming, out.Rounds = []LandingTeamView{}, []string{}, nil
		out.Maps = slices.Clone(v.Maps)
		for i := range out.Maps {
			out.Maps[i].Spots = []model.LandingSpot{}
		}
	}
	return &out
}

// 限制展示不改变抽签结果、实际队列或共享地图模板。队长选点时只获得空闲点和本队已选点。
func (b *landingBoard) visibleLanding(v *LandingView) *LandingView {
	if !v.RosterHidden {
		return v
	}
	out := v.public()
	if v.MyTeamID == "" {
		return out
	}
	i := slices.IndexFunc(v.Teams, func(team LandingTeamView) bool { return team.TeamID == v.MyTeamID })
	if i < 0 {
		return out
	}
	mine := v.Teams[i]
	out.Teams = []LandingTeamView{mine}
	out.MyTeamID, out.CanReturn = mine.TeamID, v.CanReturn
	if v.Current == mine.TeamID {
		out.Current, out.Makeup, out.TurnEnds, out.CanPick = v.Current, v.Makeup, v.TurnEnds, v.CanPick
	}
	// 只保留自己在各轮和实时队列中的位置，其他顺位不携带身份。
	positions := func(ids []string) []string {
		row := make([]string, len(ids))
		for j, id := range ids {
			if id == mine.TeamID {
				row[j] = id
			}
		}
		return row
	}
	out.Upcoming = positions(v.Upcoming)
	for _, row := range v.Rounds {
		out.Rounds = append(out.Rounds, positions(row))
	}
	if len(v.Rounds) == 0 && b.draft != nil {
		out.Rounds = [][]string{positions(b.draft.State.Order)}
	}
	for j, m := range v.Maps {
		own := mine.Picks[m.ID]
		var free []string
		if out.CanPick && own == "" {
			free = b.freeSpots(m.ID)
		}
		for _, spot := range m.Spots {
			if spot.ID == own || slices.Contains(free, spot.ID) {
				out.Maps[j].Spots = append(out.Maps[j].Spots, spot)
			}
		}
	}
	return out
}

// ReturnLanding 让被标成离开的队回来，等正在选的队选完就补选。
func (s *Service) ReturnLanding(user *model.User, identifier string) (*LandingView, error) {
	if user == nil {
		return nil, Unauthorized("请先登录")
	}
	b, err := s.withLanding(identifier, func(tx *gorm.DB, b *landingBoard, _ time.Time) error {
		st, err := b.picking()
		if err != nil {
			return err
		}
		for _, team := range b.teams {
			if team.CaptainID == user.ID && !b.pickedAll(team.ID) && returnLandingTeam(st, team.ID) {
				return tx.Save(b.draft).Error
			}
		}
		return Conflict("你们队当前没有可补选的轮次")
	})
	if err != nil {
		return nil, err
	}
	return s.publishLanding(b, user)
}

// ResetLanding 清空重来：重新抽签；选点的话已经到点就马上重新开始。
func (s *Service) ResetLanding(user *model.User, identifier string) (*LandingView, error) {
	t, err := s.loadTournament(identifier)
	if err != nil {
		return nil, err
	}
	if err := AuthorizeTournamentManage(user, t); err != nil {
		return nil, err
	}
	b, err := s.withLanding(t.ID, func(tx *gorm.DB, b *landingBoard, now time.Time) error {
		firstTurn, err := b.redrawStart(now)
		if err != nil {
			return err
		}
		if err := tx.Where("tournament_id = ?", t.ID).Delete(&model.LandingPick{}).Error; err != nil {
			return err
		}
		if err := tx.Where("tournament_id = ?", t.ID).Delete(&model.LandingProgress{}).Error; err != nil {
			return err
		}
		b.picks, b.draft = nil, nil
		if err := s.advanceLandingBoard(tx, b, now, firstTurn); err != nil {
			return err
		}
		if b.draft == nil {
			return Conflict("无法重新抽签，已保留原有选点")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.RecordAudit(user, "tournament.landing_reset", "tournament", t.ID, "重新抽落点："+t.Title)
	return s.publishLanding(b, user)
}

// 重抽始终以真实操作时间判断是否已截止报名。只重置首轮计时，不伪造抽签时间。
func (b *landingBoard) redrawStart(now time.Time) (time.Time, error) {
	t := b.tournament
	if b.draft == nil || now.Before(effectiveRegistrationClose(t)) {
		return time.Time{}, Conflict("还没抽签，报名截止后才会抽")
	}
	if t.Status != model.TStatusRegistering && t.Status != model.TStatusCheckin {
		return time.Time{}, Conflict("比赛已经开始，落点不能再改")
	}
	if len(b.confirmed) == 0 {
		return time.Time{}, Conflict("暂无正选队伍，不能重新抽签")
	}
	if b.setting.Mode == model.LandingDraft && !now.Before(t.StartsAt.Add(-landingFinishLead)) {
		return time.Time{}, Conflict("已到选点截止时间，不能重新抽签")
	}
	if b.draft.StartedAt != nil || !now.Before(b.startAt()) {
		return now, nil
	}
	return b.startAt(), nil
}

// picking 返回进行中的选点；没开始、已经结束都拦下。
func (b *landingBoard) picking() (*model.LandingState, error) {
	if b.tournament.Status != model.TStatusRegistering && b.tournament.Status != model.TStatusCheckin {
		return nil, Conflict("当前赛事状态不允许修改选点")
	}
	if b.setting.Mode != model.LandingDraft {
		return nil, Conflict("这场比赛不用选点")
	}
	if b.draft == nil || b.draft.StartedAt == nil {
		return nil, Conflict("选点还没开始")
	}
	if b.draft.FinishedAt != nil || b.draft.State == nil || b.draft.State.Current == "" {
		return nil, Conflict("选点已经结束")
	}
	return b.draft.State, nil
}

func (s *Service) landingView(b *landingBoard, viewer *model.User) (*LandingView, error) {
	var mine []string
	if viewer != nil && b.setting.Mode != model.LandingShip {
		var err error
		mine, err = s.userTeamIDs(viewer.ID)
		if err != nil {
			return nil, err
		}
	}
	return b.viewFor(viewer, mine), nil
}

func (b *landingBoard) viewFor(viewer *model.User, mine []string) *LandingView {
	t := b.tournament
	view := &LandingView{Mode: b.setting.Mode, Phase: "ship", Maps: []model.LandingMap{}, Order: b.setting.Order, Seconds: b.setting.Seconds,
		DrawAt: effectiveRegistrationClose(t), StartAt: b.startAt(), Now: time.Now().UTC(), Teams: []LandingTeamView{}, Upcoming: []string{}}
	if b.setting.Mode == model.LandingShip {
		// 跳伞期没有选点板，但地图面板不能对着空 maps 硬渲染：把模板全图
		// 塞进 view 当预览，前端 MapStage 拿得到 spots，跳点图露脸不断链。
		for _, preview := range model.LandingMaps {
			view.Maps = append(view.Maps, preview)
		}
		return view
	}
	for _, id := range b.setting.Maps {
		view.Maps = append(view.Maps, *model.LandingMapByID(id))
	}
	view.CanManage = viewer != nil && AuthorizeTournamentManage(viewer, t) == nil
	view.RosterHidden = t.RosterPublishedAt == nil && !view.CanManage
	if view.CanManage && b.setting.Mode == model.LandingDraft {
		_, err := b.redrawStart(view.Now)
		view.CanReset = err == nil
	}
	for _, id := range mine {
		if b.teams[id] != nil {
			view.MyTeamID = id
		}
	}
	view.Phase = "open"
	if b.draft == nil {
		return b.visibleLanding(view)
	}
	st := b.draft.State
	if b.setting.Mode == model.LandingDraft {
		view.Rounds = st.Rounds
		if len(st.Rounds) == 0 && b.draft.StartedAt == nil && len(st.Order) > 0 && len(st.Queue) == len(st.Order)*len(b.setting.Maps) {
			// 老版本已抽签的赛事沿用实际排队结果，不重新抽签或回写。
			for row := range slices.Chunk(st.Queue, len(st.Order)) {
				view.Rounds = append(view.Rounds, row)
			}
		}
	}
	switch {
	case b.draft.FinishedAt != nil:
		view.Phase = "done"
	case b.draft.StartedAt != nil:
		view.Phase = "picking"
		ends := st.TurnAt.Add(b.turn())
		view.Current, view.Makeup, view.TurnEnds = st.Current, st.Makeup, &ends
		for _, id := range append(slices.Clone(st.Ready), st.Queue...) {
			if !slices.Contains(st.Away, id) {
				view.Upcoming = append(view.Upcoming, id)
			}
		}
		if viewer != nil && (t.Status == model.TStatusRegistering || t.Status == model.TStatusCheckin) {
			current := b.teams[st.Current]
			if current != nil && current.CaptainID == viewer.ID {
				view.MyTeamID = st.Current
			}
			view.CanPick = current != nil && (view.CanManage || current.CaptainID == viewer.ID)
			my := b.teams[view.MyTeamID]
			view.CanReturn = my != nil && my.CaptainID == viewer.ID && !b.pickedAll(my.ID) && canReturnLandingTeam(st, my.ID)
		}
	default:
		view.Phase = "scheduled"
	}
	for _, id := range st.Order {
		team := b.teams[id]
		if team == nil {
			continue
		}
		row := LandingTeamView{TeamID: id, Name: team.Name, Tag: team.Tag, LogoURL: team.LogoURL, Picks: map[string]string{}, Random: []string{},
			Away: view.Phase == "picking" && slices.Contains(st.Away, id), Miss: st.Miss[id]}
		for _, mapID := range b.setting.Maps { // 按打图的顺序，每次返回都一样
			for _, pick := range b.picks {
				if pick.TeamID == id && pick.Map == mapID {
					row.Picks[mapID] = pick.Spot
					if pick.Random {
						row.Random = append(row.Random, mapID)
					}
				}
			}
		}
		view.Teams = append(view.Teams, row)
	}
	return b.visibleLanding(view)
}

// tickLanding 由后台任务调用：没人打开页面时也按时抽签、推进选点。
func (s *Service) tickLanding(t *model.Tournament) {
	if landingOf(t).Mode == model.LandingShip {
		return
	}
	if _, err := s.withLanding(t.ID, nil); err != nil {
		log.Printf("jobs: landing %s: %v", t.ID, err)
	}
}

// deleteLanding 删掉赛事的落点（删赛事时用）。
func deleteLanding(tx *gorm.DB, tournamentID string) error {
	if err := tx.Where("tournament_id = ?", tournamentID).Delete(&model.LandingPick{}).Error; err != nil {
		return err
	}
	return tx.Where("tournament_id = ?", tournamentID).Delete(&model.LandingProgress{}).Error
}

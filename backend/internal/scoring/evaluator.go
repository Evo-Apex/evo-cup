package scoring

import (
	"errors"
	"math"
	"strconv"
)

// ELO 结算模型 EVO-CUP-R4-STANDARD-W1（2026-12-28 起网站只用这一套）。
//
// 规则见 EVO_CUP_R4_W1/evocup_r4.py 与《网站标准版接入说明》，这里逐步照搬：
//
//	S      名次分：逐局 s =（有效队数 − 名次）÷（有效队数 − 1）再取人均
//	ep/et  期望分：本人（本队均分）对其余各队均分，尺度 400
//	P      表现分：六项数据的全场分位与逐局同队差值分位加权，再加保护后 KP
//	ΔR     = step × [0.6×(P − ep) + 0.4×(S − et)]，step = min(K×局数, 700)
//	零和   按步长比例校正全场合计为 0
//
// 与 v6.0.1 的差别：八列（含净伤害、承伤）变六列加 KP；0.58/0.42 变 0.6/0.4；
// 名次项的期望从「本队期望」改成「逐局 s 的人均」；系数 W 恒为 1（赛型只留档）。
// 所有系数都进 EloParams，后台 ELO 页「参数」子页可改，默认就是 R4 标准值。
const (
	// EloInitRating 是新选手的起始分。
	EloInitRating = 2400.0
	// EloScale 是量表：差 400 分 = 10:1 期望。
	EloScale = 400.0
	// EloFullLobby 是满员大厅的队伍数，没有逐局数据时名次分按它折算。
	EloFullLobby = 20

	eloPrecision = 2
)

// EloParams 是 R4 引擎的全部可调系数。零值字段按默认值补。
type EloParams struct {
	// Shares 七项权重（百分数）：击杀、伤害、击倒、助攻、复活、生存、KP。
	Shares [7]float64 `json:"shares"`
	// GlobalShare 是全场分位的权重，剩下的是逐局同队差值分位的权重。
	GlobalShare float64 `json:"globalShare"`
	// IndShare 是个人项权重，剩下的是名次项权重。
	IndShare float64 `json:"indShare"`
	// KpProtect 是 KP 保护分母：n/(n + KpProtect)，n 是本人出场局的队伍击杀合计。
	KpProtect float64 `json:"kpProtect"`
	KNew      float64 `json:"kNew"`
	KMid      float64 `json:"kMid"`
	KTop      float64 `json:"kTop"`
	NewGames  int     `json:"newGames"`
	TopRating float64 `json:"topRating"`
	StepCap   float64 `json:"stepCap"`
	Scale     float64 `json:"scale"`
	InitRating float64 `json:"initRating"`
	// —— 波 P129.8 · EVO Elo v7.0 动态保底 ——
	// Engine 选结算引擎："r4" 是旧网站标准版，"v7" 或空是动态保底版（默认）。
	Engine string `json:"engine"`
	// Shares8 是八列权重（百分数）：击杀 / KP / 净伤害 / 伤害 / 助攻 / 击倒 / 存活 / 救助。
	Shares8 [8]float64 `json:"shares8"`
	// PRelative 是每列「队内对比」占的比例（v6.0.1 的 0.40）。
	PRelative float64 `json:"pRelative"`
	// Lam 是表现部分权重；名次部分权重 = 1 − Lam（v6.0.1 的 0.42）。
	Lam float64 `json:"lam"`
	// FloorTop 是拿保底的队伍数（赛前序位 r ≤ FloorTop）。
	FloorTop int `json:"floorTop"`
	// FloorSlack 是最终序位的放宽量：final_rank ≤ r + FloorSlack 才有底线。
	FloorSlack int `json:"floorSlack"`
}

// DefaultEloParams 是 R4 标准 W1 的默认系数。
func DefaultEloParams() EloParams {
	return EloParams{
		Shares:      [7]float64{20, 20, 12, 18, 6, 8, 16},
		GlobalShare: 0.6,
		IndShare:    0.6,
		KpProtect:   5,
		KNew:        40,
		KMid:        20,
		KTop:        10,
		NewGames:    30,
		TopRating:   2400,
		StepCap:     700,
		Scale:       400,
		InitRating:  2400,
		// v7.0 动态保底：离线包 EVO_Elo_v7.0 的校准值。
		Engine:      "v7",
		Shares8:     [8]float64{24, 18, 22, 12, 8, 6, 8, 2},
		PRelative:   0.40,
		Lam:         0.42,
		FloorTop:    5,
		FloorSlack:  4,
	}
}

// normalized 把零值与残缺字段补成默认值，避免设置表缺行时引擎拿到全 0。
func (p EloParams) normalized() EloParams {
	def := DefaultEloParams()
	if len(p.Shares) != 7 || p.Shares[0] == 0 {
		p.Shares = def.Shares
	}
	if p.GlobalShare <= 0 || p.GlobalShare > 1 {
		p.GlobalShare = def.GlobalShare
	}
	if p.IndShare <= 0 || p.IndShare > 1 {
		p.IndShare = def.IndShare
	}
	if p.KpProtect <= 0 {
		p.KpProtect = def.KpProtect
	}
	if p.KNew <= 0 {
		p.KNew = def.KNew
	}
	if p.KMid <= 0 {
		p.KMid = def.KMid
	}
	if p.KTop <= 0 {
		p.KTop = def.KTop
	}
	if p.NewGames <= 0 {
		p.NewGames = def.NewGames
	}
	if p.TopRating <= 0 {
		p.TopRating = def.TopRating
	}
	if p.StepCap <= 0 {
		p.StepCap = def.StepCap
	}
	if p.Scale <= 0 {
		p.Scale = def.Scale
	}
	if p.InitRating <= 0 {
		p.InitRating = def.InitRating
	}
	if p.Shares8[0] == 0 {
		p.Shares8 = def.Shares8
	}
	if p.PRelative <= 0 || p.PRelative > 1 {
		p.PRelative = def.PRelative
	}
	if p.Lam <= 0 || p.Lam >= 1 {
		p.Lam = def.Lam
	}
	if p.FloorTop <= 0 {
		p.FloorTop = def.FloorTop
	}
	if p.FloorSlack < 0 {
		p.FloorSlack = def.FloorSlack
	}
	if p.Engine != "r4" {
		p.Engine = "v7"
	}
	return p
}

// LobbyPlayer 是一名选手在一场比赛里的数据（每局平均）和赛前状态。
type LobbyPlayer struct {
	Team    string
	Rating  float64
	Games   int  // 赛前累计局数
	EverTop bool // 赛前是否到过 2400
	// AvgPlace 是他上场那几局的队伍平均名次，LobbyGames 是上了几局。
	AvgPlace   float64
	LobbyGames int

	Kills, Damage, Assists, Knocks, Survival, Revives float64
	// Participation 击杀参与率、DamageDiff 净伤害、DmgTaken 承受伤害：没有数据时为 nil，按中间值算。
	// DamageDiff / DmgTaken 只留数据面：R4 的六列里没有净伤害。
	Participation *float64
	DamageDiff    *float64
	DmgTaken      *float64
	// GameDiffs 是六项数据的逐局差值均值（本人 − 当局同队均值），GameDiffCount 是有几局数据。
	GameDiffs     [6]float64
	GameDiffCount [6]int
	// KPProtectN 是 KP 保护的 n：本人出场局的队伍击杀合计。
	KPProtectN float64
	// SHAS / S 是逐局名次分的人均值；没有逐局数据时 SHAS 为 false，按 AvgPlace 折算。
	SHAS bool
	S    float64
	// FinalRank 是队伍最终序位（Match.Teams 按名次排的索引+1）、TotalGames 是全场局数：
	// v7.0 保底层要的两样。
	FinalRank  int
	TotalGames int
}

// LobbyResult 是一名选手的结算结果；Delta 保留两位小数。
type LobbyResult struct {
	Placement, Expected, Performance, K, Delta float64
	// Floor / Supplement / Cost 是 v7.0 保底层明细；R4 路径恒为 0。
	Floor      float64
	Supplement float64
	Cost       float64
}

func optional(v *float64) (float64, bool) {
	if v == nil {
		return 0, false
	}
	return *v, true
}

// Expected 返回 A 对 B 的期望胜率（默认尺度 400）。
func Expected(ratingA, ratingB float64) float64 {
	return expectedWith(EloScale, ratingA, ratingB)
}

func expectedWith(scale, ratingA, ratingB float64) float64 {
	return 1.0 / (1.0 + math.Pow(10.0, (ratingB-ratingA)/scale))
}

// RateLobby 结算一场比赛，返回值和 players 一一对应。stageWeight 是系数 W（R4 恒为 1）。
func RateLobby(players []LobbyPlayer, nTeams int, stageWeight float64, params EloParams) ([]LobbyResult, error) {
	if nTeams < 2 {
		return nil, errors.New("至少要有 2 支队伍")
	}
	params = params.normalized()
	order := make([]string, 0, EloFullLobby)
	members := map[string][]int{}
	for i := range players {
		team := players[i].Team
		if _, ok := members[team]; !ok {
			order = append(order, team)
		}
		members[team] = append(members[team], i)
	}
	if len(order) < 2 {
		return nil, errors.New("至少要有 2 支队伍")
	}
	teamMeans, oppAvg := lobbyTeamMeans(players, order, members)
	performance := lobbyPerformance(players, order, members, params)

	out := make([]LobbyResult, len(players))
	steps := make([]float64, len(players))
	deltas := make([]float64, len(players))
	for i := range players {
		p := &players[i]
		games := math.Max(float64(p.LobbyGames), 1)
		k := math.Min(lobbyK(p, params), params.StepCap/games)
		s := lobbyPlacement(p.AvgPlace, nTeams)
		if p.SHAS {
			s = p.S
		}
		team := p.Team
		ep := expectedWith(params.Scale, p.Rating, oppAvg[team])
		et := expectedWith(params.Scale, teamMeans[team], oppAvg[team])
		steps[i] = k * games * stageWeight
		deltas[i] = float64(steps[i]*params.IndShare*(performance[i]-ep)) +
			float64(steps[i]*(1.0-params.IndShare)*(s-et))
		out[i] = LobbyResult{Placement: s, Expected: et, Performance: performance[i], K: k}
	}
	total, residual := pySum(steps), pySum(deltas)
	for i := range out {
		out[i].Delta = RoundElo(deltas[i] - float64(steps[i]/total*residual))
	}
	return out, nil
}

// RoundElo 取两位小数，和 Python 的 round(x, 2) 完全一致（按二进制真值四舍六入五成双）。
func RoundElo(v float64) float64 {
	rounded, err := strconv.ParseFloat(strconv.FormatFloat(v, 'f', eloPrecision, 64), 64)
	if err != nil {
		return v
	}
	return rounded + 0 // -0 变成 0
}

func lobbyPlacement(avgPlace float64, nTeams int) float64 {
	s := (float64(nTeams) - avgPlace) / float64(nTeams-1)
	return math.Max(0, math.Min(1, s))
}

func lobbyK(p *LobbyPlayer, params EloParams) float64 {
	switch {
	case p.Games < params.NewGames:
		return params.KNew
	case p.EverTop || p.Rating >= params.TopRating:
		return params.KTop
	default:
		return params.KMid
	}
}

// lobbyTeamMeans 每队均分与「其余各队均分的平均」。
func lobbyTeamMeans(players []LobbyPlayer, order []string, members map[string][]int) (map[string]float64, map[string]float64) {
	means := make(map[string]float64, len(order))
	for _, team := range order {
		ratings := make([]float64, 0, len(members[team]))
		for _, at := range members[team] {
			ratings = append(ratings, players[at].Rating)
		}
		means[team] = pySum(ratings) / float64(len(ratings))
	}
	opp := make(map[string]float64, len(order))
	for _, team := range order {
		others := make([]float64, 0, len(order)-1)
		for _, other := range order {
			if other != team {
				others = append(others, means[other])
			}
		}
		opp[team] = pySum(others) / float64(len(others))
	}
	return means, opp
}

// lobbyPerformance 算每人的表现分 P：六列各自「全场分位 × globalShare + 差值分位 × 其余」，
// 第七项是保护后 KP 分位。权重百分数除以 100。
func lobbyPerformance(players []LobbyPlayer, order []string, members map[string][]int, params EloParams) []float64 {
	rows := append([]LobbyPlayer(nil), players...)
	fillParticipation(rows, order, members)

	fields := [6][]float64{
		fieldValues(rows, func(p *LobbyPlayer) float64 { return p.Kills }),
		fieldValues(rows, func(p *LobbyPlayer) float64 { return p.Damage }),
		fieldValues(rows, func(p *LobbyPlayer) float64 { return p.Knocks }),
		fieldValues(rows, func(p *LobbyPlayer) float64 { return p.Assists }),
		fieldValues(rows, func(p *LobbyPlayer) float64 { return p.Revives }),
		fieldValues(rows, func(p *LobbyPlayer) float64 { return p.Survival }),
	}
	scores := make([][]float64, 6)
	for f := range fields {
		known := make([]bool, len(rows))
		for i := range rows {
			known[i] = rows[i].GameDiffCount[f] > 0
		}
		global := columnPercentile(fields[f], allKnown(len(rows)))
		blend := global
		if anyTrue(known) {
			diff := make([]float64, len(rows))
			for i := range rows {
				diff[i] = rows[i].GameDiffs[f]
			}
			relative := columnPercentile(diff, known)
			for i := range blend {
				blend[i] = params.GlobalShare*global[i] + (1.0-params.GlobalShare)*relative[i]
			}
		}
		scores[f] = blend
	}
	// KP：参与率先换分位，再按 n/(n+KpProtect) 往 0.5 回拉。
	kpValues, kpKnown := make([]float64, len(rows)), make([]bool, len(rows))
	for i := range rows {
		if rows[i].Participation != nil {
			kpValues[i], kpKnown[i] = *rows[i].Participation, true
		}
	}
	kp := columnPercentile(kpValues, kpKnown)
	out := make([]float64, len(rows))
	for i := range rows {
		total := 0.0
		for f := range scores {
			total += params.Shares[f] * scores[f][i]
		}
		n := rows[i].KPProtectN
		protection := 0.5
		if n > 0 {
			protection = 0.5 + (kp[i]-0.5)*n/(n+params.KpProtect)
		}
		total += params.Shares[6] * protection
		out[i] = total / 100.0
	}
	return out
}

func fieldValues(rows []LobbyPlayer, get func(*LobbyPlayer) float64) []float64 {
	out := make([]float64, len(rows))
	for i := range rows {
		out[i] = get(&rows[i])
	}
	return out
}

func allKnown(n int) []bool {
	out := make([]bool, n)
	for i := range out {
		out[i] = true
	}
	return out
}

func anyTrue(v []bool) bool {
	for _, ok := range v {
		if ok {
			return true
		}
	}
	return false
}

// fillParticipation 没有击杀参与率的，按 (击杀 + 助攻) / 全队击杀 反算；全队没有击杀就留空。
func fillParticipation(rows []LobbyPlayer, order []string, members map[string][]int) {
	for _, team := range order {
		total := 0.0
		for _, at := range members[team] {
			total += rows[at].Kills
		}
		if total <= 0 {
			continue
		}
		for _, at := range members[team] {
			if rows[at].Participation == nil {
				rate := math.Min(1.0, (rows[at].Kills+rows[at].Assists)/total)
				rows[at].Participation = &rate
			}
		}
	}
}

// columnPercentile 一列数据换成 0-1 的分位：越大越好，并列取块中点，没有数据的按中间值。
// 和 evocup_r4.py 的 percentile 一致：先 round 到 10 位小数再判并列，
// 分位 = (并列块首下标 + (并列数 − 1) / 2) / (n − 1)；ties 初值 −1 即「并列数 − 1」。
func columnPercentile(values []float64, known []bool) []float64 {
	count := 0
	for _, ok := range known {
		if ok {
			count++
		}
	}
	out := make([]float64, len(values))
	keys := make([]float64, len(values))
	for i := range values {
		keys[i] = percentileKey(values[i])
	}
	for i := range values {
		if !known[i] || count < 2 {
			out[i] = eloNeutralValue
			continue
		}
		below, ties := 0, -1
		for j := range values {
			switch {
			case !known[j]:
			case keys[j] < keys[i]:
				below++
			case keys[j] == keys[i]:
				ties++
			}
		}
		out[i] = (float64(below) + 0.5*float64(ties)) / float64(count-1)
	}
	return out
}

// percentileKey 把浮点按十位小数取整：和 Python 的 round(v, 10) 同口径，
// 浮点噪声不该把并列拆开。
func percentileKey(v float64) float64 {
	rounded, err := strconv.ParseFloat(strconv.FormatFloat(v, 'f', 10, 64), 64)
	if err != nil {
		return v
	}
	return rounded
}

const eloNeutralValue = 0.5

// pySum 和 Python 3.12 以后的 sum() 一样带误差补偿：
// 队内对比要判断「差值是否相等」，求和方式不同会让并列变成不并列。
func pySum(values []float64) float64 {
	sum, lost := 0.0, 0.0
	for _, v := range values {
		next := sum + v
		if math.Abs(sum) >= math.Abs(v) {
			lost += (sum - next) + v
		} else {
			lost += (v - next) + sum
		}
		sum = next
	}
	if lost != 0 && !math.IsInf(lost, 0) && !math.IsNaN(lost) {
		return sum + lost
	}
	return sum
}
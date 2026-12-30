package scoring

import (
	"errors"
	"fmt"
	"math"
)

// ELO 结算模型 EVO-ELO-V7（动态保底版，离线包 EVO_Elo_v7.0 · 2026-12-30）。
//
// 核心是 core601.py 的 v6.0.1 原始核心，外面套 elo7.py 的结算层：
//
//	S   名次分：placement_score(avg_place, n_teams)，队伍级、大厅粒度
//	E   期望分：本队赛前均分对「其余各队均分的平均」，尺度 400
//	P   表现分：八列（击杀 / KP / 净伤害 / 伤害 / 助攻 / 击倒 / 存活 / 救助），
//	    每列 = (1−p_relative)×全场分位 + p_relative×队内残差分位（KP 不再相对化）
//	ΔR  = min(K×局数, cap) × W × [(1−λ)(S−E) + λ(P−E)]
//	零和 按 K×局数×W 比例校正全场合计为 0
//
// 保底层（elo7.py）：
//   - r = 赛前队伍三人总分（两位小数）的序位；
//   - r ≤ FloorTop 且 final_rank ≤ r + FloorSlack → 底线 F = 实到局数÷全场局数×(1+2P)；
//   - 达标者补足 max(0, F−base)，全员按 max(0, base−F) 占比分摊池子；
//   - change = base + supplement − cost；分摊池不足直接报错停结算。
//
// 所有系数走 EloParams 的 v7 段，默认值就是离线包的校准值。
func RateLobbyV7(players []LobbyPlayer, nTeams int, stageWeight float64, params EloParams) ([]LobbyResult, error) {
	if nTeams < 2 {
		return nil, errors.New("至少要有 2 支队伍")
	}
	if len(players) < 2 {
		return nil, errors.New("至少要有 2 名玩家")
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
	teamMeans, oppAvg := lobbyTeamMeans(players, order, members)
	performance := v7Performance(players, order, members, params)

	out := make([]LobbyResult, len(players))
	bases := make([]float64, len(players))
	steps := make([]float64, len(players))
	for i := range players {
		p := &players[i]
		games := math.Max(float64(p.LobbyGames), 1)
		k := math.Min(lobbyK(p, params), params.StepCap/games)
		s := lobbyPlacement(p.AvgPlace, nTeams)
		e := expectedWith(params.Scale, teamMeans[p.Team], oppAvg[p.Team])
		steps[i] = k * games * stageWeight
		bases[i] = steps[i]*(1.0-params.Lam)*(s-e) + steps[i]*params.Lam*(performance[i]-e)
		out[i] = LobbyResult{Placement: s, Expected: e, Performance: performance[i], K: k}
	}
	// 零和校正：按 K×局数×W 比例分摊残差，不按算术平均——否则步长小的人被罚得更重。
	total, residual := pySum(steps), pySum(bases)
	for i := range players {
		bases[i] -= steps[i] / total * residual
		out[i].Delta = bases[i]
	}

	// —— 保底层 ——
	ranks := v7TeamRanks(players, order)
	// 并列跨越第 FloorTop 名：序位 ≤ FloorTop 的队伍比名额多，人工裁定（不自动扩大保护范围）。
	// 全场都是初始分（网站的第一场）时不拦：赛前排序没有评分信息，
	// 队总分只反映谁上场了几个人，不存在可跨越的并列——elo7.py 的输入是赛季中段，
	// 分数天然有差异，这条是网站自己的退化场景。
	varied := false
	for i := range players {
		if players[i].Rating != params.InitRating {
			varied = true
			break
		}
	}
	if varied {
		topTeams := 0
		for _, rank := range ranks {
			if rank <= params.FloorTop {
				topTeams++
			}
		}
		if topTeams > params.FloorTop {
			return nil, fmt.Errorf("并列跨越第 %d 名（%d 支队伍序位 ≤ %d），需人工裁定", params.FloorTop, topTeams, params.FloorTop)
		}
	}
	qualified := make([]bool, len(players))
	for i := range players {
		p := &players[i]
		r := ranks[p.Team]
		qualified[i] = r <= params.FloorTop && p.FinalRank <= r+params.FloorSlack
		if qualified[i] && p.TotalGames > 0 {
			f := float64(p.LobbyGames)/float64(p.TotalGames) * (1 + 2*performance[i])
			out[i].Floor = f
		}
	}
	need, pool := 0.0, 0.0
	supplements := make([]float64, len(players))
	rooms := make([]float64, len(players))
	for i := range players {
		if qualified[i] {
			supplements[i] = math.Max(0, out[i].Floor-bases[i])
		}
		rooms[i] = math.Max(0, bases[i]-out[i].Floor)
		need += supplements[i]
		pool += rooms[i]
	}
	if need > pool+1e-9 {
		return nil, fmt.Errorf("保底分摊池不足（需补 %s，池 %s），暂停结算", ftoaElo(need), ftoaElo(pool))
	}
	rate := 0.0
	if pool > 0 {
		rate = need / pool
	}
	sumChange := 0.0
	for i := range players {
		cost := rooms[i] * rate
		out[i].Supplement = supplements[i]
		out[i].Cost = cost
		out[i].Delta = bases[i] + supplements[i] - cost
		sumChange += out[i].Delta
	}
	// 保底校验：达标者 change ≥ floor（差一个浮点容差）；全场合计回零。
	for i := range players {
		if qualified[i] && out[i].Delta < out[i].Floor-1e-8 {
			return nil, fmt.Errorf("保底校验失败：第 %d 人 change %s < floor %s", i+1, ftoaElo(out[i].Delta), ftoaElo(out[i].Floor))
		}
	}
	if math.Abs(sumChange) > 1e-7 {
		return nil, fmt.Errorf("零和校验失败（残差 %s）", ftoaElo(sumChange))
	}
	return out, nil
}

// v7TeamRanks 按「赛前队伍总分（两位小数）」排名次：1 + 比我高的队数。
// 并列同序位——这是 elo7.py 的 ranks 口径，也是保底层的资格线。
func v7TeamRanks(players []LobbyPlayer, order []string) map[string]int {
	sums := make(map[string]float64, len(order))
	for _, team := range order {
		s := 0.0
		for i := range players {
			if players[i].Team == team {
				s += players[i].Rating
			}
		}
		sums[team] = RoundElo(s)
	}
	ranks := make(map[string]int, len(order))
	for _, team := range order {
		r := 1
		for _, other := range order {
			// 并列裁决（波 P130.2）：总分相同按队名字典序定先后。网站大量 2400
			// 新分玩家会让十几支队伍并列序位 1，elo7 的「并列跨越第五名」守卫
			// 会停整场——网站没有人工裁定界面，用确定的 tiebreak 代替停：
			// 序位恒为 1..n，守卫退化成保险丝。金样 23722 无并列，不受影响。
			if sums[other] > sums[team] || (sums[other] == sums[team] && other < team) {
				r++
			}
		}
		ranks[team] = r
	}
	return ranks
}

// v7Performance 算八列表现分 P（core601.py 的 fill_percentiles + fill_kp + fill_dmg_diff）：
//
//	KP 一律由 (击杀+助攻)÷队伍总击杀 反算（core601 的 fill_kp 会先清掉再反算，
//	数据源本来就没有现成的 KP%），截到 1；队伍总击杀为 0 的按中性。
//	净伤害缺了按 伤害−承伤 反算；两样都没有的按中性。
//	每列两层分位：全场绝对分位 + 队内残差分位，按 p_relative 混合（KP 列不相对化）。
func v7Performance(players []LobbyPlayer, order []string, members map[string][]int, params EloParams) []float64 {
	rows := append([]LobbyPlayer(nil), players...)

	// 八列的值与「有没有数据」：下标顺序 = Shares8。
	vals := make([][]float64, 8)
	mask := make([][]bool, 8)
	for f := range vals {
		vals[f] = make([]float64, len(rows))
		mask[f] = make([]bool, len(rows))
	}
	for i := range rows {
		p := &rows[i]
		vals[0][i], mask[0][i] = p.Kills, true
		vals[3][i], mask[3][i] = p.Damage, true
		vals[4][i], mask[4][i] = p.Assists, true
		vals[5][i], mask[5][i] = p.Knocks, true
		vals[6][i], mask[6][i] = p.Survival, true
		vals[7][i], mask[7][i] = p.Revives, true
		if p.DamageDiff != nil {
			vals[2][i], mask[2][i] = *p.DamageDiff, true
		} else if p.DmgTaken != nil {
			vals[2][i], mask[2][i] = p.Damage-float64(*p.DmgTaken), true
		}
	}
	// KP 反算：全队总击杀为 0 时保持未知（中性）。
	for _, team := range order {
		total := 0.0
		for _, at := range members[team] {
			total += rows[at].Kills
		}
		if total <= 0 {
			continue
		}
		for _, at := range members[team] {
			vals[1][at], mask[1][at] = math.Min(1.0, (rows[at].Kills+rows[at].Assists)/total), true
		}
	}

	// 队内残差的分位要全员参与（缺数据按 0 进均值和残差）——core601 的口径。
	useRel := params.PRelative > 0 && len(order) >= 2
	teamMean := make(map[string][8]float64, len(order))
	for _, team := range order {
		n := float64(len(members[team]))
		if n < 2 {
			useRel = false
		}
		var acc [8]float64
		for _, at := range members[team] {
			for f := range vals {
				v := 0.0
				if mask[f][at] {
					v = vals[f][at]
				}
				acc[f] += v
			}
		}
		for f := range acc {
			acc[f] /= n
		}
		teamMean[team] = acc
	}

	out := make([]float64, len(rows))
	for i := range rows {
		total := 0.0
		for f := range vals {
			pct := v7ColumnPercentile(vals[f], mask[f])[i]
			if useRel && f != 1 {
				resid := make([]float64, len(rows))
				allKnown := make([]bool, len(rows))
				for j := range rows {
					allKnown[j] = true
					v := 0.0
					if mask[f][j] {
						v = vals[f][j]
					}
					resid[j] = v - teamMean[rows[j].Team][f]
				}
				rel := v7ColumnPercentile(resid, allKnown)[i]
				pct = (1.0-params.PRelative)*pct + params.PRelative*rel
			}
			total += params.Shares8[f] * pct
		}
		out[i] = total / 100.0
	}
	return out
}

// v7ColumnPercentile 是 core601.py 的 col_percentile：裸浮点比较，不做 10 位取整。
// 23722 金样对拍时 10 位取整会把几对浮点噪声拆成并列，分位一错 ΔR 差到 0.4 分。
func v7ColumnPercentile(values []float64, known []bool) []float64 {
	count := 0
	for _, ok := range known {
		if ok {
			count++
		}
	}
	out := make([]float64, len(values))
	for i := range values {
		if !known[i] || count < 2 {
			out[i] = eloNeutralValue
			continue
		}
		below, ties := 0, 0
		for j := range values {
			if !known[j] {
				continue
			}
			switch {
			case values[j] < values[i]:
				below++
			case values[j] == values[i]:
				ties++
			}
		}
		out[i] = (float64(below) + 0.5*float64(ties-1)) / float64(count-1)
	}
	return out
}

func ftoaElo(v float64) string {
	return fmt.Sprintf("%.4f", v)
}
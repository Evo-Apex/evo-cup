package service

import "log"

// 无模板时沿用生涯统计查询。有模板时把单局最高击杀与匹配样本一起取，
// 不额外扫描一遍逐局 JSON，也不改变积分中心的批量读路径。
func (s *Service) loadProfileStats(userID string) (PlayerStats, *ProMatch, error) {
	if len(s.proEvents) != 0 {
		totals, err := s.loadPlayerTotals(userID)
		if err != nil {
			return PlayerStats{}, nil, err
		}
		stats, ok := totals[userID]
		if !ok {
			return PlayerStats{}, nil, nil
		}
		var rounds []proRound
		// 多个绑定编号同时出场，或队名在该局出现多次时，不猜哪条是真的。
		// LEFT JOIN 让缺队伍信息的个人击杀仍能计入生涯最高。
		err = s.DB.Raw(`
			SELECT (g->>'number')::int AS number, COUNT(*) AS copies,
			       MAX((p->>'kills')::int) AS kills, MAX((p->>'assists')::int) AS assists,
			       MAX((p->>'damage')::int) AS damage, MAX((t->>'placement')::int) AS placement,
			       MAX((t->>'kills')::int) AS team_kills`+playerRounds+`
			LEFT JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(g->'teams') = 'array' THEN g->'teams' ELSE '[]' END) t
			       ON t->>'name' = p->>'team' AND btrim(p->>'team') <> ''
			WHERE op.user_id = ?
			GROUP BY i.id, (g->>'number')::int`, userID).Scan(&rounds).Error
		if err == nil {
			best, match := matchRounds(s.proEvents, rounds)
			stats.BestKills = best
			return stats, match, nil
		}
		log.Printf("读取职业模板样本失败，回退生涯统计：%v", err)
	}
	stats, err := s.loadPlayerStats(userID)
	return stats[userID], nil, err
}

type proRound struct {
	Number, Copies                               int
	Kills, Assists, Damage, Placement, TeamKills *int
}

// 缺失与真实的零值要区分，五项指标始终共用同一批完整对局。
func matchRounds(events []proEvent, rounds []proRound) (int, *ProMatch) {
	var best, games, damage, kills, assists, top5, teamKills int
	for _, r := range rounds {
		if r.Kills != nil {
			best = max(best, *r.Kills)
		}
		if r.Number < 1 || r.Copies != 1 || r.Kills == nil || r.Assists == nil ||
			r.Damage == nil || r.Placement == nil || r.TeamKills == nil {
			continue
		}
		if *r.Kills < 0 || *r.Kills > 999 || *r.Assists < 0 || *r.Assists > 999 ||
			*r.Damage < 0 || *r.Damage > 999999 || *r.Placement < 1 || *r.Placement > 99 ||
			*r.TeamKills < *r.Kills+*r.Assists || *r.TeamKills > 999 {
			continue
		}
		games++
		damage += *r.Damage
		kills += *r.Kills
		assists += *r.Assists
		teamKills += *r.TeamKills
		if *r.Placement <= 5 {
			top5++
		}
	}
	if len(events) == 0 || games == 0 || teamKills == 0 {
		return best, nil
	}
	n := float64(games)
	return best, matchPros(events, games, proMetrics{
		float64(damage) / n, 100 * float64(top5) / n, float64(kills) / n, float64(assists) / n,
		100 * float64(kills+assists) / float64(teamKills),
	})
}

package service

// 波 P139 删队重排：取消战队参赛资格并逐局递补名次（移植自维护者的
// reorder.py 原型，规则口径见 docs/CHANGELOG v35.33.0 与《官网改造与验收》）。
//
// 每一局独立处理：过滤被取消资格的队 → 按原始名次升序（显式逐局名次优先，
// 没有就用解析器推出来的逐局名次——得分减击杀的名次分、同档活得久为先）→
// 从 1 连续重新编号 → 新队分 = 原团队击杀 + 新名次分。被取消队没出战的局
// 不额外递补。同局原始名次重复又没有显式名次时拒绝——不猜。
//
// 两种赛制显式选：reflow（取消资格并逐局递补）和 delete-only（仅删除不递补，
// 名次留空档）；不在已递补结果上再减一次。
//
// 输入是 overstat.Parse 出来的 Match（八张表），输出是一份新 Match +
// 逐局核对 / 队伍核对 / 名次清单——积分榜、Elo、导出全吃同一份 Match。

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/YtMour/ApexNexus/backend/internal/overstat"
)

// reflowPoints 名次分：第 1-20 名，六局积分赛口径（每杀 1 分）。
var reflowPoints = [20]int{12, 9, 7, 5, 4, 3, 3, 2, 2, 2, 1, 1, 1, 1, 1, 0, 0, 0, 0, 0}

// ReflowRequest 是一次删队重排的入参。
type ReflowRequest struct {
	// DQTeams 被取消资格的 Overstat 队名；空 = 不删队（CSV 已手动删完）。
	DQTeams []string `json:"dqTeams"`
	// Mode：reflow 取消资格并逐局递补 / delete-only 仅删除不递补。
	Mode string `json:"mode"`
	// Orders 可选的显式逐局名次：每局按原始名次升序的队名清单
	// （可包含被删队）。没有时按解析器的逐局名次推。
	Orders [][]string `json:"orders,omitempty"`
}

// ReflowAuditRow 是逐局核对的一行。
type ReflowAuditRow = model.ReflowAuditRow

// ReflowTeamSummary 是队伍核对的一行。
type ReflowTeamSummary = model.ReflowTeamSummary

// ReflowResult 是重排的全部产出：新 Match + 三份核对 + 名次清单。
type ReflowResult struct {
	Match     *overstat.Match     `json:"match"`
	Orders    [][]string          `json:"orders"`
	OrderHash string              `json:"orderHash"`
	Audit     []ReflowAuditRow    `json:"audit"`
	Summary   []ReflowTeamSummary `json:"summary"`
	Ties      []string            `json:"ties"`
	Source    string              `json:"source"`
	Removed   []string            `json:"removed"`
}

// ReflowMatch 在 Match 上跑删队重排。原件不动（深拷贝出来）。
func ReflowMatch(match *overstat.Match, req ReflowRequest) (*ReflowResult, error) {
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "reflow"
	}
	if mode != "reflow" && mode != "delete-only" {
		return nil, fmt.Errorf("重排赛制只有 reflow 与 delete-only 两种")
	}
	ban := map[string]bool{}
	removed := []string{}
	for _, name := range req.DQTeams {
		name = strings.TrimSpace(name)
		if name == "" || ban[name] {
			continue
		}
		ban[name] = true
		removed = append(removed, name)
	}
	// 显式逐局名次：队名 → 原始绝对名次。空位 = 被删队占的名次。
	explicit := make([]map[string]int, len(match.Games))
	if len(req.Orders) > 0 {
		if len(req.Orders) != len(match.Games) {
			return nil, fmt.Errorf("显式逐局名次有 %d 局，赛果有 %d 局", len(req.Orders), len(match.Games))
		}
		for n, seq := range req.Orders {
			m := make(map[string]int, len(seq))
			for rank, name := range seq {
				if name = strings.TrimSpace(name); name != "" {
					m[name] = rank + 1
				}
			}
			explicit[n] = m
		}
	}

	out := &overstat.Match{Played: match.Played}
	result := &ReflowResult{Removed: removed}
	type teamRow struct {
		name     string
		place    int
		kills    int
		survival int
	}
	for n, game := range match.Games {
		var rows []teamRow
		for _, gt := range game.Teams {
			if ban[gt.Name] {
				continue
			}
			surv := 0
			for _, p := range game.Players {
				if p.Team == gt.Name && p.Stats.Survival > surv {
					surv = p.Stats.Survival
				}
			}
			rows = append(rows, teamRow{name: gt.Name, place: gt.Placement, kills: gt.Kills, survival: surv})
		}
		ex := explicit[n]
		if ex != nil {
			missing := []string{}
			for _, r := range rows {
				if _, ok := ex[r.name]; !ok {
					missing = append(missing, r.name)
				}
			}
			if len(missing) > 0 {
				return nil, fmt.Errorf("显式逐局名次第 %d 局缺少队伍：%s", n+1, strings.Join(missing, "、"))
			}
		} else if mode == "reflow" {
			// 同局原始名次重复又没有显式名次：恢复不可靠，停下来要名次。
			seen := map[int]string{}
			for _, r := range rows {
				if other, ok := seen[r.place]; ok && other != r.name {
					return nil, fmt.Errorf("第 %d 局原始名次 %d 有两支队（%s、%s）——请补逐局原始名次",
						n+1, r.place, other, r.name)
				}
				seen[r.place] = r.name
			}
		}
		sort.SliceStable(rows, func(i, j int) bool {
			if ex != nil {
				return ex[rows[i].name] < ex[rows[j].name]
			}
			if rows[i].place != rows[j].place {
				return rows[i].place < rows[j].place
			}
			return rows[i].survival > rows[j].survival
		})

		ng := overstat.Game{Number: game.Number}
		newPlace := map[string]int{}
		newScore := map[string]int{}
		for idx, r := range rows {
			oldRank := r.place
			if ex != nil {
				oldRank = ex[r.name]
			}
			place := r.place
			if mode == "reflow" {
				place = idx + 1
			}
			score := r.kills + reflowPoints[place-1]
			oldScore := r.kills + reflowPoints[oldRank-1]
			newPlace[r.name] = place
			newScore[r.name] = score
			ng.Teams = append(ng.Teams, overstat.GameTeam{Name: r.name, Placement: place, Kills: r.kills})
			result.Audit = append(result.Audit, ReflowAuditRow{
				Game: n + 1, Team: r.name, OldPlace: oldRank, NewPlace: place, Kills: r.kills,
				OldScore: oldScore, NewScore: score, Delta: score - oldScore,
			})
		}
		sort.SliceStable(ng.Teams, func(i, j int) bool { return ng.Teams[i].Placement < ng.Teams[j].Placement })
		// 局内选手的分跟着队伍新分走。
		for _, p := range game.Players {
			if ban[p.Team] {
				continue
			}
			np := p
			np.Stats.Score = newScore[p.Team]
			ng.Players = append(ng.Players, np)
		}
		out.Games = append(out.Games, ng)
	}

	// 队伍总表：从新逐局表重建。
	byName := map[string]*overstat.Team{}
	order := []string{}
	for _, team := range match.Teams {
		if ban[team.Name] {
			continue
		}
		t := overstat.Team{Name: team.Name}
		byName[team.Name] = &t
		order = append(order, team.Name)
	}
	for n, game := range out.Games {
		for _, gt := range game.Teams {
			t, ok := byName[gt.Name]
			if !ok {
				continue
			}
			t.Places = append(t.Places, gt.Placement)
			t.Score += gt.Kills + reflowPoints[gt.Placement-1]
			t.Kills += gt.Kills
			t.ZeroGame = t.ZeroGame || gt.Kills+reflowPoints[gt.Placement-1] == 0
			_ = n
		}
	}
	for _, name := range order {
		out.Teams = append(out.Teams, *byName[name])
	}

	// 选手总表：按实际出场重算。
	played := map[string][]int{}
	perGame := map[string][]overstat.GamePlayer{}
	for n, game := range out.Games {
		for _, p := range game.Players {
			played[p.ID] = append(played[p.ID], n)
			perGame[p.ID] = append(perGame[p.ID], p)
		}
	}
	teamKills := map[string][]int{}
	for _, game := range out.Games {
		for _, gt := range game.Teams {
			teamKills[gt.Name] = append(teamKills[gt.Name], gt.Kills)
		}
	}
	placeByTeam := map[string]map[int]int{}
	for n, game := range out.Games {
		for _, gt := range game.Teams {
			if placeByTeam[gt.Name] == nil {
				placeByTeam[gt.Name] = map[int]int{}
			}
			placeByTeam[gt.Name][n] = gt.Placement
		}
	}
	for _, p := range match.Players {
		if ban[p.Team] {
			continue
		}
		rows := perGame[p.ID]
		np := overstat.Player{ID: p.ID, Name: p.Name, Team: p.Team}
		for _, row := range rows {
			np.Stats.Score += row.Stats.Score
			np.Stats.Kills += row.Stats.Kills
			np.Stats.Damage += row.Stats.Damage
			np.Stats.Knocks += row.Stats.Knocks
			np.Stats.Assists += row.Stats.Assists
			np.Stats.Survival += row.Stats.Survival
			np.Stats.Revives += row.Stats.Revives
			np.Stats.DamageTaken = mergeOptional(np.Stats.DamageTaken, row.Stats.DamageTaken)
			np.Stats.DmgDiff = mergeOptional(np.Stats.DmgDiff, row.Stats.DmgDiff)
		}
		np.Games = len(rows)
		for _, n := range played[p.ID] {
			np.Place += float64(placeByTeam[p.Team][n])
			np.TeamKills += teamKills[p.Team][n]
		}
		if np.Games > 0 {
			np.Place /= float64(np.Games)
		}
		out.Players = append(out.Players, np)
	}

	// 排名：总分 → 最佳单局 → 最高击杀 → 末局名次。
	ranked := make([]string, len(order))
	copy(ranked, order)
	teamMaxScore := map[string]int{}
	teamLast := map[string]int{}
	for name, t := range byName {
		maxScore, last := 0, 0
		for _, game := range out.Games {
			for _, gt := range game.Teams {
				if gt.Name != name {
					continue
				}
				score := gt.Kills + reflowPoints[gt.Placement-1]
				if score > maxScore {
					maxScore = score
				}
				last = gt.Placement
			}
		}
		teamMaxScore[name] = maxScore
		teamLast[name] = last
		_ = t
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := byName[ranked[i]], byName[ranked[j]]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if teamMaxScore[a.Name] != teamMaxScore[b.Name] {
			return teamMaxScore[a.Name] > teamMaxScore[b.Name]
		}
		if a.Kills != b.Kills {
			return a.Kills > b.Kills
		}
		return teamLast[a.Name] < teamLast[b.Name]
	})
	out.Teams = append([]overstat.Team{}, orderTeams(byName, ranked)...)

	// 核对与清单。旧分按逐局原分加总——总表那份是删行后的，做旧分锚不准。
	oldScore := map[string]int{}
	for _, row := range result.Audit {
		oldScore[row.Team] += row.OldScore
	}
	for _, name := range ranked {
		t := byName[name]
		ranks := []int{}
		for _, game := range out.Games {
			for _, gt := range game.Teams {
				if gt.Name == name {
					ranks = append(ranks, gt.Placement)
				}
			}
		}
		result.Summary = append(result.Summary, ReflowTeamSummary{Team: name, OldScore: oldScore[name], NewScore: t.Score, Kills: t.Kills, Ranks: ranks})
	}
	tally := map[int][]string{}
	for _, name := range ranked {
		tally[byName[name].Score] = append(tally[byName[name].Score], name)
	}
	for _, score := range sortedKeys(tally) {
		if len(tally[score]) > 1 {
			result.Ties = append(result.Ties, fmt.Sprintf("%d 分：%s", score, strings.Join(tally[score], ", ")))
		}
	}
	for n, game := range out.Games {
		seq := []string{}
		for _, gt := range game.Teams {
			seq = append(seq, gt.Name)
		}
		_ = n
		result.Orders = append(result.Orders, seq)
	}
	raw, _ := json.Marshal(result.Orders)
	sum := sha256.Sum256(raw)
	result.OrderHash = fmt.Sprintf("%x", sum)
	if explicit != nil && len(req.Orders) > 0 {
		result.Source = "采用所附原始逐局名次。"
	} else {
		result.Source = "逐局名次根据原名次分、队内最长生存时间推断，请与原始赛果核对。"
	}
	result.Match = out
	return result, nil
}

func orderTeams(byName map[string]*overstat.Team, ranked []string) []overstat.Team {
	out := make([]overstat.Team, 0, len(ranked))
	for _, name := range ranked {
		out = append(out, *byName[name])
	}
	return out
}

func sortedKeys(m map[int][]string) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(keys)))
	return keys
}

// mergeOptional 两列可选数值相加：都缺才缺，缺一补一（overstat 包里那份没导出）。
func mergeOptional(a, b *int) *int {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	sum := *a + *b
	return &sum
}

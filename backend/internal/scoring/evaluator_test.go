package scoring

import (
	"encoding/json"
	"math"
	"os"
	"sort"
	"testing"
)

// TestRateLobbyMatchesPython：和 R4 的 Python 参考实现（evocup_r4.py）逐人比对。
// 标准答案由 testdata/make_evaluator_cases_r4.py 把 v6 的 24 场对照合成 R4 单局赛
// 后生成：每队按 avg_place 升序重排成 1..n，六项均值当单局值，差值分位同队单局差，
// KP 的 n 取同队均值 kills 之和；Go 侧乘系数 W 而 Python 恒 1，所以期望 delta = W × Python delta。
func TestRateLobbyMatchesPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/evaluator_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Weight  float64 `json:"weight"`
		Players []struct {
			Team       string   `json:"team"`
			Rating     float64  `json:"rating"`
			Games      int      `json:"games"`
			EverTop    bool     `json:"ever_top"`
			AvgPlace   float64  `json:"avg_place"`
			LobbyGames int      `json:"lobby_games"`
			Kills      float64  `json:"kills"`
			Damage     float64  `json:"dmg"`
			Assists    float64  `json:"assists"`
			Knocks     float64  `json:"knocks"`
			Survival   float64  `json:"survival"`
			Revives    float64  `json:"revives"`
			KP         *float64 `json:"kp"`
			DamageDiff *float64 `json:"dmg_diff"`
			DmgTaken   *float64 `json:"dmg_taken"`
		} `json:"players"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	wantRaw, err := os.ReadFile("testdata/evaluator_cases_r4.json")
	if err != nil {
		t.Fatal(err)
	}
	var wants []struct {
		Teams       int     `json:"teams"`
		Weight      float64 `json:"weight"`
		Delta       []float64 `json:"delta"`
		Performance []float64 `json:"performance"`
	}
	if err := json.Unmarshal(wantRaw, &wants); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 20 || len(cases) != len(wants) {
		t.Fatalf("标准答案 %d 场，对照 %d 场", len(wants), len(cases))
	}
	for n, c := range cases {
		want := wants[n]
		// 每队按 avg_place 升序重排名次，和生成器同一套口径。
		teamPlace := map[string][]float64{}
		for _, p := range c.Players {
			teamPlace[p.Team] = append(teamPlace[p.Team], p.AvgPlace)
		}
		teamAvg := map[string]float64{}
		for team, v := range teamPlace {
			sum := 0.0
			for _, x := range v {
				sum += x
			}
			teamAvg[team] = sum / float64(len(v))
		}
		order := make([]string, 0, len(teamAvg))
		for team := range teamAvg {
			order = append(order, team)
		}
		sort.Slice(order, func(i, j int) bool {
			if teamAvg[order[i]] != teamAvg[order[j]] {
				return teamAvg[order[i]] < teamAvg[order[j]]
			}
			return order[i] < order[j]
		})
		place := map[string]int{}
		for i, team := range order {
			place[team] = i + 1
		}
		teams := len(order)
		if teams != want.Teams {
			t.Fatalf("第 %d 场队数 %d 与标准答案 %d 不符", n, teams, want.Teams)
		}
		// 同队六项均值：差值分位和 KP 的 n 都从它来。
		teamSum := map[string][6]float64{}
		teamCnt := map[string]int{}
		for _, p := range c.Players {
			vals := [6]float64{p.Kills, p.Damage, p.Knocks, p.Assists, p.Revives, p.Survival}
			sum := teamSum[p.Team]
			for f := range vals {
				sum[f] += vals[f]
			}
			teamSum[p.Team] = sum
			teamCnt[p.Team]++
		}
		players := make([]LobbyPlayer, len(c.Players))
		for i, p := range c.Players {
			vals := [6]float64{p.Kills, p.Damage, p.Knocks, p.Assists, p.Revives, p.Survival}
			pl := LobbyPlayer{
				Team: p.Team, Rating: p.Rating, Games: p.Games, EverTop: p.EverTop,
				AvgPlace: float64(place[p.Team]), LobbyGames: 1,
				Kills: p.Kills, Damage: p.Damage, Assists: p.Assists, Knocks: p.Knocks, Survival: p.Survival, Revives: p.Revives,
			}
			teamKills := teamSum[p.Team][0]
			pl.KPProtectN = teamKills
			if teamKills > 0 {
				rate := (p.Kills + p.Assists) / teamKills
				if rate > 1 {
					rate = 1
				}
				pl.Participation = &rate
			}
			for f := range vals {
				pl.GameDiffs[f] = vals[f] - teamSum[p.Team][f]/float64(teamCnt[p.Team])
				pl.GameDiffCount[f] = 1
			}
			players[i] = pl
		}
		got, err := RateLobby(players, teams, c.Weight, DefaultEloParams())
		if err != nil {
			t.Fatalf("第 %d 场：%v", n, err)
		}
		for i := range got {
			if d := got[i].Delta - want.Weight*want.Delta[i]; math.Abs(d) > 0.005*want.Weight+1e-9 {
				t.Errorf("第 %d 场第 %d 人：ΔR = %v，Python 是 %v", n, i, got[i].Delta, want.Weight*want.Delta[i])
			}
			if math.Abs(got[i].Performance-want.Performance[i]) > 1e-9 {
				t.Errorf("第 %d 场第 %d 人：P = %v，Python 是 %v", n, i, got[i].Performance, want.Performance[i])
			}
		}
	}
}

func TestRateLobbyNeedsTwoTeams(t *testing.T) {
	if _, err := RateLobby([]LobbyPlayer{{Team: "A"}, {Team: "A"}}, EloFullLobby, 1, DefaultEloParams()); err == nil {
		t.Fatal("只有一支队时应报错")
	}
}

// TestRoundElo：和 Python 的 round(x, 2) 一致：看二进制真值，不是见 5 就进。
func TestRoundElo(t *testing.T) {
	for in, want := range map[float64]float64{2.675: 2.67, 0.125: 0.12, 0.375: 0.38, -1.005: -1, -0.001: 0, 2400.456: 2400.46} {
		if got := RoundElo(in); got != want || math.Signbit(got) != math.Signbit(want) {
			t.Errorf("RoundElo(%v) = %v，want %v", in, got, want)
		}
	}
}

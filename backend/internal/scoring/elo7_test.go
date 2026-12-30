package scoring

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

// v7 金样：离线包 EVO_Elo_v7.0 的 example23722.csv + check23722.csv。
// check.py 用 1e-7 对拍 change / after，这里同口径；
// 60 人、3 人拿补分、保底队 {BHG, CRG}、全场零和。
func loadV7Fixture(t *testing.T) (players []LobbyPlayer, ids []string, expected map[string]float64) {
	t.Helper()
	raw, err := os.ReadFile("testdata/elo7_input.csv")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(raw), "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	idx := map[string]int{}
	for i, name := range rows[0] {
		idx[strings.TrimSpace(name)] = i
	}
	num := func(r []string, key string) float64 {
		v, err := strconv.ParseFloat(strings.TrimSpace(r[idx[key]]), 64)
		if err != nil {
			t.Fatalf("列 %s 解析失败：%v", key, err)
		}
		return v
	}
	for _, r := range rows[1:] {
		taken := num(r, "dmg_taken")
		players = append(players, LobbyPlayer{
			Team: r[idx["team"]], Rating: num(r, "rating"), Games: int(num(r, "games")),
			EverTop: num(r, "ever_top") == 1, AvgPlace: num(r, "avg_place"),
			LobbyGames: int(num(r, "lobby_games")),
			Kills:      num(r, "kills"), Assists: num(r, "assists"), Damage: num(r, "dmg"),
			Knocks: num(r, "knocks"), Survival: num(r, "survival"), Revives: num(r, "revives"),
			DmgTaken:  &taken,
			FinalRank:   int(num(r, "final_rank")), TotalGames: int(num(r, "total_games")),
		})
		ids = append(ids, strings.TrimSpace(r[idx["id"]]))
	}
	expRaw, err := os.ReadFile("testdata/elo7_expected.csv")
	if err != nil {
		t.Fatal(err)
	}
	expRows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(expRaw), "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	expected = map[string]float64{}
	for _, r := range expRows[1:] {
		v, err := strconv.ParseFloat(strings.TrimSpace(r[1]), 64)
		if err != nil {
			t.Fatalf("期望值解析失败：%v", err)
		}
		expected[strings.TrimSpace(r[0])] = v
	}
	return players, ids, expected
}

func v7TeamCount(players []LobbyPlayer) int {
	seen := map[string]bool{}
	for _, p := range players {
		seen[p.Team] = true
	}
	return len(seen)
}

func TestRateLobbyV7Golden23722(t *testing.T) {
	players, ids, expected := loadV7Fixture(t)
	if len(players) != 60 {
		t.Fatalf("fixture 应 60 人，实际 %d", len(players))
	}
	results, err := RateLobbyV7(players, v7TeamCount(players), 1.0, DefaultEloParams())
	if err != nil {
		t.Fatal(err)
	}
	worst := 0.0
	for i, id := range ids {
		want := expected[id]
		if d := math.Abs(results[i].Delta - want); d > worst {
			worst = d
		}
		if math.Abs(results[i].Delta-want) > 1e-7 {
			t.Errorf("%s change 对不上：got %.12f want %.12f（差 %.2e）", id, results[i].Delta, want, math.Abs(results[i].Delta-want))
		}
	}
	if worst > 1e-9 {
		t.Logf("最大偏差 %.2e", worst)
	}
	// 零和。
	sum := 0.0
	for _, r := range results {
		sum += r.Delta
	}
	if math.Abs(sum) > 1e-7 {
		t.Errorf("零和校验失败：Σchange = %.2e", sum)
	}
	// 补分人数与保底队。
	supplemented := 0
	floorTeams := map[string]bool{}
	for i, r := range results {
		if r.Supplement > 0 {
			supplemented++
		}
		if r.Floor > 0 {
			floorTeams[players[i].Team] = true
		}
	}
	if supplemented != 3 {
		t.Errorf("补分应 3 人，实际 %d", supplemented)
	}
	if len(floorTeams) != 2 || !floorTeams["BHG"] || !floorTeams["CRG"] {
		t.Errorf("保底队应 {BHG CRG}，实际 %v", floorTeams)
	}
}

// TestRateLobbyV7FloorBoundary 是 check.py 的边界段：赛前第 1 名的队，
// 最终序位 = 1+4 时有底线，= 1+5 时没有。
func TestRateLobbyV7FloorBoundary(t *testing.T) {
	players, _, _ := loadV7Fixture(t)
	// 找赛前总分最高的队（序位 1）。
	ranks := v7TeamRanks(players, teamOrder(players))
	topTeam := ""
	for team, r := range ranks {
		if r == 1 {
			topTeam = team
			break
		}
	}
	if topTeam == "" {
		t.Fatal("没有序位 1 的队")
	}
	trial := func(finalRank int) []LobbyResult {
		trialPlayers := append([]LobbyPlayer(nil), players...)
		for i := range trialPlayers {
			if trialPlayers[i].Team == topTeam {
				trialPlayers[i].FinalRank = finalRank
			}
		}
		res, err := RateLobbyV7(trialPlayers, v7TeamCount(trialPlayers), 1.0, DefaultEloParams())
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	withFloor, without := trial(5), trial(6)
	on, off := 0, 0
	for i, r := range withFloor {
		if players[i].Team != topTeam {
			continue
		}
		if r.Floor > 0 {
			on++
		}
	}
	for i, r := range without {
		if players[i].Team != topTeam {
			continue
		}
		if r.Floor == 0 {
			off++
		}
	}
	if on == 0 {
		t.Errorf("%s 最终序位 5（=1+4）应全员有底线，实际 0", topTeam)
	}
	if off != 3 {
		t.Errorf("%s 最终序位 6（=1+5）应全员无底线，实际 %d", topTeam, off)
	}
}

func teamOrder(players []LobbyPlayer) []string {
	order := []string{}
	seen := map[string]bool{}
	for _, p := range players {
		if !seen[p.Team] {
			seen[p.Team] = true
			order = append(order, p.Team)
		}
	}
	return order
}

// TestRateLobbyV7TopTie：波 P130.2——生产「EVO金属杯2组」20 队里 14 队总分相同
//（大量 2400 新分玩家），elo7 的「并列跨越第五名」守卫会停整场；网站没有人工
// 裁定界面，按队名字典序确定裁决序位。6 队 2500（总分 7500）占 1-6，
// 14 队 2400（总分 7200）并列 → 队名裁决 7-20，守卫放行，全场零和。
func TestRateLobbyV7TopTie(t *testing.T) {
	players := []LobbyPlayer{}
	for ti := 1; ti <= 20; ti++ {
		team := fmt.Sprintf("T%02d", ti)
		rating := 2400.0
		if ti <= 6 {
			rating = 2500.0
		}
		for pi := 1; pi <= 3; pi++ {
			players = append(players, LobbyPlayer{
				Team: team, Rating: rating, Games: 10,
				AvgPlace: 10.0, LobbyGames: 6,
				Kills: 10, Damage: 1000, Assists: 5, Knocks: 6, Survival: 900, Revives: 1,
				FinalRank: 21 - ti, TotalGames: 6,
			})
		}
	}
	ranks := v7TeamRanks(players, teamOrder(players))
	for ti := 1; ti <= 20; ti++ {
		team := fmt.Sprintf("T%02d", ti)
		if ranks[team] != ti {
			t.Errorf("%s 应序位 %d，实际 %d", team, ti, ranks[team])
		}
	}
	res, err := RateLobbyV7(players, 20, 1.0, DefaultEloParams())
	if err != nil {
		t.Fatalf("14 队并列顶部不应停场：%v", err)
	}
	if len(res) != 60 {
		t.Fatalf("应结算 60 人，实际 %d", len(res))
	}
	sum := 0.0
	for _, r := range res {
		sum += r.Delta
	}
	if math.Abs(sum) > 1e-6 {
		t.Fatalf("全场零和被破坏：%g", sum)
	}
}
package scoring

import "testing"

func mustRow(t *testing.T, res Result, teamID string) Row {
	t.Helper()
	for _, r := range res.Rows {
		if r.TeamID == teamID {
			return r
		}
	}
	t.Fatalf("team %s not found in standings", teamID)
	return Row{}
}

func TestDefaultRulesPointsTable(t *testing.T) {
	rules := DefaultRules().Normalize()
	cases := []struct {
		placement int
		kills     int
		want      int
	}{
		{1, 0, 12},
		{2, 0, 9},
		{3, 0, 7},
		{4, 0, 5},
		{5, 0, 4},
		{6, 0, 3},
		{7, 0, 3},
		{8, 0, 2},
		{10, 0, 2},
		{11, 0, 1},
		{15, 0, 1},
		{16, 0, 0},
		{20, 0, 0},
		{2, 5, 14},
		{20, 7, 7},
	}
	for _, c := range cases {
		if got := rules.Points(c.placement, c.kills); got != c.want {
			t.Fatalf("placement %d kills %d: got %d want %d", c.placement, c.kills, got, c.want)
		}
	}
}

func TestKillsCapAndInvalidInput(t *testing.T) {
	rules := DefaultRules()
	rules.KillCap = 3
	if got := rules.Points(20, 9); got != 3 {
		t.Fatalf("kill cap: got %d want 3", got)
	}
	if got := rules.Points(0, 5); got != 0 {
		t.Fatalf("placement 0 should score 0, got %d", got)
	}
	if got := rules.Points(21, 5); got != 0 {
		t.Fatalf("placement 21 should score 0, got %d", got)
	}
	if got := rules.Points(1, -4); got != 12 {
		t.Fatalf("negative kills should clamp, got %d", got)
	}
}

func TestCustomPointsTableIsPadded(t *testing.T) {
	rules := Rules{PlacePoints: []int{20, 10}, KillPoint: 2}
	norm := rules.Normalize()
	if len(norm.PlacePoints) != 20 {
		t.Fatalf("expected 20 slots, got %d", len(norm.PlacePoints))
	}
	if got := norm.Points(1, 3); got != 26 {
		t.Fatalf("custom table: got %d want 26", got)
	}
	if got := norm.Points(5, 0); got != 0 {
		t.Fatalf("missing placement should be 0, got %d", got)
	}
}

func TestTieBreakers(t *testing.T) {
	histories := []TeamHistory{
		{TeamID: "A", Name: "Alpha", Matches: []TeamMatch{
			{MatchNumber: 1, Placement: 2},
			{MatchNumber: 2, Placement: 5},
		}},
		{TeamID: "B", Name: "Bravo", Matches: []TeamMatch{
			{MatchNumber: 1, Placement: 5},
			{MatchNumber: 2, Placement: 2},
		}},
		{TeamID: "C", Name: "Charlie", Matches: []TeamMatch{
			{MatchNumber: 1, Placement: 3, Kills: 6},
		}},
	}
	res := Compute(histories, Options{Rules: DefaultRules(), Format: FormatPoints})
	if res.Rows[0].TeamID != "C" {
		t.Fatalf("best single match points should rank C first, got %s", res.Rows[0].TeamID)
	}
	if res.Rows[1].TeamID != "B" || res.Rows[2].TeamID != "A" {
		t.Fatalf("tie broken by most recent placement, got %s then %s", res.Rows[1].TeamID, res.Rows[2].TeamID)
	}
	if res.Rows[0].Rank != 1 || res.Rows[2].Rank != 3 {
		t.Fatalf("ranks not assigned: %+v", res.Rows)
	}
}

func TestKillTieBreaker(t *testing.T) {
	histories := []TeamHistory{
		{TeamID: "A", Name: "Alpha", Matches: []TeamMatch{{MatchNumber: 1, Placement: 1, Kills: 0}}},
		{TeamID: "B", Name: "Bravo", Matches: []TeamMatch{{MatchNumber: 1, Placement: 2, Kills: 3}}},
	}
	res := Compute(histories, Options{Rules: DefaultRules(), Format: FormatPoints})
	if res.Rows[0].TeamID != "B" || res.Rows[0].BestMatchKills != 3 {
		t.Fatalf("kill tie-breaker failed: %+v", res.Rows)
	}
	if res.Rows[0].TotalPoints != 12 || res.Rows[1].TotalPoints != 12 {
		t.Fatalf("teams should be tied on points: %+v", res.Rows)
	}
}

func TestMatchPointChampion(t *testing.T) {
	histories := []TeamHistory{
		{TeamID: "X", Name: "Xeno", Matches: []TeamMatch{
			{MatchNumber: 1, Placement: 1},
			{MatchNumber: 2, Placement: 1},
			{MatchNumber: 3, Placement: 1},
			{MatchNumber: 4, Placement: 2},
			{MatchNumber: 5, Placement: 2},
			{MatchNumber: 6, Placement: 1},
			{MatchNumber: 7, Placement: 20},
		}},
		{TeamID: "Y", Name: "Ymir", Matches: []TeamMatch{
			{MatchNumber: 1, Placement: 2},
			{MatchNumber: 2, Placement: 2},
			{MatchNumber: 3, Placement: 2},
			{MatchNumber: 4, Placement: 1},
			{MatchNumber: 5, Placement: 1},
			{MatchNumber: 6, Placement: 2},
			{MatchNumber: 7, Placement: 1},
		}},
	}
	res := Compute(histories, Options{
		Rules:               DefaultRules(),
		Format:              FormatMatchPoint,
		MatchPointThreshold: 50,
	})
	if res.ChampionID != "X" {
		t.Fatalf("expected X to win at match 6, got %q", res.ChampionID)
	}
	if res.RoundsPlayed != 6 {
		t.Fatalf("standings should freeze at match 6, got %d", res.RoundsPlayed)
	}
	if !res.Frozen {
		t.Fatal("result should be frozen after champion")
	}
	x := mustRow(t, res, "X")
	if !x.Champion || x.Rank != 1 {
		t.Fatalf("champion row invalid: %+v", x)
	}
	if len(x.Matches) != 6 {
		t.Fatalf("matches after champion should be ignored, got %d", len(x.Matches))
	}
}

func TestMatchPointWinOnReachingThresholdDoesNotCount(t *testing.T) {
	histories := []TeamHistory{
		{TeamID: "X", Name: "Xeno", Matches: []TeamMatch{
			{MatchNumber: 1, Placement: 2}, // 9 分，未达标
			{MatchNumber: 2, Placement: 1}, // 本局开始前 9 < 12，吃鸡不算夺冠
			{MatchNumber: 3, Placement: 1}, // 本局开始前 21 >= 12，夺冠
		}},
	}
	res := Compute(histories, Options{
		Rules:               DefaultRules(),
		Format:              FormatMatchPoint,
		MatchPointThreshold: 12,
	})
	if res.ChampionID != "X" || res.RoundsPlayed != 3 {
		t.Fatalf("champion should be decided at match 3, got %q at round %d", res.ChampionID, res.RoundsPlayed)
	}
}

func TestPointsFormatNeverTriggersChampion(t *testing.T) {
	histories := []TeamHistory{
		{TeamID: "X", Name: "Xeno", Matches: []TeamMatch{
			{MatchNumber: 1, Placement: 1},
			{MatchNumber: 2, Placement: 1},
		}},
	}
	res := Compute(histories, Options{Rules: DefaultRules(), Format: FormatPoints, MatchPointThreshold: 10})
	if res.ChampionID != "" || res.Frozen {
		t.Fatalf("points format must not crown a champion: %+v", res)
	}
	if res.Rows[0].MatchPointEligible {
		t.Fatal("points format must not mark match point eligibility")
	}
}

func TestMaxMatchesAndSparseRounds(t *testing.T) {
	histories := []TeamHistory{
		{TeamID: "A", Name: "Alpha", Matches: []TeamMatch{
			{MatchNumber: 1, Placement: 1},
			{MatchNumber: 3, Placement: 1},
		}},
	}
	res := Compute(histories, Options{Rules: DefaultRules(), Format: FormatPoints, MaxMatches: 1})
	if res.RoundsPlayed != 1 {
		t.Fatalf("max matches should clamp rounds, got %d", res.RoundsPlayed)
	}
	if res.Rows[0].TotalPoints != 12 {
		t.Fatalf("match 3 should be ignored, got %d", res.Rows[0].TotalPoints)
	}

	res = Compute(histories, Options{Rules: DefaultRules(), Format: FormatPoints})
	if res.RoundsPlayed != 3 {
		t.Fatalf("sparse rounds should still report latest match number, got %d", res.RoundsPlayed)
	}
	if res.Rows[0].TotalPoints != 24 {
		t.Fatalf("expected 24 points, got %d", res.Rows[0].TotalPoints)
	}
}

func TestEmptyInput(t *testing.T) {
	res := Compute(nil, Options{Rules: DefaultRules(), Format: FormatPoints})
	if len(res.Rows) != 0 || res.ChampionID != "" || res.RoundsPlayed != 0 {
		t.Fatalf("empty input should produce empty result: %+v", res)
	}
}

// TestComputeNoFreeze 波 P140：赛点制定冠不冻结累计——EP 结算吃全局基础分。
// 同一份六局加一的赛果：冻结榜停在第 6 局（展示口径），NoFreeze 累计到第 7 局。
func TestComputeNoFreeze(t *testing.T) {
	histories := []TeamHistory{
		{TeamID: "X", Name: "Xeno", Matches: []TeamMatch{
			{MatchNumber: 1, Placement: 1}, {MatchNumber: 2, Placement: 1}, {MatchNumber: 3, Placement: 1},
			{MatchNumber: 4, Placement: 2}, {MatchNumber: 5, Placement: 2}, {MatchNumber: 6, Placement: 1},
			{MatchNumber: 7, Placement: 20},
		}},
		{TeamID: "Y", Name: "Ymir", Matches: []TeamMatch{
			{MatchNumber: 1, Placement: 2}, {MatchNumber: 2, Placement: 2}, {MatchNumber: 3, Placement: 2},
			{MatchNumber: 4, Placement: 1}, {MatchNumber: 5, Placement: 1}, {MatchNumber: 6, Placement: 2},
			{MatchNumber: 7, Placement: 1},
		}},
	}
	opts := Options{Rules: DefaultRules(), Format: FormatMatchPoint, MatchPointThreshold: 50}
	frozen := Compute(histories, opts)
	if frozen.RoundsPlayed != 6 || frozen.ChampionID != "X" {
		t.Fatalf("冻结榜应停在第 6 局、冠军 X：rounds=%d champ=%q", frozen.RoundsPlayed, frozen.ChampionID)
	}
	free := Compute(histories, Options{
		Rules: DefaultRules(), Format: FormatMatchPoint, MatchPointThreshold: 50, NoFreeze: true,
	})
	if free.RoundsPlayed != 7 {
		t.Fatalf("NoFreeze 应累计到第 7 局，got %d", free.RoundsPlayed)
	}
	if free.ChampionID != "X" {
		t.Fatalf("NoFreeze 冠军也应 X，got %q", free.ChampionID)
	}
	total := map[string]int{}
	for _, row := range free.Rows {
		total[row.TeamID] = row.TotalPoints
	}
	if total["X"] != 66 || total["Y"] != 72 {
		t.Fatalf("全局累计应含第 7 局：X=%d Y=%d", total["X"], total["Y"])
	}
}

func TestNoFreezeDebug(t *testing.T) {
	histories := []TeamHistory{
		{TeamID: "X", Name: "Xeno", Matches: []TeamMatch{
			{MatchNumber: 1, Placement: 1}, {MatchNumber: 2, Placement: 1}, {MatchNumber: 3, Placement: 1},
			{MatchNumber: 4, Placement: 2}, {MatchNumber: 5, Placement: 2}, {MatchNumber: 6, Placement: 1},
			{MatchNumber: 7, Placement: 20},
		}},
		{TeamID: "Y", Name: "Ymir", Matches: []TeamMatch{
			{MatchNumber: 1, Placement: 2}, {MatchNumber: 2, Placement: 2}, {MatchNumber: 3, Placement: 2},
			{MatchNumber: 4, Placement: 1}, {MatchNumber: 5, Placement: 1}, {MatchNumber: 6, Placement: 2},
			{MatchNumber: 7, Placement: 1},
		}},
	}
	res := Compute(histories, Options{Rules: DefaultRules(), Format: FormatMatchPoint, MatchPointThreshold: 50, NoFreeze: true})
	for _, row := range res.Rows {
		t.Logf("%s total=%d", row.TeamID, row.TotalPoints)
		for _, m := range row.Matches {
			t.Logf("  m%d place=%d pts=%d", m.MatchNumber, m.Placement, m.Points)
		}
	}
}

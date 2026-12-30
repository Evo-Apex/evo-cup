package service

// 波 P139 删队重排的黄金用例：23727 金属杯 #3 定稿——P20 已手动删完的
// 八张表 + 维护者核对过的名次清单。显式名次进、同序出；队分、逐局核对、
// 队伍核对全部对上定稿文件。

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/overstat"
	"github.com/YtMour/ApexNexus/backend/internal/scoring"
)

type reflowManifest struct {
	Event     string     `json:"event"`
	Orders    [][]string `json:"orders"`
	OrderHash string     `json:"order_hash"`
}

func parseGoldenFiles(t *testing.T) (*overstat.Match, []overstat.File) {
	t.Helper()
	names := []string{
		"csv/23727_1.csv", "csv/23727_2.csv", "csv/23727_3.csv",
		"csv/23727_4.csv", "csv/23727_5.csv", "csv/23727_6.csv",
		"csv/23727_overall.csv", "csv/23727_overall (1).csv",
	}
	files := make([]overstat.File, 0, len(names))
	for _, name := range names {
		raw, err := os.ReadFile("testdata/reflow23727/" + name)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, overstat.File{Name: name, Text: string(raw)})
	}
	match, _, err := overstat.Parse(files, false)
	if err != nil {
		t.Fatalf("Parse 定稿八张表：%v", err)
	}
	return match, files
}

func TestReflow23727(t *testing.T) {
	match, _ := parseGoldenFiles(t)
	raw, err := os.ReadFile("testdata/reflow23727/23727_名次清单.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest reflowManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Orders) != 6 {
		t.Fatalf("名次清单应 6 局，got %d", len(manifest.Orders))
	}

	result, err := ReflowMatch(match, ReflowRequest{Mode: "reflow", Orders: manifest.Orders})
	if err != nil {
		t.Fatalf("重排：%v", err)
	}

	// ① 名次清单同序进出。
	if len(result.Orders) != 6 {
		t.Fatalf("应 6 局，got %d", len(result.Orders))
	}
	for n := range manifest.Orders {
		if strings.Join(result.Orders[n], ",") != strings.Join(manifest.Orders[n], ",") {
			t.Fatalf("第 %d 局顺序不符：\n got %v\n want %v", n+1, result.Orders[n], manifest.Orders[n])
		}
	}

	// ② 队分定稿：CTG 75、CRG 72、LPG 56、AG 48；19 队。
	want := map[string]int{"CTG": 75, "CRG": 72, "LPG": 56, "AG": 48}
	if len(result.Match.Teams) != 19 {
		t.Fatalf("应 19 队，got %d", len(result.Match.Teams))
	}
	for _, team := range result.Match.Teams {
		if score, ok := want[team.Name]; ok && team.Score != score {
			t.Errorf("%s 队分应 %d，got %d", team.Name, score, team.Score)
		}
	}

	// ③ 114 条出场记录（6 局 × 19 队）。
	if len(result.Audit) != 114 {
		t.Fatalf("应 114 条逐局核对，got %d", len(result.Audit))
	}

	// ④ 19队递补明细.csv 全等（原名次、新名次、击杀、原分、新分、分差）。
	// 定稿目录是删完行的表——Parse 的逐局名次已是递补后名次；原始绝对名次
	// 在递补明细的「原名次」列里，合成 20 槽清单（P20 占空槽）再进引擎。
	auditRows := goldenRows(t, "19队递补明细.csv")
	orders := make([][]string, 6)
	for i := range orders {
		orders[i] = make([]string, 20)
	}
	for _, row := range auditRows[1:] {
		orders[atoi(row[0])-1][atoi(row[2])-1] = row[1]
	}
	resultB, err := ReflowMatch(match, ReflowRequest{Mode: "reflow", Orders: orders})
	if err != nil {
		t.Fatalf("重排（绝对名次）：%v", err)
	}
	if len(auditRows)-1 != len(resultB.Audit) {
		t.Fatalf("递补明细应 %d 行，got %d", len(resultB.Audit), len(auditRows)-1)
	}
	for i, row := range auditRows[1:] {
		got := resultB.Audit[i]
		wantTeam := row[1]
		if got.Team != wantTeam {
			t.Errorf("递补明细第 %d 行队名 %q want %q", i+1, got.Team, wantTeam)
		}
		if got.OldPlace != atoi(row[2]) || got.NewPlace != atoi(row[3]) {
			t.Errorf("递补明细第 %d 行名次不符：got %+v want %v", i+1, got, row)
		}
		if got.Kills != atoi(row[4]) || got.OldScore != atoi(row[5]) || got.NewScore != atoi(row[6]) || got.Delta != atoi(row[7]) {
			t.Errorf("递补明细第 %d 行不符：got %+v want %v", i+1, got, row)
		}
	}

	// ⑤ 队伍核对.csv：旧分、新分、总击杀、逐局名次。
	trows := goldenRows(t, "队伍核对.csv")
	byTeam := map[string]ReflowTeamSummary{}
	for _, row := range resultB.Summary {
		byTeam[row.Team] = row
	}
	for _, row := range trows[1:] {
		got, ok := byTeam[row[0]]
		if !ok {
			t.Errorf("队伍核对缺 %s", row[0])
			continue
		}
		if got.OldScore != atoi(row[1]) || got.NewScore != atoi(row[2]) || got.Kills != atoi(row[3]) {
			t.Errorf("队伍核对 %s 不符：got %+v want %v", row[0], got, row)
		}
		if strings.Join(intsToString(got.Ranks), ",") != row[4] {
			t.Errorf("队伍核对 %s 逐局名次 got %v want %s", row[0], got.Ranks, row[4])
		}
	}

	// ⑥ 58 名选手。
	if len(result.Match.Players) != 58 {
		t.Fatalf("应 58 名选手，got %d", len(result.Match.Players))
	}
}

// goldenRows 读定稿核对表：utf-8-sig 的 BOM 顶在引号前面，先 trim。
func goldenRows(t *testing.T, name string) [][]string {
	t.Helper()
	raw, err := os.ReadFile("testdata/reflow23727/" + name)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	rows, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// TestReflow23727Elo ELO 黄金：58 人的赛前分当 replay 起点，跑递补后的
// Match（权重 0.8、19 队、六局），逐人对「递补后复算」列——DreamY
// 2454.80 + 54.21 = 2509.01 是维护者核过的锚。
func TestReflow23727Elo(t *testing.T) {
	match, _ := parseGoldenFiles(t)
	result, err := ReflowMatch(match, ReflowRequest{Mode: "reflow", Orders: reflowGoldenOrders(t)})
	if err != nil {
		t.Fatal(err)
	}
	rows := goldenRows(t, "58人官网对账.csv")
	byName := map[string]overstat.Player{}
	for _, p := range result.Match.Players {
		byName[p.Name] = p
	}
	start := map[string]*eloState{}
	wants := map[string]float64{}
	posts := map[string]float64{}
	for _, row := range rows[1:] {
		p, ok := byName[row[1]]
		if !ok {
			t.Errorf("对账里的 %s（%s）不在重排名单", row[1], row[0])
			continue
		}
		pre, err := strconv.ParseFloat(strings.TrimPrefix(row[3], "+"), 64)
		if err != nil {
			t.Fatalf("赛前 Elo %q：%v", row[3], err)
		}
		delta, err := strconv.ParseFloat(strings.TrimPrefix(row[5], "+"), 64)
		if err != nil {
			t.Fatalf("递补后复算 %q：%v", row[5], err)
		}
		after, err := strconv.ParseFloat(row[8], 64)
		if err != nil {
			t.Fatalf("本地赛后 %q：%v", row[8], err)
		}
		start[p.ID] = &eloState{Rating: pre, Best: pre}
		wants[p.ID] = delta
		posts[p.ID] = after
	}
	if len(start) != 58 {
		t.Fatalf("应 58 人，got %d", len(start))
	}
	event := eloEvent{ID: "23727", Title: "Evo 金属杯 #3", At: time.Now(), Weight: 0.8, Match: result.Match}
	replay, err := replayFrom([]eloEvent{event}, map[string]string{}, start, scoring.DefaultEloParams())
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range replay.Changes {
		want, ok := wants[change.OverstatID]
		if !ok {
			continue
		}
		if d := change.Delta - want; d > 0.02 || d < -0.02 {
			t.Errorf("%s 变动应 %+.2f，got %+.2f（赛后 %.2f want %.2f）",
				change.Name, want, change.Delta, change.After.Rating, posts[change.OverstatID])
		}
	}
	// DreamY 的锚单拎一遍。
	for _, change := range replay.Changes {
		if change.Name != "DreamY" {
			continue
		}
		if d := change.After.Rating - 2509.01; d > 0.01 || d < -0.01 {
			t.Errorf("DreamY 赛后应 2509.01，got %.2f", change.After.Rating)
		}
	}
}

// reflowGoldenOrders 从 19队递补明细的「原名次」列合成 20 槽逐局清单。
func reflowGoldenOrders(t *testing.T) [][]string {
	t.Helper()
	rows := goldenRows(t, "19队递补明细.csv")
	orders := make([][]string, 6)
	for i := range orders {
		orders[i] = make([]string, 20)
	}
	for _, row := range rows[1:] {
		orders[atoi(row[0])-1][atoi(row[2])-1] = row[1]
	}
	return orders
}

func atoi(s string) int {
	n := 0
	for _, c := range strings.TrimSpace(s) {
		if c < '0' || c > '9' {
			continue
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func intsToString(xs []int) []string {
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		out = append(out, itoa(x))
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	digits := []byte{}
	for n > 0 {
		digits = append(digits, byte('0'+n%10))
		n /= 10
	}
	for i, j := 0, len(digits)-1; i < j; i, j = i+1, j-1 {
		digits[i], digits[j] = digits[j], digits[i]
	}
	if neg {
		return "-" + string(digits)
	}
	return string(digits)
}

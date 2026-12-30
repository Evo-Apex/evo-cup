package service

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/google/uuid"
)

const testProfiles = `[
 {"city":"SAPPORO","players":[
  {"athlete":1,"tag":"A","name":"old","games":8,"values":[0,0,0,0,0]},
  {"athlete":2,"tag":"B","name":"two","games":9,"values":[200,25,1,1,20]},
  {"athlete":3,"tag":"C","name":"three","games":10,"values":[400,25,1,1,40]},
  {"athlete":4,"tag":"D","name":"four","games":11,"values":[600,75,3,2,80]},
  {"athlete":5,"tag":"E","name":"five","games":12,"values":[800,100,4,2,100]}]},
 {"city":"PARIS","players":[
  {"athlete":1,"tag":"F","name":"new","games":12,"values":[500,50,1,0.5,75]},
  {"athlete":6,"tag":"G","name":"six","games":13,"values":[100,0,0,0,0]}]}
]`

func testProEvents(t *testing.T) []proEvent {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "profiles.json"), []byte(testProfiles), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "portraits"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "portraits", "1.webp"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	events, err := readProEvents(os.DirFS(dir))
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func TestProMatchRanking(t *testing.T) {
	events := testProEvents(t)
	values := proMetrics{500, 50, 1, 0.5, 75}
	if got := events[0].ranks(values); got != (proMetrics{0.625, 0.625, 0.375, 0.125, 0.625}) {
		t.Fatalf("分位未按本场排序或并列值未取平均：%v", got)
	}
	result := matchPros(events, 18, values)
	first := result.Candidates[0]
	if len(result.Candidates) != 5 || first.Athlete != 1 || first.City != "PARIS" || first.Name != "new" || first.Score != 100 || !first.HasPortrait {
		t.Fatalf("跨站按同一编号取最佳一站：%+v", result)
	}
	seen := map[int]bool{}
	for _, c := range result.Candidates {
		if seen[c.Athlete] || c.HasPortrait != (c.Athlete == 1) {
			t.Fatal("重复或缺图标记错误", c)
		}
		seen[c.Athlete] = true
		if c.Athlete == 3 {
			// 五个分位差为 1/8、2/8、0、2/8、1/8。
			if math.Abs(c.Score-100*(1-math.Sqrt(2.0/64))) > 1e-9 {
				t.Fatal(c.Score)
			}
		}
	}
	raw, err := json.Marshal(result)
	if err != nil || strings.Contains(string(raw), "old") || !strings.Contains(string(raw), `"hasPortrait":false`) {
		t.Fatal("只应输出候选数据", string(raw), err)
	}
}

func TestProMatchRejectsBrokenPack(t *testing.T) {
	dir := t.TempDir()
	if loadProEvents(os.DirFS(dir)) != nil {
		t.Fatal("缺包时应禁用匹配")
	}
	for _, s := range []string{"[]", "null", "{}", strings.Replace(testProfiles, "PARIS", "SAPPORO", 1),
		strings.Replace(testProfiles, `"athlete":2`, `"athlete":1`, 1),
		strings.Replace(testProfiles, "[0,0,0,0,0]", "[0,0,0,0]", 1),
		strings.Replace(testProfiles, "[0,0,0,0,0]", "[0,0,0,0,101]", 1),
		strings.Replace(testProfiles, "[0,0,0,0,0]", "[null,0,0,0,0]", 1),
		strings.Replace(testProfiles, `,"values":[0,0,0,0,0]`, "", 1)} {
		if err := os.WriteFile(filepath.Join(dir, "profiles.json"), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readProEvents(os.DirFS(dir)); err == nil {
			t.Fatal("误接受无效模板", s)
		}
	}
}

func TestProMatchCompleteRounds(t *testing.T) {
	events := testProEvents(t)
	zero, one, two, four, five, six, nine, damage := 0, 1, 2, 4, 5, 6, 9, 1000
	rounds := []proRound{
		{1, 1, &zero, &zero, &zero, &six, &zero}, // 真零值
		{2, 1, &nine, &one, nil, &five, &nine},   // 单局最高仍保留
		{3, 1, &two, &one, &damage, &six, &two},  // 参与超过全队击杀
		{4, 2, &two, &one, &damage, &six, &four}, // 绑定冲突
		{5, 1, &two, &one, &damage, nil, &four},  // 缺名次
	}
	if best, result := matchRounds(events, rounds); best != 9 || result != nil {
		t.Fatal(best, result)
	}
	rounds = append(rounds, proRound{6, 1, &two, &one, &damage, &five, &four})
	best, result := matchRounds(events, rounds)
	if best != 9 || result == nil || result.Games != 2 || result.Values != (proMetrics{500, 50, 1, 0.5, 75}) {
		t.Fatal(best, result)
	}
}

func TestProMatchPostgres(t *testing.T) {
	db := epTestDB(t)
	user := model.User{ID: uuid.NewString(), Username: "demo", Email: "test@example.invalid", Role: model.RolePlayer, PasswordHash: "disabled"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		if err := db.Create(&model.OverstatPlayer{OverstatID: id, UserID: user.ID}).Error; err != nil {
			t.Fatal(err)
		}
	}
	// 同一账号在两局分别换号，第三局同时出场。第四局缺失个人伤害，不能被当成零。
	const raw = `{"players":[{"id":"a","games":3,"kills":12,"assists":1,"damage":1500},{"id":"b","games":2,"kills":0,"assists":0,"damage":0}],
 "games":[
 {"number":1,"players":[{"id":"a","team":"X","kills":2,"assists":1,"damage":1000}],"teams":[{"name":"Y","kills":0,"placement":10},{"name":"X","kills":4,"placement":5}]},
 {"number":2,"players":[{"id":"b","team":"Y","kills":0,"assists":0,"damage":0}],"teams":[{"name":"Y","kills":0,"placement":6}]},
 {"number":3,"players":[{"id":"a","team":"X","kills":9,"assists":0,"damage":500},{"id":"b","team":"Y","kills":0,"assists":0,"damage":0}],"teams":[{"name":"X","kills":9,"placement":1},{"name":"Y","kills":0,"placement":2}]},
 {"number":4,"players":[{"id":"a","team":"X","kills":1,"assists":0}],"teams":[{"name":"X","kills":1,"placement":1}]}
 ]}`
	if err := db.Exec(`INSERT INTO overstat_imports (id,title,data,final,elo_enabled) VALUES (?, 'demo', ?::jsonb, true, true)`, uuid.NewString(), raw).Error; err != nil {
		t.Fatal(err)
	}
	svc := &Service{DB: db}
	original, err := svc.PlayerProfile(user.ID)
	if err != nil || original.ProMatch != nil || original.Stats.BestKills != 9 {
		t.Fatal(original, err)
	}
	svc.proEvents = testProEvents(t)
	profile, err := svc.PlayerProfile(user.ID)
	if err != nil || profile.Stats != original.Stats || profile.ProMatch == nil || profile.ProMatch.Games != 2 || profile.ProMatch.Values != (proMetrics{500, 50, 1, 0.5, 75}) {
		t.Fatal(profile, err)
	}
}

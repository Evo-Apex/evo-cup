package service

import (
	"os"
	"strings"
	"testing"

	"github.com/YtMour/ApexNexus/backend/internal/database"
	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/google/uuid"
)

// 波 P128 本地冒烟：dev 库真种子赛事，未绑定 → 勾跳过 → 确认到账。
func TestEPDevSmoke(t *testing.T) {
	dsn := os.Getenv("EP_DEV_DATABASE_URL")
	if dsn == "" {
		t.Skip("未指定 EP_DEV_DATABASE_URL")
	}
	db, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: db}
	mk := func(role model.Role) *model.User {
		id := uuid.NewString()
		u := &model.User{ID: id, Username: "smoke-" + id[:8], Role: role, Email: id + "@example.invalid", PasswordHash: "disabled"}
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
		return u
	}
	purge := func() {
		// 流水三张表是语句级 append-only 触发器，冒烟清理先摘触发器再删。
		for table, trigger := range map[string]string{
			"ep_entries":     "ep_entries_append_only",
			"ep_settlements": "ep_settlements_append_only",
			"ep_sources":     "ep_sources_append_only",
		} {
			db.Exec("ALTER TABLE " + table + " DISABLE TRIGGER " + trigger)
		}
		db.Exec("DELETE FROM ep_entries WHERE user_id IN (SELECT id FROM users WHERE username LIKE 'smoke-%' OR username LIKE 'ep_demo_%')")
		db.Exec("DELETE FROM ep_settlements WHERE tournament_id IN (SELECT id FROM tournaments WHERE title LIKE '周六赛点制训练赛 · EP 演示')")
		db.Exec("DELETE FROM ep_sources WHERE tournament_id IN (SELECT id FROM tournaments WHERE title LIKE '周六赛点制训练赛 · EP 演示')")
		// 赛事先删会让 sources 留孤儿，指纹撞「已在别场发放」——孤儿一并清。
		db.Exec("DELETE FROM ep_sources WHERE NOT EXISTS (SELECT 1 FROM tournaments t WHERE t.id = ep_sources.tournament_id)")
		for table, trigger := range map[string]string{
			"ep_entries":     "ep_entries_append_only",
			"ep_settlements": "ep_settlements_append_only",
			"ep_sources":     "ep_sources_append_only",
		} {
			db.Exec("ALTER TABLE " + table + " ENABLE TRIGGER " + trigger)
		}
		db.Exec("DELETE FROM notifications WHERE user_id IN (SELECT id FROM users WHERE username LIKE 'smoke-%' OR username LIKE 'ep_demo_%')")
		db.Exec("DELETE FROM ep_accounts WHERE user_id IN (SELECT id FROM users WHERE username LIKE 'smoke-%' OR username LIKE 'ep_demo_%')")
		db.Exec("DELETE FROM overstat_players WHERE overstat_id LIKE '99000100%' OR user_id IN (SELECT id FROM users WHERE username LIKE 'smoke-%' OR username LIKE 'ep_demo_%')")
		db.Exec("DELETE FROM overstat_imports WHERE tournament_id IN (SELECT id FROM tournaments WHERE title LIKE '周六赛点制训练赛 · EP 演示')")
		db.Exec("DELETE FROM registrations WHERE tournament_id IN (SELECT id FROM tournaments WHERE title LIKE '周六赛点制训练赛 · EP 演示')")
		db.Exec("DELETE FROM match_results WHERE tournament_id IN (SELECT id FROM tournaments WHERE title LIKE '周六赛点制训练赛 · EP 演示')")
		db.Exec("DELETE FROM matches WHERE tournament_id IN (SELECT id FROM tournaments WHERE title LIKE '周六赛点制训练赛 · EP 演示')")
		db.Exec("DELETE FROM teams WHERE name IN ('碧空信标','寒锋') AND NOT EXISTS (SELECT 1 FROM registrations r WHERE r.team_id = teams.id)")
		db.Exec("DELETE FROM tournaments WHERE title LIKE '周六赛点制训练赛 · EP 演示'")
		db.Exec("DELETE FROM users WHERE username LIKE 'smoke-%' OR username LIKE 'ep_demo_%'")
	}
	defer purge()
	purge()
	admin, player := mk(model.RoleAdmin), mk(model.RolePlayer)
	id, err := SeedEPDemoTournament(s, player.ID)
	if err != nil {
		t.Fatal(err)
	}

	p, err := s.PreviewEP(admin, id, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("首轮：rows=%d canConfirm=%v profile=%s bases=%v", len(p.Rows), p.CanConfirm, p.Profile, p.Bases)
	if err := db.Exec("UPDATE overstat_players SET user_id=NULL WHERE overstat_id='9900010000'").Error; err != nil {
		t.Fatal(err)
	}
	blocked, err := s.PreviewEP(admin, id, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if blocked.CanConfirm || len(blocked.Issues) == 0 {
		t.Fatalf("未绑定应拦下：%+v", blocked.Issues)
	}
	key := ""
	for _, i := range blocked.Issues {
		t.Logf("问题 key=%q text=%s", i.Key, i.Text)
		if strings.HasPrefix(i.Key, "bind:") {
			key = i.Key
		}
	}
	waived, err := s.PreviewEP(admin, id, nil, []string{key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("跳过后：rows=%d canConfirm=%v issues=%d notes=%v", len(waived.Rows), waived.CanConfirm, len(waived.Issues), waived.Notes)
	if !waived.CanConfirm || len(waived.Issues) > 0 {
		t.Fatal("跳过后应可确认")
	}
	// 无原因应 400。
	if _, err := s.ConfirmEP(admin, id, EPConfirmation{Token: waived.Token, Waived: []string{key}}); err == nil {
		t.Fatal("跳过须填原因")
	}
	res, err := s.ConfirmEP(admin, id, EPConfirmation{Token: waived.Token, Waived: []string{key}, Reason: "冒烟：跳过未绑定"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Revision != 1 || len(res.Waived) != 1 {
		t.Fatalf("快照应有 1 项跳过：%+v", res.Waived)
	}
	// 被跳过的正是 player 自己：流水 0 条是对的，剩下六人才有钱。
	var entries int64
	db.Model(&model.EPEntry{}).Where("reference = ?", id).Count(&entries)
	if entries != int64(len(waived.Rows)) {
		t.Fatalf("应落 %d 条流水，实际 %d", len(waived.Rows), entries)
	}
	w, err := s.EPHistory(admin, waived.Rows[0].UserID, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if w.Available <= 0 || w.Total != 1 {
		t.Fatalf("在场玩家流水不符：%+v", w)
	}
	self, err := s.EPHistory(admin, player.ID, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if self.Total != 0 || self.Available != 0 {
		t.Fatalf("被跳过者不应有流水：%+v", self)
	}
	// 手动发放挂赛事名。
	events, err := s.EPEvents(admin)
	if err != nil {
		t.Fatal(err)
	}
	title := ""
	for _, e := range events {
		if e.ID == id {
			title = e.Title
		}
	}
	if title == "" {
		t.Fatal("赛事列表里找不到冒烟赛事")
	}
	if _, err := s.AdjustEP(admin, EPAdjustment{UserID: player.ID, RequestID: uuid.NewString(), Delta: 10, Reason: "冒烟补发", TournamentID: id}); err != nil {
		t.Fatal(err)
	}
	adj, err := s.EPHistory(admin, player.ID, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	wantPrefix := "「" + title + "」手动发放："
	if !strings.HasPrefix(adj.Items[0].Reason, wantPrefix) {
		t.Fatalf("流水原因前缀应为 %s，实际 %s", wantPrefix, adj.Items[0].Reason)
	}
	if adj.Available != 10 {
		t.Fatalf("手动发放余额不符：%d", adj.Available)
	}
	t.Logf("手动发放流水：%s", adj.Items[0].Reason)
}
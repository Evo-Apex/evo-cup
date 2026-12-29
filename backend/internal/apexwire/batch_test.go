package apexwire

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func nameEdit(id int, name string) TeamEdit { return TeamEdit{TeamID: id, Name: &name} }
func pointEdit(id, n int) TeamEdit          { return TeamEdit{TeamID: id, SpawnPoint: &n} }

func TestSetTeamsWindowAndPacing(t *testing.T) {
	c, g := pair(t, Options{Pipeline: true, Interval: time.Millisecond, TeamInterval: 3 * time.Millisecond})
	edits := make([]TeamEdit, MaxTeamEdits)
	for i := range edits {
		edits[i] = pointEdit(i+2, i+1)
	}
	ctx := t.Context()
	start := time.Now()
	done := async(func() error { return c.SetTeams(ctx, edits) })
	for i := range edits {
		if i == maxInFlight {
			time.Sleep(28 * time.Millisecond)
			if s := c.Status(); s.Sent != maxInFlight || s.Matched != 0 {
				t.Fatal("突破待应答窗口")
			}
			for range maxInFlight {
				g.send(`{"success":true}`)
			}
		}
		g.want(fmt.Sprintf(`{"withAck":true,"customMatch_SetSpawnPoint":{"teamId":%d,"spawnPoint":%d}}`, i+2, i+1))
		if i >= maxInFlight {
			g.send(`{"success":true}`)
		}
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 57*time.Millisecond || c.Status().Matched != 20 {
		t.Fatal("未遵守队伍写入间隔或匹配数有误")
	}
	c.SlowTeamWrites()
	if c.Status().TeamIntervalMS != 28 || c.opts.Interval != time.Millisecond {
		t.Fatal("读写间隔应相互独立")
	}
	for range 20 {
		c.SlowTeamWrites()
	}
	if c.Status().TeamIntervalMS != 300 {
		t.Fatal("间隔超出上限")
	}
}

func TestSetTeamsValidatesEntireBatch(t *testing.T) {
	c, _ := pair(t, Options{Interval: time.Millisecond, Timeout: 100 * time.Millisecond})
	name, point := "safe", 1
	first := nameEdit(2, name)
	for _, invalid := range []TeamEdit{
		{TeamID: 2}, {TeamID: 2, Name: &name, SpawnPoint: &point},
		nameEdit(1, "observer"), nameEdit(22, "too-far"), nameEdit(2, " \n"), nameEdit(4, strings.Repeat("队", 17)),
		pointEdit(1, 1), pointEdit(22, 0), pointEdit(2, -2),
	} {
		if err := c.SetTeams(t.Context(), []TeamEdit{first, invalid}); !errors.Is(err, errInvalid) {
			t.Fatal("非法批次未在首条发出前被拒绝", err)
		}
	}
	tooMany := make([]TeamEdit, MaxTeamEdits+1)
	for i := range tooMany {
		tooMany[i] = nameEdit(i+2, "test")
	}
	for _, edits := range [][]TeamEdit{nil, {}, tooMany} {
		if err := c.SetTeams(t.Context(), edits); !errors.Is(err, errInvalid) {
			t.Fatal("批次数量未受限")
		}
	}
	if c.Status().Sent != 0 {
		t.Fatal("非法批次发生部分写入")
	}
}

func TestSetTeamsPipelinesTenFramesAndExcludesOtherOperations(t *testing.T) {
	const interval = 4 * time.Millisecond
	c, g := pair(t, Options{Interval: interval, PSK: "test-only"})
	edits := make([]TeamEdit, 10)
	for i := 0; i < 5; i++ {
		edits[i*2] = nameEdit(i+2, fmt.Sprintf("Evo%d", i))
		edits[i*2+1] = pointEdit(i+2, i-1)
	}
	start := time.Now()
	batch := async(func() error { return c.SetTeams(t.Context(), edits) })
	g.want(`{"withAck":true,"preSharedKey":"test-only","customMatch_SetTeamName":{"teamId":2,"teamName":"Evo0"}}`)
	// 在全部 10 帧发完之前不回复任何 ACK，另一项操作只能在本批收齐后发出。
	single := async(func() error { return c.SetTeamName(t.Context(), 21, "after") })
	for i := 0; i < 5; i++ {
		if i != 0 {
			g.want(fmt.Sprintf(`{"withAck":true,"preSharedKey":"test-only","customMatch_SetTeamName":{"teamId":%d,"teamName":"Evo%d"}}`, i+2, i))
		}
		g.want(fmt.Sprintf(`{"withAck":true,"preSharedKey":"test-only","customMatch_SetSpawnPoint":{"teamId":%d,"spawnPoint":%d}}`, i+2, i-1))
	}
	if time.Since(start) < interval*9 || c.Status().Sent != 10 {
		t.Fatal("指令间隔不足或有其他请求插入")
	}
	for range 9 {
		g.send(`{"success":true}`)
	}
	g.send(`{"gameMessage":{"response":{"success":true,"result":{"@type":"rtech.liveapi.RequestStatus"}}}}`)
	if err := wait(t, batch); err != nil {
		t.Fatal(err)
	}
	g.want(`{"withAck":true,"preSharedKey":"test-only","customMatch_SetTeamName":{"teamId":21,"teamName":"after"}}`)
	g.send(`{"success":true}`)
	if err := wait(t, single); err != nil {
		t.Fatal(err)
	}
	if s := c.Status(); s.Sent != 11 || s.Matched != 11 || s.LastCommand != "SetTeamName" {
		t.Fatal(s)
	}
}

func TestSetTeamsIgnoresDuplicateAndUnrelatedReplies(t *testing.T) {
	c, g := pair(t, Options{Interval: 80 * time.Millisecond})
	done := async(func() error {
		return c.SetTeams(t.Context(), []TeamEdit{nameEdit(2, "Evo"), nameEdit(21, "")})
	})
	g.want(nameRequest)
	g.send(`[{"success":true},{"success":true},{"success":true}]`)
	g.want(`{"withAck":true,"customMatch_SetTeamName":{"teamId":21,"teamName":""}}`)
	g.send(`[{"teams":[{"id":2}]},{"category":"playerConnected","success":true},{"success":true,"result":{"legends":[]}},
		{"success":true,"customMatch_SetTeamName":{}},{"success":true,"result":{"unknown":1}},{"category":"init","apiVersion":{"majorNum":2,"minorNum":4}}]`)
	until(t, func() bool { return c.Status().Version == "LiveAPI 2.4" })
	if s := c.Status(); s.Matched != 1 || s.Sent != 2 {
		t.Fatal("重复或伪造的 ACK 抵扣了另一条指令", s)
	}
	g.send(`{"success":true,"result":{"@type":"rtech.liveapi.CustomMatch_LobbyPlayers","teams":[{"id":21}]}}`)
	if err := wait(t, done); err != nil || c.Status().Matched != 2 {
		t.Fatal(err)
	}
}

func TestSetTeamsRejectStopsAndDrainsBeforeNextWrite(t *testing.T) {
	c, g := pair(t, Options{Interval: 70 * time.Millisecond})
	done := async(func() error {
		return c.SetTeams(t.Context(), []TeamEdit{nameEdit(2, "Evo"), pointEdit(2, 1), nameEdit(3, "never")})
	})
	g.want(nameRequest)
	g.want(`{"withAck":true,"customMatch_SetSpawnPoint":{"teamId":2,"spawnPoint":1}}`)
	g.send(`{"success":false,"result":{"status":"admin PRIVATE"}}`)
	until(t, func() bool { return c.Status().Matched == 1 })
	next := async(func() error { return c.SetTeamName(t.Context(), 2, "Evo") })
	select {
	case <-done:
		t.Fatal("另一条在途指令尚未应答，批次不应退出")
	case <-time.After(100 * time.Millisecond):
	}
	if c.Status().Sent != 2 {
		t.Fatal("拒绝后继续发包或释放了独占锁")
	}
	g.send(`{"success":true}`)
	if err := wait(t, done); err == nil || !strings.Contains(err.Error(), "权限") || strings.Contains(err.Error(), "PRIVATE") {
		t.Fatal("批次未返回脱敏后的拒绝原因")
	}
	g.want(nameRequest)
	g.send(`{"success":false,"status":"invalid request"}`)
	if err := wait(t, next); err == nil || !strings.Contains(err.Error(), "解析") {
		t.Fatal("迟到的 ACK 被下一次写入错误消费")
	}
}

func TestSetTeamsInterrupted(t *testing.T) {
	for _, event := range []string{"timeout", "reject-timeout", "cancel", "match", "disconnect"} {
		t.Run(event, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			opts := Options{Interval: 300 * time.Millisecond, Timeout: 100 * time.Millisecond}
			if event == "reject-timeout" {
				opts.Interval = time.Millisecond
			}
			c, g := pair(t, opts)
			done := async(func() error { return c.SetTeams(ctx, []TeamEdit{nameEdit(2, "Evo"), pointEdit(2, 0)}) })
			g.want(nameRequest)
			want, sent := ErrTimeout, uint64(1)
			switch event {
			case "reject-timeout":
				g.want(`{"withAck":true,"customMatch_SetSpawnPoint":{"teamId":2,"spawnPoint":0}}`)
				g.send(`{"success":false}`)
				sent = 2
			case "cancel":
				cancel()
				want = context.Canceled
			case "match":
				g.send(`[{"success":true},{"category":"matchSetup"}]`)
				want = ErrInGame
			case "disconnect":
				_ = g.Close()
				want = ErrClosed
			}
			if err := wait(t, done); !errors.Is(err, want) || c.Status().Sent != sent {
				t.Fatalf("期望 %v，实际 %v，发出 %d 条", want, err, c.Status().Sent)
			}
			if event == "match" {
				if !c.Status().InGame || !errors.Is(c.SetTeams(ctx, []TeamEdit{nameEdit(2, "never")}), ErrInGame) {
					t.Fatal("进局后错误解锁")
				}
			} else {
				wait(t, c.Done())
			}
		})
	}
}

func TestSetTeamsRejectOverridesExtraSuccess(t *testing.T) {
	c, g := pair(t, Options{Interval: 100 * time.Millisecond})
	done := async(func() error {
		return c.SetTeams(t.Context(), []TeamEdit{nameEdit(2, "Evo"), pointEdit(2, 1)})
	})
	g.want(nameRequest)
	g.send(`[{"success":true},{"success":false,"status":"permission"}]`)
	if err := wait(t, done); err == nil || c.Status().Sent != 1 || c.Status().Matched != 1 {
		t.Fatal("同一帧的额外拒绝未能停止后续写入")
	}
}

func TestSetTeamsBeforePipelinedRead(t *testing.T) {
	c, g := pair(t, Options{Interval: time.Millisecond, Pipeline: true})
	edit := async(func() error { return c.SetTeams(t.Context(), []TeamEdit{nameEdit(2, "Evo")}) })
	g.want(nameRequest)
	read := async(func() error {
		room, err := c.Read(t.Context())
		if err == nil && (len(room.Teams) != 1 || room.Teams[0].Name != "unchanged") {
			return errors.New("用写入 ACK 代替了实际回读")
		}
		return err
	})
	g.send(`{"success":true,"result":{}}`)
	if err := wait(t, edit); err != nil {
		t.Fatal(err)
	}
	g.want(settingsRequest)
	g.want(legendRequest)
	g.want(lobbyRequest)
	g.send(`[{"success":true},{"success":true},{"teams":[{"id":2,"name":"unchanged"}]},
		{"legends":[{"reference":"crypto"}]},{"playlistName":"des_new_spawn_pm"}]`)
	if err := wait(t, read); err != nil || c.Status().Matched != 4 {
		t.Fatal("批次结束后的完整回读失败", err)
	}
}

package apexcontrol

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/YtMour/ApexNexus/backend/internal/apexrules"
	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
)

func beginJob(t *testing.T, h *Hub, action string, cfg Config) (*Session, <-chan Job) {
	t.Helper()
	start := h.Session(clientID)
	result := make(chan Job, 1)
	s, err := h.Start(clientID, start.Ticket, eventID, action, cfg, func(job Job) { result <- job })
	if err != nil || s == nil || s.Job == nil || s.Job.State != "running" || !s.Busy || s.Ticket == start.Ticket {
		t.Fatal("未领取独占操作票据", err)
	}
	return s, result
}

func runJob(t *testing.T, h *Hub, action string, cfg Config, state string) *Session {
	t.Helper()
	running, result := beginJob(t, h, action, cfg)
	j := await(t, result)
	s := h.Session(clientID)
	if j.State != state || j.Action != action || j.ID != running.Job.ID || j.Game != cfg.Game ||
		s == nil || s.Busy || s.Ticket == running.Ticket || s.Job == nil || *s.Job != j {
		t.Fatalf("操作期望 %s，实际 %+v", state, j)
	}
	return s
}

func namesConfig() Config {
	return Config{Scope: Names, Game: 1, Slots: []Slot{
		{Slot: 1, Name: "甲队"}, {Slot: 2, Name: "乙队"}, {Slot: 3, Name: "丙队"},
	}}
}

func TestProgressPublishesOnlyVerifiedChanges(t *testing.T) {
	g := newGame("private-room")
	h := boundHub(t, g, "test")
	g.block = 4 // 绑定、前置核对、第 1 队读回完成，第 2 队仍在等回复。
	started, done := beginJob(t, h, "apply", namesConfig())
	await(t, g.entered)
	v := h.Session(clientID)
	close(g.resume)
	if v == nil || !v.Busy || v.Undo || v.Ticket != started.Ticket || v.Room == nil || v.Room.Token != "" ||
		v.Room.Teams[0].Name != "甲队" || v.Room.Teams[1].Name != "" || v.Job.Done != 1 {
		t.Fatal("当前进度应只反映第一个已由游戏确认的队名")
	}
	if j := await(t, done); j.State != "done" || !h.Session(clientID).Undo {
		t.Fatal("中途更新读回不能影响后续任务或还原点")
	}
}

func TestFullRoomApplyAndRestore(t *testing.T) {
	for _, mode := range []string{"test", "live"} {
		t.Run(mode, func(t *testing.T) {
			g := newGame("sim")
			g.room.Legends[3].Banned = true
			g.room.Teams[19].SpawnPoint = -1
			if mode == "live" {
				g.room.Players = 61
				for i := range g.room.Teams {
					g.room.Teams[i].Players = 3
				}
			}
			before, _ := g.Read(t.Context())
			h := boundHub(t, g, mode)
			m, ok := apexrules.FindMap(storm)
			if !ok || len(m.Spots) < 20 {
				t.Fatal("缺少风暴点目录")
			}
			cfg := Config{Scope: All, Game: 4, Playlist: storm, Bans: []string{"mad_maggie", "crypto", "pathfinder"}}
			// 故意倒序，以检查真实队位映射与网站数组下标无关。
			for i := 20; i > 0; i-- {
				cfg.Slots = append(cfg.Slots, Slot{Slot: i, Name: fmt.Sprintf("EVO-%02d", i), Spots: map[string]string{storm: m.Spots[i-1].ID}})
			}
			s := runJob(t, h, "apply", cfg, "done")
			if !s.Undo || s.Job.Done != 42 || s.Job.Total != 42 || len(g.writes) != 42 ||
				g.writes[0].kind != "map" || g.writes[41].kind != "ban" {
				t.Fatal("整房应包含一次切图、20 队队名和落点、一次整表禁用")
			}
			if !slices.Equal(g.writes[41].refs, []string{"CRYPTO", "MadMaggie", "test_path"}) {
				t.Fatal("未使用游戏原始引用替换整份禁用名单")
			}
			for i := range 20 {
				tm := g.room.Teams[i]
				if tm.ID != i+2 || tm.Name != fmt.Sprintf("EVO-%02d", i+1) || tm.SpawnPoint != i+1 ||
					tm.Players != before.Teams[i].Players || tm != s.Room.Teams[i] {
					t.Fatalf("第 %d 队实际读回与目标不匹配", i+1)
				}
			}
			want := before.Settings
			want.PlaylistName = storm
			if !reflect.DeepEqual(g.room.Settings, want) {
				t.Fatal("切图改变了其他房间开关")
			}
			s = runJob(t, h, "restore", Config{}, "done")
			if !reflect.DeepEqual(g.room, before) || s.Undo || len(g.writes) != 84 {
				t.Fatal("未完整恢复队名、地图、禁用、0 和 -1")
			}
			if _, err := h.Start(clientID, s.Ticket, eventID, "restore", Config{}, nil); err == nil {
				t.Fatal("还原点被重复使用")
			}
		})
	}
}

func TestSwapReleasesBeforeReassignment(t *testing.T) {
	g := newGame("sim")
	g.room.Teams[0].SpawnPoint, g.room.Teams[1].SpawnPoint = 1, 2
	h := boundHub(t, g, "test")
	cfg := Config{Scope: Drops, Game: 1, Playlist: world, Slots: []Slot{
		{Slot: 2, Spots: map[string]string{world: "skyhook-east"}},
		{Slot: 1, Spots: map[string]string{world: "skyhook-west"}},
	}}
	runJob(t, h, "apply", cfg, "done")
	want := []gameWrite{
		{kind: "point", id: 2, n: -1}, {kind: "point", id: 3, n: -1},
		{kind: "point", id: 2, n: 2}, {kind: "point", id: 3, n: 1},
	}
	if !reflect.DeepEqual(g.writes, want) {
		t.Fatalf("交换点位顺序异常 %+v", g.writes)
	}
	runJob(t, h, "restore", Config{}, "done")
	if g.room.Teams[0].SpawnPoint != 1 || g.room.Teams[1].SpawnPoint != 2 {
		t.Fatal("互换后未恢复原落点")
	}
}

func TestGuardSingleObserverAndLiveRoster(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		players    int
		team       int
	}{
		{"read-only", "read", 1, 0}, {"extra-observer", "test", 2, 0}, {"playing-admin", "test", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGame("sim")
			g.room.Players, g.room.Teams[0].Players = tc.players, tc.team
			h := boundHub(t, g, tc.mode)
			if _, err := h.Start(clientID, h.Session(clientID).Ticket, eventID, "apply", namesConfig(), nil); err == nil || len(g.writes) != 0 {
				t.Fatal("不安全的房间获准写入")
			}
		})
	}
	for _, tc := range []struct {
		name, mode string
		joinOnRead int
		wantWrites int
	}{
		{"before-write", "test", 2, 0}, {"mid-write", "test", 3, 1}, {"live-slot-changed", "live", 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGame("sim")
			g.onRead = func(g *fakeGame, n int) {
				if n == tc.joinOnRead {
					g.room.Players++
					if tc.mode == "live" {
						g.room.Teams[0].Players++
					}
				}
			}
			h := boundHub(t, g, tc.mode)
			runJob(t, h, "apply", namesConfig(), "failed")
			if len(g.writes) != tc.wantWrites {
				t.Fatal("人员变化后继续发送了请求")
			}
		})
	}
}

func TestWriteFailureStopsAndRestoreChecksObservedState(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*fakeGame)
		done int
	}{
		{"rejected", func(g *fakeGame) { g.fail = 2 }, 1},
		{"ack-without-change", func(g *fakeGame) { g.miss = 2 }, 1},
		{"applied-before-error", func(g *fakeGame) { g.lateErr = 2 }, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGame("sim")
			tc.set(g)
			h := boundHub(t, g, "test")
			s := runJob(t, h, "apply", namesConfig(), "failed")
			if !s.Undo || len(g.writes) != 2 || g.room.Teams[0].Name != "甲队" || g.room.Teams[2].Name != "" {
				t.Fatal("部分写入后未保留安全还原点，或继续写了第三队")
			}
			runJob(t, h, "restore", Config{}, "done")
			if len(g.writes) != 2+tc.done || g.room.Teams[0].Name != "" || g.room.Teams[1].Name != "" {
				t.Fatal("应只还原已实际生效的改动")
			}
		})
	}
}

func TestRestoreWillNotOverwriteExternalChanges(t *testing.T) {
	g := newGame("sim")
	h := boundHub(t, g, "test")
	runJob(t, h, "apply", namesConfig(), "done")
	g.room.Teams[1].Name = "其他管理员"
	s := runJob(t, h, "restore", Config{}, "failed")
	if len(g.writes) != 3 || g.room.Teams[1].Name != "其他管理员" || s.Undo {
		t.Fatal("检测到第三方修改后不能继续用旧还原点")
	}
}

func TestNoOpDoesNotReplayOrReplaceRestorePoint(t *testing.T) {
	g := newGame("sim")
	h := boundHub(t, g, "test")
	runJob(t, h, "apply", namesConfig(), "done")
	s := runJob(t, h, "apply", namesConfig(), "done")
	if len(g.writes) != 3 || s.Job.Total != 0 || !s.Undo {
		t.Fatal("相同配置不应重复写入或覆盖原还原点")
	}
	runJob(t, h, "restore", Config{}, "done")
	if len(g.writes) != 6 || g.room.Teams[0].Name != "" {
		t.Fatal("重复核对后未能还原到最初配置")
	}
}

func TestLiveMismatchStopsAtFirstCheckpoint(t *testing.T) {
	g := newGame("sim")
	g.miss = 2
	h := boundHub(t, g, "live")
	cfg := namesConfig()
	for i := 4; i <= 10; i++ {
		cfg.Slots = append(cfg.Slots, Slot{Slot: i, Name: fmt.Sprintf("Evo%d", i)})
	}
	s := runJob(t, h, "apply", cfg, "failed")
	if len(g.writes) > 4 || len(g.writes) < 2 || g.room.Teams[1].Name != "" {
		t.Fatal("正式模式未在首个四条指令核对点发现漏写")
	}
	// 批次中有一条未落地时，真实状态可能既不是原值，也不是已发送的目标值。
	// 不能凭旧目标继续覆盖。还原请求至多再读一次确认。
	if s.Undo && len(g.writes) > 2 {
		count := len(g.writes)
		runJob(t, h, "restore", Config{}, "failed")
		if len(g.writes) != count {
			t.Fatal("实际房间与两种预期都不匹配，仍强制还原")
		}
	}
}

func TestMapReversionBeforeSecondReadStopsDrops(t *testing.T) {
	g := newGame("sim")
	g.onRead = func(g *fakeGame, n int) {
		if n == 4 { // 首次绑定、推送前核对、首次切图回读之后
			g.room.Settings.PlaylistName = world
		}
	}
	h := boundHub(t, g, "test")
	cfg := Config{Scope: Drops, Game: 1, Playlist: storm, Slots: []Slot{{Slot: 1, Spots: map[string]string{storm: "checkpoint"}}}}
	s := runJob(t, h, "apply", cfg, "failed")
	if len(g.writes) != 1 || g.writes[0].kind != "map" || s.Room.Settings.PlaylistName != world {
		t.Fatal("切图短暂生效后回退，仍向错误地图写入了落点")
	}
}

func TestOperationStopsOnCancellationGameStartAndRoomChange(t *testing.T) {
	for _, event := range []string{"cancel", "match", "room", "disconnect"} {
		t.Run(event, func(t *testing.T) {
			g := newGame("sim")
			g.block = 3 // 在第一队写完、回读尚未完成时触发事件
			h := boundHub(t, g, "test")
			cfg := namesConfig()
			old := h.Session(clientID).Ticket
			s, result := beginJob(t, h, "apply", cfg)
			await(t, g.entered)
			if _, err := h.Start(clientID, old, eventID, "apply", cfg, nil); !errors.Is(err, ErrStale) {
				t.Fatal("旧票据可重复推送")
			}
			if _, err := h.Start(clientID, s.Ticket, eventID, "apply", cfg, nil); !errors.Is(err, ErrBusy) {
				t.Fatal("同一连接可并行推送")
			}
			if err := h.Unbind(clientID, s.Ticket); !errors.Is(err, ErrBusy) {
				t.Fatal("推送中允许解绑")
			}
			switch event {
			case "cancel":
				if err := h.Stop(clientID, s.Ticket, "other"); !errors.Is(err, ErrStale) {
					t.Fatal("错误任务编号能停止当前操作")
				}
				if err := h.Stop(clientID, s.Ticket, s.Job.ID); err != nil {
					t.Fatal(err)
				}
			case "match":
				g.mu.Lock()
				g.status.Epoch++
				g.status.InGame = true
				g.mu.Unlock()
			case "room":
				g.room.Token = "new-room"
			case "disconnect":
				h.Disconnect(clientID)
				attachClient(t, h, clientID, newGame("sim"))
			}
			if event != "cancel" {
				close(g.resume)
			}
			if j := await(t, result); j.State != "failed" || len(g.writes) != 1 {
				t.Fatalf("中断后仍继续写入 %+v", j)
			}
			current := h.Session(clientID)
			switch event {
			case "match":
				if current.Room != nil || current.Undo {
					t.Fatal("进局后不应暴露可恢复的旧快照")
				}
				g.mu.Lock()
				g.status.InGame = false
				g.mu.Unlock()
				if _, err := h.Start(clientID, current.Ticket, eventID, "apply", cfg, nil); !errors.Is(err, apexwire.ErrInGame) {
					t.Fatal("没有重新读取就使用了上局房间")
				}
				if bindClient(t, h, clientID, eventID).Undo {
					t.Fatal("进局后仍可还原上局推送")
				}
			case "room":
				if current.Bound != "" || current.Undo {
					t.Fatal("更换房间后仍保留绑定或还原点")
				}
			case "disconnect":
				if current.Bound != "" || current.Job != nil || current.Room != nil {
					t.Fatal("旧任务污染了重连后的新会话")
				}
			}
		})
	}
}

func TestStartFreezesApprovedConfig(t *testing.T) {
	g := newGame("sim")
	g.block = 2
	h := boundHub(t, g, "test")
	cfg := Config{
		Scope: All, Playlist: world, Game: 1, Bans: []string{"crypto"},
		Slots: []Slot{{Slot: 1, Name: "已确认", Spots: map[string]string{world: "skyhook-east"}}},
	}
	_, result := beginJob(t, h, "apply", cfg)
	await(t, g.entered)
	// 调用者在预检通过后编辑下一份草稿，不能影响已经领取票据的异步任务。
	cfg.Slots[0].Name = "新草稿"
	cfg.Slots[0].Spots[world] = "skyhook-west"
	cfg.Bans[0] = "wraith"
	close(g.resume)
	job := await(t, result)
	if job.State != "done" || g.room.Teams[0].Name != "已确认" || g.room.Teams[0].SpawnPoint != 1 ||
		!g.room.Legends[1].Banned || g.room.Legends[3].Banned {
		t.Fatal("异步操作使用了审批后改动的队名、落点或禁用配置")
	}
}

func TestAnnouncementUsesFreshGameStateAndIsNotReplayed(t *testing.T) {
	for _, event := range []string{"success", "failed", "changed", "reordered"} {
		t.Run(event, func(t *testing.T) {
			g := newGame("sim")
			g.room.Legends[0].Banned = true
			if event == "reordered" {
				g.room.Legends[1].Banned = true
				g.onRead = func(g *fakeGame, n int) {
					if n == 2 {
						g.room.Legends[0], g.room.Legends[1] = g.room.Legends[1], g.room.Legends[0]
					}
				}
			}
			if event == "failed" {
				g.fail = 1
			}
			if event == "changed" {
				g.onRead = func(g *fakeGame, n int) {
					if n == 2 {
						g.room.Legends[0].Banned = false
					}
				}
			}
			h := boundHub(t, g, "test")
			old := h.Session(clientID)
			state := "failed"
			if event == "success" {
				state = "done"
			}
			s := runJob(t, h, "announce", Config{Bans: []string{"wraith"}}, state)
			if event == "changed" || event == "reordered" {
				if len(g.writes) != 0 {
					t.Fatal("游戏名单改变后发送了旧公告")
				}
				return
			}
			if len(g.writes) != 1 || g.writes[0].kind != "chat" || g.writes[0].text != "Legends Ban: Mad Maggie" {
				t.Fatal("公告必须来自游戏最新禁用名单")
			}
			if _, err := h.Start(clientID, old.Ticket, eventID, "announce", Config{}, nil); !errors.Is(err, ErrStale) {
				t.Fatal("发送请求可被重放")
			}
			if _, err := h.Start(clientID, s.Ticket, eventID, "announce", Config{}, nil); err == nil {
				t.Fatal("新票据绕过了公告冷却")
			}
		})
	}
}

package apexcontrol

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
	"github.com/gorilla/websocket"
)

func TestLiveCountsInvalidateRestoreAndStopWrites(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*apexwire.Room)
	}{
		{"total", func(r *apexwire.Room) { r.Players++ }},
		{"observers", func(r *apexwire.Room) { r.Observers++ }},
		{"team", func(r *apexwire.Room) { r.Teams[0].Players++; r.Teams[1].Players-- }},
	} {
		for _, phase := range []string{"refresh", "restore", "in-progress"} {
			t.Run(tc.name+"/"+phase, func(t *testing.T) {
				g := newGame("sim")
				g.room.Players = 4 // 一名观察者、两名队员和一名待分配玩家
				g.room.Teams[0].Players, g.room.Teams[1].Players = 1, 1
				h := boundHub(t, g, "live")
				cfg := namesConfig()
				if phase == "in-progress" {
					cfg.Slots = append(cfg.Slots, Slot{Slot: 4, Name: "丁队"}, Slot{Slot: 5, Name: "戊队"})
					g.onRead = func(g *fakeGame, n int) {
						if n == 3 { // 正式房兼容模式首批四次队名写入后核对
							tc.change(&g.room)
						}
					}
					s := runJob(t, h, "apply", cfg, "failed")
					if s.Undo || len(g.writes) != 4 || g.room.Teams[4].Name != "" {
						t.Fatal("人数变化后仍继续操作或保留旧还原点")
					}
					return
				}
				applied := runJob(t, h, "apply", cfg, "done")
				if !applied.Undo {
					t.Fatal("正常推送没有生成还原点")
				}
				tc.change(&g.room)
				if phase == "refresh" {
					s, err := h.Read(t.Context(), clientID, applied.Ticket, "")
					if err != nil || s.Undo {
						t.Fatal("重新读取后仍保留旧还原点", err)
					}
					if _, err := h.Start(clientID, s.Ticket, eventID, "restore", Config{}, nil); err == nil {
						t.Fatal("已失效的还原点仍能启动")
					}
				} else if runJob(t, h, "restore", Config{}, "failed").Undo {
					t.Fatal("还原前发现人员变化仍保留旧还原点")
				}
				if len(g.writes) != 3 {
					t.Fatal("人员变化后执行了还原写入")
				}
			})
		}
	}
}

// 从临时环回 WebSocket 读取三份真实格式的模拟快照，测试跨包的私有成员核对。
// 不为测试暴露内部摘要或添加设置摘要的接口。
func memberRooms(t *testing.T) []apexwire.Room {
	t.Helper()
	accepted := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, req, nil)
		if err != nil {
			t.Error("模拟连接失败")
			return
		}
		accepted <- conn
	}))
	defer server.Close()
	peer, _, err := (&websocket.Dialer{}).Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal("未能创建模拟接收端")
	}
	defer peer.Close()
	client := apexwire.New(await(t, accepted), apexwire.Options{Interval: time.Millisecond})
	defer client.Close()
	base := newGame("sim").room
	player := func(id int, label string) map[string]any {
		return map[string]any{"teamId": id, "nucleusHash": label, "hardwareName": "synthetic"}
	}
	obs, a, b, next := player(1, "observer"), player(2, "a"), player(3, "b"), player(2, "c")
	var rooms []apexwire.Room
	for _, players := range [][]map[string]any{{obs, a, b}, {b, obs, a}, {b, obs, next}} {
		result := make(chan apexwire.Room, 1)
		go func() {
			r, err := client.Read(t.Context())
			if err != nil {
				t.Error("读取虚构快照失败", err)
			}
			result <- r
		}()
		for _, frame := range []any{base.Settings, map[string]any{"legends": base.Legends},
			map[string]any{"playerToken": base.Token, "teams": base.Teams, "players": players}} {
			_ = peer.SetReadDeadline(time.Now().Add(2 * time.Second))
			if _, _, err := peer.ReadMessage(); err != nil || peer.WriteJSON(frame) != nil {
				t.Fatal("虚构快照往返失败")
			}
		}
		rooms = append(rooms, await(t, result))
	}
	return rooms
}

func TestSameCountReplacementStopsOldOperations(t *testing.T) {
	rooms := memberRooms(t)
	original, reordered, replaced := rooms[0], rooms[1], rooms[2]
	if !original.SameMembers(reordered) || original.SameMembers(replaced) {
		t.Fatal("未正确区分排序变化与同人数换人")
	}
	t.Run("preflight", func(t *testing.T) {
		g := newGame("sim")
		g.room = original
		h := boundHub(t, g, "live")
		g.room = replaced
		runJob(t, h, "apply", namesConfig(), "failed")
		if len(g.writes) != 0 {
			t.Fatal("成员已更换，仍发出了旧操作")
		}
	})
	t.Run("refresh", func(t *testing.T) {
		g := newGame("sim")
		g.room = original
		h := boundHub(t, g, "live")
		s := runJob(t, h, "apply", namesConfig(), "done")
		if s.Room.Token != "" || !s.Room.SameMembers(replaced) {
			t.Fatal("对外 Session 仍包含私有的成员识别信息")
		}
		for i, fresh := range []apexwire.Room{reordered, replaced} {
			fresh.Teams = slices.Clone(g.room.Teams) // 保持刚写入的队名与落点
			g.room = fresh
			var err error
			s, err = h.Read(t.Context(), clientID, s.Ticket, "")
			if err != nil || s.Undo != (i == 0) {
				t.Fatal("仅排序改变应保留还原点，同人数换人应立即失效", err)
			}
		}
	})
}

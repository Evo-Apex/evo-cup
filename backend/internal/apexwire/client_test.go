package apexwire

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// 所有连接只在临时环回端口上与虚构的游戏端通信。
type game struct {
	*websocket.Conn
	t *testing.T
}

func pair(t *testing.T, opts Options, periods ...time.Duration) (*Client, game) {
	t.Helper()
	accepted := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		accepted <- conn
	}))
	defer server.Close()
	peer, _, err := (&websocket.Dialer{}).Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	conn := wait(t, accepted)
	var client *Client
	if len(periods) == 0 {
		client = New(conn, opts)
	} else {
		client = newClient(conn, opts, periods[0], periods[1])
	}
	t.Cleanup(func() {
		client.Close()
		_ = peer.Close()
	})
	return client, game{peer, t}
}

func async[T any](fn func() T) <-chan T {
	done := make(chan T, 1)
	go func() { done <- fn() }()
	return done
}

func wait[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case got := <-ch:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("等待结果超时")
		var zero T
		return zero
	}
}

func until(t *testing.T, ok func() bool) {
	t.Helper()
	end := time.Now().Add(2 * time.Second)
	for !ok() {
		if time.Now().After(end) {
			t.Fatal("等待连接状态超时")
		}
		time.Sleep(time.Millisecond)
	}
}

func (g game) want(expected string) {
	g.t.Helper()
	_ = g.SetReadDeadline(time.Now().Add(2 * time.Second))
	kind, raw, err := g.ReadMessage()
	if err != nil || kind != websocket.TextMessage {
		g.t.Fatalf("请求帧类型 %d，错误 %v", kind, err)
	}
	var got, want any
	if json.Unmarshal(raw, &got) != nil || json.Unmarshal([]byte(expected), &want) != nil || !reflect.DeepEqual(got, want) {
		g.t.Fatalf("请求不匹配，收到 %s，期望 %s", raw, expected)
	}
}

func (g game) send(raw string) {
	g.t.Helper()
	if err := g.WriteMessage(websocket.TextMessage, []byte(raw)); err != nil {
		g.t.Fatal(err)
	}
}

const (
	settingsRequest = `{"withAck":true,"customMatch_GetSettings":{}}`
	legendRequest   = `{"withAck":true,"customMatch_GetLegendBanStatus":{}}`
	lobbyRequest    = `{"withAck":true,"customMatch_GetLobbyPlayers":{}}`
	nameRequest     = `{"withAck":true,"customMatch_SetTeamName":{"teamId":2,"teamName":"Evo"}}`
)

func (g game) respondToRead(lobby string) {
	g.t.Helper()
	g.want(settingsRequest)
	g.send(`{"playlistName":"des_new_spawn_pm"}`)
	g.want(legendRequest)
	g.send(`{"legends":[{"reference":"crypto"}]}`)
	g.want(lobbyRequest)
	g.send(lobby)
}

func TestReadJSON24AndSerialize(t *testing.T) {
	c, g := pair(t, Options{Interval: time.Millisecond})
	ctx := t.Context()
	init := "\ufeff" + `{"gameMessage":{"category":"init","apiVersion":{"major_num":2,"minor_num":"4"},"name":"private-session"}}` + "\x00\x00"
	if err := g.WriteMessage(websocket.BinaryMessage, []byte(init)); err != nil {
		t.Fatal(err)
	}
	var room Room
	read := async(func() error {
		var err error
		room, err = c.Read(ctx)
		return err
	})
	g.want(settingsRequest)
	// 并发操作不能插在同一轮房间快照的三个请求中。
	write := async(func() error { return c.SetTeamName(ctx, 2, "Evo") })
	g.send(`[{"success":true},{"category":"observerSwitched","playlistName":"other"},{"teams":[{"id":2}]}]`)
	g.send(`{"gameMessage":{"response":{"success":true,"result":{"@type":"type.googleapis.com/rtech.liveapi.CustomMatch_SetSettings","value":{"playlistName":"des_new_spawn_pm","adminChat":true,"selfAssign":"true","aimAssist":1,"fillBotsMode":0}}}}}`)
	g.want(legendRequest)
	g.send(`{"legends":[{"reference":"crypto","name":"密客","banned":"true"},{"reference":"Wraith"}]}`)
	g.want(lobbyRequest)
	g.send(`{"playerToken":"private-token","players":[{},{"teamId":1,"name":"private-observer"},{"teamId":"2","nucleusHash":"private-id","hardwareName":"private-platform"}],"teams":[{"id":21,"spawnPoint":"-1"},{},{"id":1},{"id":"2","name":"甲队"},{"id":22}]}`)
	if err := wait(t, read); err != nil {
		t.Fatal(err)
	}
	g.want(nameRequest)
	g.send(`{"success":true}`)
	if err := wait(t, write); err != nil {
		t.Fatal(err)
	}
	s := c.Status()
	if s.Version != "LiveAPI 2.4" || s.Format != "JSON" || s.LastSeen.IsZero() || s.InGame {
		t.Fatal(s)
	}
	zero := 0
	expected := Room{
		Token: "private-token", Players: 3, Observers: 1,
		Teams:    []Team{{ID: 2, Name: "甲队", Players: 1}, {ID: 21, SpawnPoint: -1}},
		Settings: Settings{PlaylistName: "des_new_spawn_pm", AdminChat: true, SelfAssign: true, AimAssist: true, FillBotsMode: &zero},
		Legends:  []Legend{{Reference: "crypto", Name: "密客", Banned: true}, {Reference: "Wraith", Name: "Wraith"}},
	}
	if room.Token != expected.Token {
		t.Fatal("内部房间标识不符合预期")
	}
	// 待分配席和观察席没有标识，参赛队位仍应有可核对的内部摘要。
	wantMembers := stampMembers([]*lobbyPlayer{
		{}, {TeamID: 1},
		{TeamID: 2, NucleusHash: json.RawMessage(`"private-id"`), HardwareName: json.RawMessage(`"private-platform"`)},
	})
	if room.members == nil || room.members.seats[2].accounts == nil || !reflect.DeepEqual(room.members, wantMembers) {
		t.Fatal("分队位成员摘要不符合预期")
	}
	if !reflect.DeepEqual(room.PublicView(), expected.PublicView()) {
		t.Fatal("房间快照不符合预期")
	}
	data, err := json.Marshal([]any{room, s, Options{PSK: "private-key"}})
	if err != nil || strings.Contains(string(data), "private-") || !strings.Contains(string(data), `"spawnPoint":0`) {
		t.Fatal("房间输出包含私有标识或遗漏默认值")
	}
}

func TestExplicitWrites(t *testing.T) {
	c, g := pair(t, Options{Interval: time.Millisecond, PSK: "test-only"})
	ctx := t.Context()
	mode := 0
	tests := []struct {
		fn   func() error
		want string
	}{
		{func() error {
			return c.SetSettings(ctx, Settings{PlaylistName: "oly_new_spawn_pm", FillBotsMode: &mode})
		},
			`"SetSettings":{"playlistName":"oly_new_spawn_pm","adminChat":false,"teamRename":false,"selfAssign":false,"aimAssist":false,"anonMode":false,"fillBotsMode":0}`},
		{func() error { return c.SetTeamName(ctx, 21, "") }, `"SetTeamName":{"teamId":21,"teamName":""}`},
		{func() error { return c.SetSpawnPoint(ctx, 2, -1) }, `"SetSpawnPoint":{"teamId":2,"spawnPoint":-1}`},
		{func() error { return c.SetLegendBan(ctx, []string{"Wraith", "crypto"}) }, `"SetLegendBan":{"legendRefs":["Wraith","crypto"]}`},
		{func() error { return c.SetLegendBan(ctx, nil) }, `"SetLegendBan":{"legendRefs":[]}`},
		{func() error { return c.SendChat(ctx, "Legends Ban: None") }, `"SendChat":{"text":"Legends Ban: None"}`},
	}
	for _, tc := range tests {
		done := async(tc.fn)
		g.want(`{"withAck":true,"preSharedKey":"test-only","customMatch_` + tc.want[1:] + "}")
		g.send(`{"gameMessage":{"success":true,"result":{"@type":"rtech.liveapi.RequestStatus"}}}`)
		if err := wait(t, done); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEnterGameCancelsAndOnlyValidLobbyUnlocks(t *testing.T) {
	c, g := pair(t, Options{Interval: time.Millisecond})
	ctx := t.Context()
	write := func() error { return c.SetTeamName(ctx, 2, "Evo") }
	first := async(write)
	g.want(nameRequest)
	queued := async(write)
	g.send(`[{"success":true},{"category":"matchSetup","playlistName":"in-game"},{"category":"characterSelected"},{"category":"gameStateChanged","state":"Playing"}]`)
	for _, done := range []<-chan error{first, queued} {
		if !errors.Is(wait(t, done), ErrInGame) {
			t.Fatal("旧操作跨越了进局事件")
		}
	}
	if s := c.Status(); !s.InGame || s.Epoch != 1 {
		t.Fatal(s)
	}
	g.send(`[{"category":"gameStateChanged","state":"Postmatch"},{"teams":[{"id":2}]}]`)
	read := func() error {
		room, err := c.Read(ctx)
		if err != nil && !reflect.DeepEqual(room, Room{}) {
			t.Error("读取失败时泄漏了部分快照")
		}
		return err
	}
	bad := async(read)
	g.respondToRead(`{"teams":[{},{"id":1}]}`)
	if wait(t, bad) == nil || !errors.Is(write(), ErrInGame) {
		t.Fatal("无效大厅解除了进局锁定")
	}
	good := async(read)
	g.respondToRead(`{"success":true,"result":{"@type":"rtech.liveapi.CustomMatch_LobbyPlayers","teams":[{"id":2}]}}`)
	if err := wait(t, good); err != nil || c.Status().InGame {
		t.Fatal("有效大厅读取失败", err)
	}
	again := async(write)
	g.want(nameRequest)
	g.send(`{"gameMessage":{"@type":"rtech.liveapi.CharacterSelected"}}`)
	if !errors.Is(wait(t, again), ErrInGame) || c.Status().Epoch != 2 {
		t.Fatal("第二次进局未取消写入")
	}
}

func TestInFlightStops(t *testing.T) {
	for _, event := range []string{"timeout", "cancel", "deadline", "disconnect", "close"} {
		t.Run(event, func(t *testing.T) {
			c, g := pair(t, Options{Timeout: 120 * time.Millisecond})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if event == "deadline" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, 60*time.Millisecond)
				defer stop()
			}
			start := async(func() error { return c.SetTeamName(ctx, 2, "Evo") })
			g.want(nameRequest)
			want := ErrClosed
			switch event {
			case "timeout":
				// 旧大厅数据及其他类型的响应均不能代替本次写入的 ACK。
				g.send(`[{"teams":[{"id":2}]},{"success":true,"result":{"legends":[]}}]`)
				want = ErrTimeout
			case "cancel":
				cancel()
				want = context.Canceled
			case "deadline":
				want = context.DeadlineExceeded
			case "disconnect":
				_ = g.Close()
			case "close":
				c.Close()
				c.Close()
			}
			if got := wait(t, start); !errors.Is(got, want) {
				t.Fatalf("请求错误 %v，期望 %v", got, want)
			}
			wait(t, c.Done())
			if !errors.Is(c.SetTeamName(t.Context(), 2, "Evo"), ErrClosed) {
				t.Fatal("断开后仍在发送指令")
			}
		})
	}
}

func TestIntervalCancellation(t *testing.T) {
	const interval = 100 * time.Millisecond
	c, g := pair(t, Options{Interval: interval})
	write := func() error { return c.SetTeamName(t.Context(), 2, "Evo") }
	started := time.Now()
	first := async(write)
	g.want(nameRequest)
	g.send(`{"success":true}`)
	if err := wait(t, first); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	second := async(func() error { return c.SetTeamName(ctx, 3, "Canceled") })
	until(t, func() bool { return len(c.serial) > 0 })
	cancel()
	if !errors.Is(wait(t, second), context.Canceled) {
		t.Fatal("等待限频时未及时取消")
	}
	third := async(write)
	g.want(nameRequest)
	if time.Since(started) < interval {
		t.Fatal("指令间隔过短")
	}
	g.send(`{"success":true}`)
	if err := wait(t, third); err != nil {
		t.Fatal(err)
	}
}

func TestDiagnosticsNeverEchoFrameOrCloseReason(t *testing.T) {
	c, g := pair(t, Options{Timeout: time.Second})
	g.send(`{"category":"init","session":"secret-received","apiVersion":{"majorNum":2,"minorNum":4}}`)
	read := async(func() error { return c.SetTeamName(t.Context(), 2, "Evo") })
	g.want(nameRequest)
	g.send(`{"success":true}`)
	if err := wait(t, read); err != nil {
		t.Fatal(err)
	}
	if err := g.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(1000, "secret-close"), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	wait(t, c.Done())
	s := c.Status()
	b, _ := json.Marshal(s)
	if s.ConnectedAt.IsZero() || s.Frames != 2 || s.Sent != 1 || s.Matched != 1 || s.Disconnected != "游戏主动断开" || s.LastCommand != "SetTeamName" || strings.Contains(string(b), "secret") || strings.Contains(string(b), "Evo") {
		t.Error("通信统计异常或泄漏敏感字段")
	}
}

func TestPingAndIdleDisconnect(t *testing.T) {
	c, g := pair(t, Options{}, 10*time.Millisecond, 200*time.Millisecond)
	if c.opts.Interval != 500*time.Millisecond || c.opts.Timeout != 3*time.Second {
		t.Fatal("默认间隔或超时不正确")
	}
	first := c.Status().LastSeen
	// 有意不读取后续 ping，模拟游戏停止响应。
	g.SetPingHandler(func(data string) error {
		return g.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(time.Second))
	})
	_ = g.SetReadDeadline(time.Now().Add(70 * time.Millisecond))
	if _, _, err := g.ReadMessage(); err == nil {
		t.Fatal("未调用任何操作时收到游戏指令")
	}
	if !c.Status().LastSeen.After(first) {
		t.Fatal("未收到心跳回应")
	}
	wait(t, c.Done())
}

func TestBinaryProtocolBlocked(t *testing.T) {
	c, g := pair(t, Options{})
	if err := g.WriteMessage(websocket.BinaryMessage, []byte{0, 1, 2}); err != nil {
		t.Fatal(err)
	}
	until(t, func() bool { return c.Status().Format == "Protobuf" })
	if _, err := c.Read(t.Context()); !errors.Is(err, ErrFormat) {
		t.Fatal(err)
	}
	if err := c.SendChat(t.Context(), "test"); !errors.Is(err, ErrFormat) {
		t.Fatal(err)
	}
}

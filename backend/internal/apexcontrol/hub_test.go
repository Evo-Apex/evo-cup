package apexcontrol

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
)

const (
	clientID = "test-client"
	eventID  = "test-event"
	world    = "des_new_spawn_pm"
	storm    = "tropic_new_spawn_pm"
)

// fakeGame 只模拟游戏端的状态变化，队位、目标、指令顺序和还原均由业务代码决定。
type fakeGame struct {
	mu     sync.Mutex
	once   sync.Once
	done   chan struct{}
	status apexwire.Status
	room   apexwire.Room
	reads  int
	writes []gameWrite

	onRead  func(*fakeGame, int) // 在指定的第 n 次读回前插入外部变更
	block   int
	entered chan struct{}
	resume  chan struct{}
	fail    int // 第 n 条写入被拒绝
	miss    int // 第 n 条回复 ACK，但未生效
	lateErr int // 第 n 条已生效，回复却失败
}

type gameWrite struct {
	kind string
	id   int
	n    int
	text string
	refs []string
}

func newGame(token string) *fakeGame {
	mode := 2
	g := &fakeGame{
		done: make(chan struct{}), entered: make(chan struct{}), resume: make(chan struct{}),
		status: apexwire.Status{Version: "LiveAPI 2.4", Format: "JSON"},
		room: apexwire.Room{
			Token: token, Players: 1, Observers: 1,
			Settings: apexwire.Settings{PlaylistName: world, AdminChat: true, AimAssist: true, FillBotsMode: &mode},
			Legends: []apexwire.Legend{
				{Reference: "MadMaggie", Name: "疯玛吉"},
				{Reference: "CRYPTO", Name: "密客"},
				{Reference: "test_path", Name: "探路者"},
				{Reference: "wraith", Name: "恶灵"},
				{Reference: "random", Name: "随机"},
			},
		},
	}
	for id := 2; id <= 21; id++ {
		g.room.Teams = append(g.room.Teams, apexwire.Team{ID: id})
	}
	return g
}

func TestDisconnectedSummary(t *testing.T) {
	h := NewHub("test")
	g := newGame("private-room")
	g.status.LastSeen = time.Now()
	g.status.Frames = 4
	if !h.Attach(clientID, g, time.Now().Add(time.Hour)) {
		t.Fatal("cannot attach")
	}
	g.Close()
	deadline := time.Now().Add(time.Second)
	for h.Session(clientID) != nil && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	got := h.Previous(clientID)
	if got == nil || got.Frames != 4 {
		t.Fatal("missing previous counters")
	}
	got.Frames = 5
	if h.Previous(clientID).Frames != 4 {
		t.Fatal("mutable summary")
	}
	h.Disconnect(clientID)
	if h.Previous(clientID) != nil {
		t.Fatal("revocation retained connection status")
	}
}

func (g *fakeGame) Status() apexwire.Status {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.status
}

func (g *fakeGame) Done() <-chan struct{} { return g.done }
func (g *fakeGame) Close()                { g.once.Do(func() { close(g.done) }) }

func (g *fakeGame) Read(ctx context.Context) (apexwire.Room, error) {
	g.mu.Lock()
	g.reads++
	if g.reads == g.block {
		close(g.entered)
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return apexwire.Room{}, ctx.Err()
		case <-g.done:
			return apexwire.Room{}, apexwire.ErrClosed
		case <-g.resume:
		}
		g.mu.Lock()
	}
	defer g.mu.Unlock()
	if g.onRead != nil {
		g.onRead(g, g.reads)
	}
	r := g.room
	r.Teams, r.Legends = slices.Clone(r.Teams), slices.Clone(r.Legends)
	mode := *r.Settings.FillBotsMode
	r.Settings.FillBotsMode = &mode
	return r, ctx.Err()
}

func (g *fakeGame) write(ctx context.Context, w gameWrite, apply func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.writes = append(g.writes, w)
	if err := ctx.Err(); err != nil {
		return err
	}
	if n := len(g.writes); n == g.fail {
		return errors.New("模拟游戏拒绝请求")
	} else if n == g.miss {
		return nil
	}
	if err := apply(); err != nil {
		return err
	}
	if len(g.writes) == g.lateErr {
		return errors.New("模拟回包错误")
	}
	return nil
}

func (g *fakeGame) SetSettings(ctx context.Context, s apexwire.Settings) error {
	return g.write(ctx, gameWrite{kind: "map", text: s.PlaylistName}, func() error {
		g.room.Settings = s
		return nil
	})
}

func (g *fakeGame) SetTeamName(ctx context.Context, id int, name string) error {
	return g.write(ctx, gameWrite{kind: "name", id: id, text: name}, func() error {
		g.room.Teams[id-2].Name = name
		return nil
	})
}

func (g *fakeGame) SetSpawnPoint(ctx context.Context, id, n int) error {
	return g.write(ctx, gameWrite{kind: "point", id: id, n: n}, func() error {
		for _, t := range g.room.Teams {
			if n > 0 && t.ID != id && t.SpawnPoint == n {
				return errors.New("模拟游戏拒绝重复落点")
			}
		}
		g.room.Teams[id-2].SpawnPoint = n
		return nil
	})
}

func (g *fakeGame) SetLegendBan(ctx context.Context, refs []string) error {
	return g.write(ctx, gameWrite{kind: "ban", refs: slices.Clone(refs)}, func() error {
		for _, ref := range refs {
			if !slices.ContainsFunc(g.room.Legends, func(l apexwire.Legend) bool { return l.Reference == ref }) {
				return errors.New("模拟游戏拒绝不匹配的英雄引用")
			}
		}
		for i, l := range g.room.Legends {
			g.room.Legends[i].Banned = slices.Contains(refs, l.Reference)
		}
		return nil
	})
}

func (g *fakeGame) SendChat(ctx context.Context, text string) error {
	return g.write(ctx, gameWrite{kind: "chat", text: text}, func() error { return nil })
}

func attachClient(t *testing.T, h *Hub, id string, g *fakeGame) {
	t.Helper()
	if !h.Attach(id, g, time.Now().Add(time.Minute)) {
		t.Fatal("模拟客户端连接失败")
	}
	t.Cleanup(func() { h.Disconnect(id) })
}

func bindClient(t *testing.T, h *Hub, id, event string) *Session {
	t.Helper()
	current := h.Session(id)
	s, err := h.Read(t.Context(), id, current.Ticket, event)
	if err != nil || s == nil || s.Room == nil || s.Bound != event || s.Ticket == current.Ticket {
		t.Fatal("读取或绑定失败", err)
	}
	return s
}

func boundHub(t *testing.T, g *fakeGame, mode string) *Hub {
	t.Helper()
	h := NewHub(mode)
	attachClient(t, h, clientID, g)
	bindClient(t, h, clientID, eventID)
	return h
}

func await[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("等待模拟操作超时")
		var v T
		return v
	}
}

func TestBindingExclusionAndTicketRotation(t *testing.T) {
	h := NewHub("test")
	a := newGame("room-A")
	if h.Attach("a", a, time.Now().Add(-time.Second)) {
		t.Fatal("过期连接不应被接纳")
	}
	attachClient(t, h, "a", a)
	if h.Attach("a", newGame("other"), time.Now().Add(time.Minute)) {
		t.Fatal("同一客户端不能重复连接")
	}
	attachClient(t, h, "b", newGame("room-B"))
	attachClient(t, h, "c", newGame("room-A"))
	s := bindClient(t, h, "a", "event-A")
	for _, tc := range []struct{ id, event string }{{"a", "event-B"}, {"b", "event-A"}, {"c", "event-C"}} {
		if _, err := h.Read(t.Context(), tc.id, h.Session(tc.id).Ticket, tc.event); err == nil {
			t.Fatal("允许重复绑定客户端、赛事或房间")
		}
	}
	if h.Session("a").Bound != "event-A" || h.Session("b").Bound != "" || h.Session("c").Bound != "" {
		t.Fatal("冲突操作改动了绑定")
	}
	if err := h.Unbind("a", s.Ticket); err != nil {
		t.Fatal(err)
	}
	if err := h.Unbind("a", s.Ticket); !errors.Is(err, ErrStale) {
		t.Fatal("同一解除请求可重放")
	}
	bindClient(t, h, "b", "event-A")
	bindClient(t, h, "c", "event-C")
}

func TestSessionSnapshotIsPrivateAndIndependent(t *testing.T) {
	g := newGame("private-room-token")
	h := boundHub(t, g, "test")
	s := h.Session(clientID)
	raw, err := json.Marshal(s)
	if err != nil || s.Room.Token != "" || strings.Contains(string(raw), g.room.Token) {
		t.Fatal("房间标识泄漏")
	}
	s.Room.Teams[0].Name = "篡改"
	s.Room.Legends[0].Banned = true
	*s.Room.Settings.FillBotsMode = 99
	current := h.Session(clientID).Room
	if current.Teams[0].Name != "" || current.Legends[0].Banned || *current.Settings.FillBotsMode != 2 {
		t.Fatal("对外提供的快照仍指向客户端内部数据")
	}
}

func TestReconnectAndRoomSwitchInvalidateTickets(t *testing.T) {
	g := newGame("room-A")
	h := boundHub(t, g, "test")
	old := h.Session(clientID)
	g.room.Token = "room-B"
	if _, err := h.Read(t.Context(), clientID, old.Ticket, eventID); err == nil {
		t.Fatal("换房不能继承赛事绑定")
	}
	if s := h.Session(clientID); s.Bound != "" || s.Undo || s.Ticket == old.Ticket {
		t.Fatal("换房后仍保留原操作")
	}
	bound := bindClient(t, h, clientID, eventID)
	h.Disconnect(clientID)
	await(t, g.Done())
	if h.Session(clientID) != nil {
		t.Fatal("断开的客户端应立即移除")
	}
	next := newGame("room-B")
	attachClient(t, h, clientID, next)
	if s := h.Session(clientID); s.Bound != "" || s.Room != nil || s.Ticket == bound.Ticket {
		t.Fatal("重连继承了旧房间或旧票据")
	}
	bindClient(t, h, clientID, eventID)
	if _, err := h.Read(t.Context(), clientID, bound.Ticket, eventID); !errors.Is(err, ErrStale) {
		t.Fatal("重连后旧票据仍可读取")
	}
	if _, err := h.Start(clientID, bound.Ticket, eventID, "announce", Config{}, nil); !errors.Is(err, ErrStale) {
		t.Fatal("重连后旧票据仍可发送公告")
	}
}

func TestBindingRequiresCompleteLobby(t *testing.T) {
	for _, mutate := range []func(*apexwire.Room){
		func(r *apexwire.Room) { r.Token = "" },
		func(r *apexwire.Room) { r.Teams = r.Teams[:19] },
	} {
		h := NewHub("test")
		g := newGame("sim")
		mutate(&g.room)
		attachClient(t, h, clientID, g)
		if _, err := h.Read(t.Context(), clientID, h.Session(clientID).Ticket, eventID); err == nil || h.Session(clientID).Bound != "" {
			t.Fatal("不能绑定识别不完整的房间")
		}
	}
}

func TestConcurrentReadersCannotBindSameRoom(t *testing.T) {
	h := NewHub("test")
	first := newGame("same-room")
	first.block = 1
	attachClient(t, h, "a", first)
	attachClient(t, h, "b", newGame("same-room"))
	ticket := h.Session("a").Ticket
	done := make(chan error, 1)
	go func() {
		_, err := h.Read(t.Context(), "a", ticket, "event-A")
		done <- err
	}()
	await(t, first.entered)
	if _, err := h.Read(t.Context(), "a", ticket, "event-C"); !errors.Is(err, ErrBusy) {
		t.Fatal("同一连接并发读取未被阻止")
	}
	bindClient(t, h, "b", "event-B")
	close(first.resume)
	if await(t, done) == nil || h.Session("a").Bound != "" || h.Session("b").Bound != "event-B" {
		t.Fatal("较晚完成的读请求抢占了已有绑定")
	}
}

func TestExpiredClientIsRemoved(t *testing.T) {
	h := NewHub("test")
	g := newGame("sim")
	if !h.Attach(clientID, g, time.Now().Add(50*time.Millisecond)) {
		t.Fatal("首次连接失败")
	}
	await(t, g.Done())
	if h.Session(clientID) != nil {
		t.Fatal("过期客户端仍在注册表中")
	}
}

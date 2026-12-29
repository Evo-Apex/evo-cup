package apexcontrol

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
	"github.com/google/uuid"
)

type GameClient interface {
	Status() apexwire.Status
	Done() <-chan struct{}
	Close()
	Read(context.Context) (apexwire.Room, error)
	SetSettings(context.Context, apexwire.Settings) error
	SetTeamName(context.Context, int, string) error
	SetSpawnPoint(context.Context, int, int) error
	SetLegendBan(context.Context, []string) error
	SendChat(context.Context, string) error
}

type Job struct {
	ID         string `json:"id"`
	State      string `json:"state"`
	Action     string `json:"action"`
	Game       int    `json:"game"`
	Message    string `json:"message"`
	Done       int    `json:"done"`
	Total      int    `json:"total"`
	DurationMS int64  `json:"durationMs,omitempty"`
	ReadMS     int64  `json:"readMs,omitempty"`
	Reads      int    `json:"reads,omitempty"`
	Retried    int    `json:"retried,omitempty"`
}

type Session struct {
	Ticket       string          `json:"ticket"`
	Status       apexwire.Status `json:"status"`
	Bound        string          `json:"bound"`
	Room         *apexwire.Room  `json:"room,omitempty"`
	Job          *Job            `json:"job,omitempty"`
	Undo         bool            `json:"undo"`
	Busy         bool            `json:"busy"`
	Announcement string          `json:"announcement,omitempty"`
	ReadAt       time.Time       `json:"readAt"`
}

type saved struct {
	before   apexwire.Room
	current  apexwire.Room
	possible *apexwire.Room
	epoch    uint64
}

type conn struct {
	id       string
	game     GameClient
	ticket   string
	bound    string
	room     *apexwire.Room
	epoch    uint64
	readAt   time.Time
	busy     bool
	job      *Job
	cancel   context.CancelFunc
	undo     *saved
	lastChat time.Time
}

// Hub 只在当前 API 进程内保存房间快照。不缓存游戏事件、参赛码或客户端凭据到 Redis。
type Hub struct {
	mode    atomic.Value // string——波 P126.9 设置界面热切，读多写少
	mu      sync.Mutex
	clients map[string]*conn
	recent  map[string]apexwire.Status
}

func NewHub(mode string) *Hub {
	h := &Hub{clients: map[string]*conn{}, recent: map[string]apexwire.Status{}}
	h.mode.Store(mode)
	return h
}

// Mode / SetMode 让连接设置页不改容器就能切模式；旧连接在下一局生效。
func (h *Hub) Mode() string { s, _ := h.mode.Load().(string); return s }

func (h *Hub) SetMode(m string) { h.mode.Store(m) }

var (
	ErrStale   = errors.New("连接、房间或操作状态已变，请刷新后重新核对。")
	ErrBusy    = errors.New("正在读取或应用配置，请等待当前操作完成。")
	errChanged = errors.New("游戏中的配置已变化，已停止写入。请重新读取大厅核对。")
)

func (h *Hub) Attach(id string, game GameClient, expires time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[id] != nil || !expires.After(time.Now()) {
		return false
	}
	c := &conn{id: id, game: game, ticket: uuid.NewString()}
	h.clients[id] = c
	go func() {
		timer := time.NewTimer(time.Until(expires))
		defer timer.Stop()
		select {
		case <-game.Done():
		case <-timer.C:
		}
		h.mu.Lock()
		if h.clients[id] == c {
			// 仅保留最近一次断开的通信计数，不保留大厅、绑定、票据及消息内容。
			if _, old := h.recent[id]; !old && len(h.recent) >= 256 {
				oldest := ""
				for k, v := range h.recent {
					if oldest == "" || v.LastSeen.Before(h.recent[oldest].LastSeen) {
						oldest = k
					}
				}
				delete(h.recent, oldest)
			}
			h.recent[id] = game.Status()
			h.drop(c)
		}
		h.mu.Unlock()
	}()
	return true
}

func (h *Hub) drop(c *conn) {
	delete(h.clients, c.id)
	if c.cancel != nil {
		c.cancel()
	}
	c.game.Close()
}

func (h *Hub) Disconnect(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.recent, id)
	if c := h.clients[id]; c != nil {
		h.drop(c)
	}
}

func (h *Hub) Previous(id string) *apexwire.Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s, ok := h.recent[id]; ok && time.Since(s.LastSeen) < 24*time.Hour {
		return &s
	}
	return nil
}

func (h *Hub) Session(id string) *Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.clients[id]
	if c == nil {
		return nil
	}
	return view(c)
}

func view(c *conn) *Session {
	v := &Session{Ticket: c.ticket, Bound: c.bound, Status: c.game.Status(), Busy: c.busy, ReadAt: c.readAt}
	if c.job != nil {
		job := *c.job
		v.Job = &job
	}
	if c.room != nil && c.epoch == v.Status.Epoch && !v.Status.InGame {
		r := cloneRoom(c.room.PublicView())
		v.Room = &r
		v.Undo = c.undo != nil && !c.busy
		v.Announcement, _ = announcement(r)
	}
	return v
}

func (h *Hub) lookup(id, ticket string) (*conn, error) {
	c := h.clients[id]
	if c == nil || ticket == "" || c.ticket != ticket {
		return nil, ErrStale
	}
	if c.busy {
		return nil, ErrBusy
	}
	return c, nil
}

func (h *Hub) Unbind(id, ticket string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	c, err := h.lookup(id, ticket)
	if err != nil {
		return err
	}
	c.reset()
	return nil
}

func (c *conn) reset() {
	c.ticket = uuid.NewString()
	c.bound = ""
	c.room = nil
	c.readAt = time.Time{}
	c.job = nil
	c.undo = nil
}

func (h *Hub) Read(ctx context.Context, id, ticket, bind string) (*Session, error) {
	h.mu.Lock()
	c, err := h.lookup(id, ticket)
	if err != nil {
		h.mu.Unlock()
		return nil, err
	}
	if bind != "" && c.bound != "" && bind != c.bound {
		h.mu.Unlock()
		return nil, errors.New("请先解除上场赛事的房间绑定。")
	}
	c.busy = true
	h.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	room, err := c.game.Read(ctx)
	h.mu.Lock()
	defer h.mu.Unlock()
	c.busy = false
	if h.clients[id] != c {
		return nil, ErrStale
	}
	if err != nil {
		return nil, err
	}
	st := c.game.Status()
	if st.InGame {
		return nil, apexwire.ErrInGame
	}
	switched := c.room != nil && c.room.Token != room.Token
	if switched {
		c.reset()
	}
	if c.epoch != st.Epoch || c.undo != nil && !c.undo.matches(room) {
		c.undo = nil
		c.job = nil
	}
	c.epoch = st.Epoch
	c.room = &room
	c.readAt = time.Now()
	c.ticket = uuid.NewString()
	if switched {
		return nil, errors.New("检测到更换房间，原绑定已解除。请核对后重新绑定。")
	}
	if bind != "" {
		if room.Token == "" || len(room.Teams) != 20 {
			return nil, errors.New("需要带房间标识的完整 20 队大厅才能绑定。")
		}
		for _, other := range h.clients {
			if other != c && other.bound != "" && (other.bound == bind || other.room != nil && other.room.Token == room.Token) {
				return nil, errors.New("本场赛事或房间已绑定其他在线客户端。")
			}
		}
		c.bound = bind
	}
	return view(c), nil
}

func (s *saved) matches(r apexwire.Room) bool {
	if !s.before.SameMembers(r) {
		return false
	}
	matches := func(expected apexwire.Room) bool {
		return expected.SameMembers(r) && sameConfig(expected, r)
	}
	return matches(s.current) || s.possible != nil && matches(*s.possible)
}

func (h *Hub) Stop(id, ticket, jobID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.clients[id]
	if c == nil || c.ticket != ticket || !c.busy || c.job == nil || c.job.ID != jobID || c.cancel == nil {
		return ErrStale
	}
	c.cancel()
	return nil
}

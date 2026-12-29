// Package apexwire 管理单条 Apex LiveAPI JSON 连接。所有大厅操作都由调用方显式发起。
package apexwire

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type Options struct {
	Interval     time.Duration
	TeamInterval time.Duration
	Timeout      time.Duration
	PSK          string `json:"-"`
	Pipeline     bool
}

type Status struct {
	ConnectedAt    time.Time `json:"connectedAt"`
	Frames         uint64    `json:"frames"`
	Heartbeats     uint64    `json:"heartbeats"`
	Sent           uint64    `json:"sent"`
	Matched        uint64    `json:"matched"`
	LastCommand    string    `json:"lastCommand,omitempty"`
	TeamIntervalMS int64     `json:"teamIntervalMs,omitempty"`
	Disconnected   string    `json:"disconnected,omitempty"`
	Version        string    `json:"version"`
	Format         string    `json:"format"`
	LastSeen       time.Time `json:"lastSeen"`
	Epoch          uint64    `json:"epoch"`
	InGame         bool      `json:"inGame"`
}

var (
	ErrClosed  = errors.New("游戏连接已断开，请重新连接并核对房间。")
	ErrTimeout = errors.New("等待游戏回复超时，已断开连接。请重新读取房间核对结果。")
	ErrInGame  = errors.New("已检测到进入游戏，操作已停止。返回大厅后请重新读取房间。")
	ErrFormat  = errors.New("游戏正在发送二进制数据，请使用 LiveAPI JSON 模式连接。")
)

type Client struct {
	conn *websocket.Conn
	opts Options
	done chan struct{}
	once sync.Once

	// LiveAPI 无请求编号。一轮完整读取持有同一把锁，避免被其他操作插入。
	serial   chan struct{}
	lastSent time.Time

	mu      sync.Mutex
	status  Status
	epoch   chan struct{} // 进局时一并取消等待应答、限频及排队中的操作
	pending *pending
	reading *roomReplies
	batch   *teamBatch
}

type pending struct {
	want command
	ch   chan reply
}

// New 接管已完成握手的连接。调用方通过 Done 观察断开，不能再直接读写 conn。
func New(conn *websocket.Conn, opts Options) *Client {
	return newClient(conn, opts, 20*time.Second, 90*time.Second)
}

func newClient(conn *websocket.Conn, opts Options, pingEvery, idleTimeout time.Duration) *Client {
	if opts.Interval <= 0 {
		opts.Interval = 500 * time.Millisecond
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 3 * time.Second
	}
	if opts.TeamInterval < opts.Interval {
		opts.TeamInterval = opts.Interval
	}
	now := time.Now()
	c := &Client{
		conn: conn, opts: opts, done: make(chan struct{}),
		serial: make(chan struct{}, 1), epoch: make(chan struct{}),
		status: Status{ConnectedAt: now, LastSeen: now},
	}
	if opts.Pipeline {
		c.status.TeamIntervalMS = opts.TeamInterval.Milliseconds()
	}
	go c.readLoop(idleTimeout)
	go c.keepAlive(pingEvery)
	return c
}

func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) Close() {
	c.shutdown("已关闭连接")
}

// 仅使用事先定义的原因。库错误和对端的关闭信息可能带有地址或个人信息。
func (c *Client) shutdown(reason string) {
	c.once.Do(func() {
		_ = c.conn.Close()
		c.mu.Lock()
		c.status.Disconnected = reason
		close(c.done)
		c.mu.Unlock()
	})
}

func (c *Client) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

func (c *Client) keepAlive(every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			// WriteControl 可与普通写并行，不会生成任何游戏指令。
			if c.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(3*time.Second)) != nil {
				c.shutdown("无法发送心跳")
				return
			}
		}
	}
}

func (c *Client) readLoop(idleTimeout time.Duration) {
	defer c.shutdown("连接中断")
	c.conn.SetReadLimit(2 << 20)
	touch := func(beat bool) error {
		now := time.Now()
		c.mu.Lock()
		c.status.LastSeen = now
		if beat {
			c.status.Heartbeats++
		} else {
			c.status.Frames++
		}
		c.mu.Unlock()
		return c.conn.SetReadDeadline(now.Add(idleTimeout))
	}
	c.conn.SetPongHandler(func(string) error { return touch(true) })
	pong := c.conn.PingHandler()
	c.conn.SetPingHandler(func(data string) error {
		if err := touch(true); err != nil {
			return err
		}
		return pong(data)
	})
	if c.conn.SetReadDeadline(time.Now().Add(idleTimeout)) != nil {
		return
	}
	for {
		kind, raw, err := c.conn.ReadMessage()
		if err != nil {
			var timeout net.Error
			switch {
			case errors.As(err, &timeout) && timeout.Timeout():
				c.shutdown("长时间未收到游戏心跳或数据")
			case websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway):
				c.shutdown("游戏主动断开")
			case errors.Is(err, websocket.ErrReadLimit):
				c.shutdown("游戏报文过大")
			}
			return
		}
		if touch(false) != nil {
			return
		}
		c.receive(kind, raw)
	}
}

// run 将整次操作绑定到开始时的对局。进局后的旧写请求即使等到回大厅也不能继续。
func (c *Client) run(ctx context.Context, write bool, fn func(<-chan struct{}) error) error {
	c.mu.Lock()
	epoch := c.epoch
	err := c.checkLocked(ctx, epoch, write)
	c.mu.Unlock()
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return ErrClosed
	case <-epoch:
		return ErrInGame
	case c.serial <- struct{}{}:
		defer func() { <-c.serial }()
	}
	return fn(epoch)
}

func (c *Client) checkLocked(ctx context.Context, epoch <-chan struct{}, write bool) error {
	select {
	case <-c.done:
		return ErrClosed
	default:
	}
	if epoch != c.epoch || (write && c.status.InGame) {
		return ErrInGame
	}
	if c.status.Format == "Protobuf" {
		return ErrFormat
	}
	return ctx.Err()
}

func (c *Client) marshalRequest(cmd command, fields any) ([]byte, error) {
	switch cmd {
	case getSettings, getLegends, getLobby, setSettings, setName, setSpawn, setBan, sendChat:
	default:
		return nil, errInvalid
	}
	req := map[string]any{"withAck": true, "customMatch_" + string(cmd): fields}
	if c.opts.PSK != "" {
		req["preSharedKey"] = c.opts.PSK
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, errInvalid
	}
	return body, nil
}

// 调用者持有 c.mu，确保检查对局状态和发出单帧之间不会切换操作。
// 写入失败后必须先释放 c.mu 再调用 shutdown。
func (c *Client) writeLocked(ctx context.Context, cmd command, body []byte, deadline time.Time) error {
	if until, ok := ctx.Deadline(); ok && until.Before(deadline) {
		deadline = until
	}
	err := c.conn.SetWriteDeadline(deadline)
	if err == nil {
		err = c.conn.WriteMessage(websocket.TextMessage, body)
	}
	c.lastSent = time.Now()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrClosed
	}
	c.status.Sent++
	c.status.LastCommand = string(cmd)
	return nil
}

func (c *Client) request(ctx context.Context, epoch <-chan struct{}, cmd command, fields any) ([]byte, error) {
	body, err := c.marshalRequest(cmd, fields)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	interval := c.opts.Interval
	if cmd == setName || cmd == setSpawn {
		interval = c.opts.TeamInterval
	}
	delay := time.Until(c.lastSent.Add(interval))
	c.mu.Unlock()
	if delay > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-c.done:
			return nil, ErrClosed
		case <-epoch:
			return nil, ErrInGame
		case <-time.After(delay):
		}
	}
	p := &pending{want: cmd, ch: make(chan reply, 1)}
	// 读协程不能在检查对局与发包之间改变对局，或让旧帧抢先完成新请求。
	c.mu.Lock()
	if err := c.checkLocked(ctx, epoch, cmd.isWrite()); err != nil {
		c.mu.Unlock()
		return nil, err
	}
	c.pending = p
	deadline := time.Now().Add(c.opts.Timeout)
	err = c.writeLocked(ctx, cmd, body, deadline)
	c.mu.Unlock()
	if err != nil {
		c.shutdown("发送指令失败")
		return nil, err
	}
	// 请求已发出时不能安全重试。关闭旧连接，防止迟到的 ACK 被下一条指令消费。
	select {
	case <-ctx.Done():
		c.shutdown("等待回复时取消了操作")
		return nil, ctx.Err()
	case <-c.done:
		return nil, ErrClosed
	case <-epoch:
		return nil, ErrInGame
	case <-time.After(time.Until(deadline)):
		c.shutdown("等待游戏回复超时")
		return nil, ErrTimeout
	case res := <-p.ch:
		c.mu.Lock()
		defer c.mu.Unlock()
		if err := c.checkLocked(ctx, epoch, cmd.isWrite()); err != nil {
			return nil, err
		}
		return res.data, res.err
	}
}

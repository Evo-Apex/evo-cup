package apexwire

import (
	"context"
	"time"
)

// 大厅读取的三种返回值有不同的结构。预先登记本轮已发送的类型，
// 只接受对应内容，单独收到 success 不算读取成功。由 Client.mu 保护。
type roomReplies struct {
	waiting  map[command]bool
	received map[command][]byte
	failed   error
	changed  chan struct{}
	matched  uint64
}

func (r *roomReplies) notify() {
	select {
	case r.changed <- struct{}{}:
	default:
	}
}

func (r *roomReplies) offer(raw []byte, m message) {
	if r.failed != nil {
		return
	}
	for _, cmd := range roomCommands {
		if !r.waiting[cmd] {
			continue
		}
		res, ok := unpack(raw, m, cmd)
		if !ok {
			continue
		}
		if res.err != nil {
			r.failed = res.err
			// 拒绝没有编号。仅余一个请求时归属明确，可以安全保留连接。
			if len(r.waiting) == 1 {
				delete(r.waiting, cmd)
			}
		} else {
			r.received[cmd] = res.data
			delete(r.waiting, cmd)
		}
		r.matched++
		r.notify()
		return
	}
}

var roomCommands = [...]command{getSettings, getLegends, getLobby}

func (c *Client) PipelineEnabled() bool { return c.opts.Pipeline }

func (c *Client) readTogether(ctx context.Context, epoch <-chan struct{}) (map[command][]byte, error) {
	r := &roomReplies{waiting: make(map[command]bool), received: make(map[command][]byte), changed: make(chan struct{}, 1)}
	c.mu.Lock()
	c.reading = r
	c.mu.Unlock()
	// 未收到配对回复时，下一轮不能复用可能有迟到应答的通道。
	defer func() {
		c.mu.Lock()
		c.reading = nil
		c.status.Matched += r.matched
		incomplete := len(r.waiting) > 0 && c.epoch == epoch
		c.mu.Unlock()
		if incomplete {
			c.shutdown("大厅读取中断，等待重新连接")
		}
	}()
	deadline := time.Now().Add(c.opts.Timeout + time.Duration(len(roomCommands))*c.opts.Interval)
	for _, cmd := range roomCommands {
		if delay := time.Until(c.lastSent.Add(c.opts.Interval)); delay > 0 {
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
		body, err := c.marshalRequest(cmd, struct{}{})
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		err = c.checkLocked(ctx, epoch, false)
		if err == nil {
			err = r.failed
		}
		if err == nil {
			r.waiting[cmd] = true
			err = c.writeLocked(ctx, cmd, body, deadline)
		}
		c.mu.Unlock()
		if err != nil {
			return nil, err
		}
	}
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	for {
		c.mu.Lock()
		err := c.checkLocked(ctx, epoch, false)
		if err == nil {
			err = r.failed
		}
		ready := len(r.received) == len(roomCommands)
		c.mu.Unlock()
		if err != nil {
			return nil, err
		}
		if ready {
			return r.received, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-c.done:
			return nil, ErrClosed
		case <-epoch:
			return nil, ErrInGame
		case <-timer.C:
			c.shutdown("等待游戏回复超时")
			return nil, ErrTimeout
		case <-r.changed:
		}
	}
}

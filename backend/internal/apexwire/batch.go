package apexwire

import (
	"context"
	"time"
)

// 每次最多核对 20 支队伍的同一项设置。无论等待多久，在途请求均不超过 10 条。
const MaxTeamEdits = 20
const maxInFlight = 10

// 只在连续读回证实有漏写时调慢当前连接，不影响其他客户端或大厅读取。
func (c *Client) SlowTeamWrites() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.opts.TeamInterval < 300*time.Millisecond {
		c.opts.TeamInterval = min(300*time.Millisecond, c.opts.TeamInterval+25*time.Millisecond)
		c.status.TeamIntervalMS = c.opts.TeamInterval.Milliseconds()
	}
}

// TeamEdit 每项只发送一条指令。空队名和 0 号落点都是可显式指定的值。
type TeamEdit struct {
	TeamID     int
	Name       *string
	SpawnPoint *int
}

type teamFrame struct {
	cmd  command
	body []byte
}

// SetTeams 只确认整批请求已被接收。游戏没有请求编号，调用方必须完整回读后再继续。
func (c *Client) SetTeams(ctx context.Context, edits []TeamEdit) error {
	if len(edits) == 0 || len(edits) > MaxTeamEdits {
		return errInvalid
	}
	// 在第一条发出之前验证并冻结全部内容，后续不再访问调用方的指针。
	frames := make([]teamFrame, len(edits))
	for i, e := range edits {
		fields := map[string]any{"teamId": e.TeamID}
		switch {
		case e.Name != nil && e.SpawnPoint == nil && validTeamName(e.TeamID, *e.Name):
			frames[i].cmd = setName
			fields["teamName"] = *e.Name
		case e.SpawnPoint != nil && e.Name == nil && validSpawnPoint(e.TeamID, *e.SpawnPoint):
			frames[i].cmd = setSpawn
			fields["spawnPoint"] = *e.SpawnPoint
		default:
			return errInvalid
		}
		body, err := c.marshalRequest(frames[i].cmd, fields)
		if err != nil {
			return err
		}
		frames[i].body = body
	}
	return c.run(ctx, true, func(epoch <-chan struct{}) error {
		return c.sendTeamBatch(ctx, epoch, frames)
	})
}

// 全部字段由 Client.mu 保护。wake 只通知状态发生变化，不能用作 ACK 计数器。
type teamBatch struct {
	sent, received int
	deadlines      [MaxTeamEdits]time.Time
	rejected       error
	wake           chan struct{}
}

func (b *teamBatch) notify() {
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

func (b *teamBatch) offer(raw []byte, m message) bool {
	// 没有在途指令时的重复 ACK 不能抵扣尚未发出的指令。
	if b.sent == 0 || b.received < b.sent && !time.Now().Before(b.deadlines[b.received]) {
		return false
	}
	// 队名和落点的确认格式相同，均可附带大厅数据。拒绝其他事件和读取结果。
	switch m.kind() {
	case "", "response", "requeststatus", "custommatchlobbyplayers":
	default:
		return false
	}
	if nested := m["response"]; nested != nil {
		raw, m = nested, object(nested)
	}
	res, ok := unpack(raw, m, setName)
	if !ok || res.err == nil && !teamACK(m) {
		return false
	}
	if res.err != nil && b.rejected == nil {
		b.rejected = res.err
		b.notify()
	}
	if b.received >= b.sent {
		// 即使重复的成功 ACK 已经填满计数，额外的拒绝也应阻止下一条。
		return false
	}
	b.received++
	b.notify()
	return true
}

// 排除混入 success 的请求回显、无关事件或未知载荷。单独的 success:true
// 是实机的正常回复，不能据此确认改动具体落在哪一队。
func teamACK(m message) bool {
	for k := range m {
		switch k {
		case "success", "result", "status", "statusCode", "category", "timestamp", "@type", "teams", "players", "playerToken":
		default:
			return false
		}
	}
	if raw := m["result"]; raw != nil && string(raw) != "null" {
		result := object(raw)
		if nested := result["value"]; nested != nil && result.kind() == "" {
			result = object(nested)
		}
		return result != nil && (len(result) == 0 || result.kind() != "" || result["status"] != nil || result["teams"] != nil || result["players"] != nil)
	}
	return true
}

func (c *Client) sendTeamBatch(ctx context.Context, epoch <-chan struct{}, frames []teamFrame) error {
	b := &teamBatch{wake: make(chan struct{}, 1)}
	c.mu.Lock()
	c.batch = b
	var closeReason string
	defer func() {
		c.batch = nil
		c.mu.Unlock()
		if closeReason != "" {
			c.shutdown(closeReason)
		}
	}()
	for {
		if err := c.checkLocked(ctx, epoch, true); err != nil {
			if b.received < b.sent && ctx.Err() != nil {
				closeReason = "等待批量回复时取消了操作"
			}
			return err
		}
		// 首次拒绝立即停止发新请求，已发送的请求仍须收齐回复，避免污染下一次操作。
		canSend := b.rejected == nil && b.sent < len(frames) && b.sent-b.received < maxInFlight
		if !canSend && b.received == b.sent {
			return b.rejected
		}
		now := time.Now()
		var wakeAt time.Time
		if b.received < b.sent {
			wakeAt = b.deadlines[b.received]
			if !now.Before(wakeAt) {
				closeReason = "等待批量回复超时"
				return ErrTimeout
			}
		}
		if canSend {
			next := c.lastSent.Add(c.opts.TeamInterval)
			if !now.Before(next) {
				f := frames[b.sent]
				deadline := now.Add(c.opts.Timeout)
				b.deadlines[b.sent] = deadline
				if !wakeAt.IsZero() && wakeAt.Before(deadline) {
					deadline = wakeAt
				}
				if err := c.writeLocked(ctx, f.cmd, f.body, deadline); err != nil {
					closeReason = "发送批量指令失败"
					return err
				}
				b.sent++
				continue
			}
			if wakeAt.IsZero() || next.Before(wakeAt) {
				wakeAt = next
			}
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-c.done:
		case <-epoch:
		case <-b.wake:
		case <-time.After(time.Until(wakeAt)):
		}
		c.mu.Lock()
	}
}

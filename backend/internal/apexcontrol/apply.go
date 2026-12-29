package apexcontrol

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
	"github.com/google/uuid"
)

type operation struct {
	hub      *Hub
	c        *conn
	job      *Job
	cfg      Config
	previous *saved
	epoch    uint64
	initial  apexwire.Room
	last     *apexwire.Room
	undo     *saved
	noUndo   bool
	stop     context.Context
	ctx      context.Context
	sentChat bool
	started  time.Time
	readTime time.Duration
	reads    int
	retried  int
}

// Start 在持锁时领取唯一的操作票据，重复点击、旧页面和已断开的连接均不能重放。
func (h *Hub) Start(id, ticket, event, action string, cfg Config, complete func(Job)) (*Session, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c, err := h.lookup(id, ticket)
	if err != nil {
		return nil, err
	}
	if event == "" || c.bound != event || c.room == nil {
		return nil, errors.New("请先将此客户端绑定到当前赛事。")
	}
	st := c.game.Status()
	if st.InGame || st.Epoch != c.epoch {
		return nil, apexwire.ErrInGame
	}
	if err := checkRoom(*c.room, h.Mode()); err != nil {
		return nil, err
	}
	// 过渡期只允许在当前图同步队名和落点。还原点只能来自同一进程内的成功核对。
	if h.Mode() == Lineup && action != "restore" && (action != "apply" || cfg.Scope != Lineup) {
		return nil, errors.New("服务器只开放当前地图的队名与落点同步，不能切图、改禁用或发公告。")
	}
	switch action {
	case "apply":
		cfg.Slots = slices.Clone(cfg.Slots)
		for i := range cfg.Slots {
			cfg.Slots[i].Spots = maps.Clone(cfg.Slots[i].Spots)
		}
		cfg.Bans = slices.Clone(cfg.Bans)
		if _, err := targetFor(*c.room, cfg); err != nil {
			return nil, err
		}
	case "restore":
		if c.undo == nil || c.undo.epoch != st.Epoch {
			return nil, errors.New("没有可安全还原的配置。")
		}
	case "announce":
		if time.Since(c.lastChat) < 15*time.Second {
			return nil, errors.New("请勿重复发送公告。")
		}
		if _, err := announcement(*c.room); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("未知操作。")
	}
	stop, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.busy = true
	c.ticket = uuid.NewString()
	c.job = &Job{ID: uuid.NewString(), State: "running", Action: action, Game: cfg.Game, Message: "核对游戏房间"}
	op := &operation{hub: h, c: c, job: c.job, cfg: cfg, epoch: c.epoch, initial: cloneRoom(*c.room), previous: c.undo, undo: c.undo, stop: stop}
	go op.execute(complete)
	return view(c), nil
}

func (o *operation) execute(complete func(Job)) {
	o.started = time.Now()
	ctx, cancel := context.WithTimeout(o.stop, 3*time.Minute)
	defer cancel()
	o.ctx = ctx
	var err error
	defer func() {
		if recover() != nil {
			err = errors.New("操作意外中断，请重新读取大厅。")
		}
		result := o.finish(err)
		if complete != nil {
			complete(result)
		}
	}()
	err = o.run()
}

func (o *operation) finish(err error) Job {
	h, c, j := o.hub, o.c, o.job
	h.mu.Lock()
	defer h.mu.Unlock()
	j.DurationMS = time.Since(o.started).Milliseconds()
	j.ReadMS, j.Reads, j.Retried = o.readTime.Milliseconds(), o.reads, o.retried
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	c.busy = false
	c.ticket = uuid.NewString()
	c.undo = o.undo
	if o.sentChat {
		c.lastChat = time.Now()
	}
	if o.last != nil {
		if o.last.Token != o.initial.Token {
			c.reset()
			c.job = j
			err = errors.New("房间已更换，已解除绑定。")
		} else {
			c.room = o.last
			c.readAt = time.Now()
		}
	}
	if err == nil {
		j.State = "done"
		j.Message = "配置与 Apex 读回一致"
		if j.Action == "restore" {
			j.Message = "已还原并核对原配置"
		}
		if j.Action == "announce" {
			j.Message = "游戏已接收这条公告"
		}
	} else {
		j.State = "failed"
		j.Message = err.Error()
		if errors.Is(err, context.DeadlineExceeded) {
			j.Message = "核对超时，请重新读取大厅。"
		}
		if errors.Is(err, context.Canceled) {
			j.Message = "已停止后续指令，请核对当前房间。"
		}
		if c.undo != nil && (c.room == nil || !c.undo.matches(*c.room)) {
			// 观察结果与已知的两种状态都不符，不能覆盖外部修改。
			c.undo = nil
		}
	}
	if o.noUndo {
		c.undo = nil
		j.Message += " 跨图旧编号无法还原，请核对读回结果。"
	}
	return *j
}

func (o *operation) guard() error {
	if o.stop.Err() != nil {
		return context.Canceled
	}
	if o.ctx.Err() != nil {
		return o.ctx.Err()
	}
	st := o.c.game.Status()
	if st.InGame || st.Epoch != o.epoch {
		return apexwire.ErrInGame
	}
	select {
	case <-o.c.game.Done():
		return apexwire.ErrClosed
	default:
		return nil
	}
}

func (o *operation) read() (apexwire.Room, error) {
	if err := o.guard(); err != nil {
		return apexwire.Room{}, err
	}
	started := time.Now()
	r, err := o.c.game.Read(o.ctx)
	o.readTime += time.Since(started)
	o.reads++
	if err != nil {
		return r, err
	}
	o.last = &r
	if err = o.guard(); err != nil {
		return r, err
	}
	if r.Token != o.initial.Token {
		return r, ErrStale
	}
	if err = checkRoom(r, o.hub.Mode()); err != nil {
		return r, err
	}
	if !o.initial.SameMembers(r) {
		return r, errors.New("房间成员、观察者或队位人数发生变化，请核对后再操作。")
	}
	if o.job.Action == "apply" && o.cfg.VerifyPlan != nil {
		if err := o.cfg.VerifyPlan(o.ctx); err != nil {
			return r, err
		}
	}
	return r, nil
}

func (o *operation) progress(label string, done, total int) {
	o.hub.mu.Lock()
	defer o.hub.mu.Unlock()
	o.job.Message = label
	o.job.Done = done
	o.job.Total = total
}

func (o *operation) run() error {
	start, err := o.read()
	if err != nil {
		return err
	}
	if o.job.Action == "restore" {
		if !o.previous.matches(start) {
			return errChanged
		}
	} else if !sameConfig(o.initial, start) {
		return errChanged
	}
	if o.job.Action == "announce" {
		msg, err := announcement(start)
		if err != nil {
			return err
		}
		preview, err := announcement(o.initial)
		if err != nil || preview != msg {
			return errChanged
		}
		if err = o.guard(); err != nil {
			return err
		}
		o.sentChat = true
		return o.c.game.SendChat(o.ctx, msg)
	}
	var goal apexwire.Room
	if o.job.Action == "restore" {
		goal = o.previous.before
	} else {
		goal, err = targetFor(start, o.cfg)
		if err != nil {
			return err
		}
	}
	actions := changes(start, goal)
	if len(actions) > 0 {
		original := start
		if o.job.Action == "restore" {
			original = goal
		}
		o.undo = &saved{before: original, current: start, epoch: o.epoch}
		o.noUndo = o.job.Action == "apply" && o.cfg.Scope == Lineup && o.cfg.ReplaceStale
	}
	expected := start
	batch, fast := o.c.game.(teamBatcher)
	fast = fast && batch.PipelineEnabled()
	mapWithBan := false
	if fast {
		actions, mapWithBan = groupChanges(actions)
	}
	for i := 0; i < len(actions); i++ {
		a := actions[i]
		if err = o.guard(); err != nil {
			return err
		}
		if fast && a.team != nil {
			end := teamBatchEnd(actions, i)
			next := cloneRoom(expected)
			for _, edit := range actions[i:end] {
				edit.update(&next)
			}
			o.progress(teamBatchLabel(actions[i:end]), i, len(actions))
			if err = o.pushTeams(batch, actions[i:end], expected, next); err != nil {
				return err
			}
			expected = next
			i = end - 1
			continue
		}
		o.progress(a.label, i, len(actions))
		next := cloneRoom(expected)
		a.update(&next)
		o.undo.possible = &next
		if err = a.send(o.ctx, o.c.game); err != nil {
			// 错误回复和实际生效有时不同，保留两种可能值以便安全还原。
			if observed, readErr := o.read(); readErr == nil && o.undo.matches(observed) {
				o.undo.current = observed
				o.undo.possible = nil
			}
			return err
		}
		expected = next
		// 切图、禁用等不与队伍批次混发。兼容模式仍按原有频率读回。
		if fast || a.mapChange || o.hub.Mode() == "test" || (i+1)%4 == 0 || i+1 == len(actions) {
			if err = o.verify(expected); err != nil {
				return err
			}
			o.undo.current = expected
			o.undo.possible = nil
		} else {
			o.undo.current = expected
		}
		if a.mapChange && !mapWithBan {
			// 之前实测遇到过短暂切换后又被其他控制端改回，二次读取后才允许写落点。
			if err = o.verify(expected); err != nil {
				return err
			}
		}
	}
	o.progress("核对地图、队名、落点和禁用", len(actions), len(actions))
	// 加速模式的每个阶段已经完整回读。最后一次核对同时覆盖整房目标。
	if fast {
		if o.last == nil || !sameConfig(*o.last, goal) {
			return errChanged
		}
	} else if err = o.verify(goal); err != nil {
		return err
	}
	if o.job.Action == "restore" {
		o.undo = nil
	}
	return nil
}

func (o *operation) verify(expected apexwire.Room) error {
	observed, err := o.read()
	if err != nil {
		return err
	}
	if !sameConfig(expected, observed) {
		return errChanged
	}
	return o.publish(observed)
}

func (o *operation) publish(observed apexwire.Room) error {
	// 每批核对后立即更新页面。只发布实际读回的状态，不展示计划中的队名或编号。
	o.hub.mu.Lock()
	defer o.hub.mu.Unlock()
	if o.hub.clients[o.c.id] != o.c || o.c.job != o.job {
		return ErrStale
	}
	if err := o.guard(); err != nil {
		return err
	}
	o.c.room = &observed
	o.c.readAt = time.Now()
	return nil
}

type change struct {
	label     string
	mapChange bool
	send      func(context.Context, GameClient) error
	update    func(*apexwire.Room)
	team      *apexwire.TeamEdit
}

func changes(from, to apexwire.Room) []change {
	out := []change{}
	if from.Settings.PlaylistName != to.Settings.PlaylistName {
		out = append(out, change{"切换地图并复核", true,
			func(ctx context.Context, g GameClient) error { return g.SetSettings(ctx, to.Settings) },
			func(r *apexwire.Room) { r.Settings = to.Settings }, nil})
	}
	addPoint := func(i, n int) {
		out = append(out, change{fmt.Sprintf("第 %d 队 · 落点", i+1), false,
			func(ctx context.Context, g GameClient) error { return g.SetSpawnPoint(ctx, i+2, n) },
			func(r *apexwire.Room) { r.Teams[i].SpawnPoint = n }, &apexwire.TeamEdit{TeamID: i + 2, SpawnPoint: &n}})
	}
	// 先解除被交换的旧落点，避免下一支队写入时游戏判重。
	current := cloneRoom(from)
	for i, t := range current.Teams {
		if t.SpawnPoint > 0 && t.SpawnPoint != to.Teams[i].SpawnPoint && slices.ContainsFunc(to.Teams, func(other apexwire.Team) bool { return other.SpawnPoint == t.SpawnPoint }) {
			addPoint(i, -1)
			current.Teams[i].SpawnPoint = -1
		}
	}
	for i, t := range to.Teams {
		if current.Teams[i].Name != t.Name {
			out = append(out, change{fmt.Sprintf("第 %d 队 · 队名", i+1), false,
				func(ctx context.Context, g GameClient) error { return g.SetTeamName(ctx, t.ID, t.Name) },
				func(r *apexwire.Room) { r.Teams[i].Name = t.Name }, &apexwire.TeamEdit{TeamID: t.ID, Name: &t.Name}})
		}
		if current.Teams[i].SpawnPoint != t.SpawnPoint {
			addPoint(i, t.SpawnPoint)
		}
	}
	if !slices.Equal(bannedRefs(from), bannedRefs(to)) {
		out = append(out, change{"设置英雄禁用", false,
			func(ctx context.Context, g GameClient) error { return g.SetLegendBan(ctx, bannedRefs(to)) },
			func(r *apexwire.Room) { r.Legends = slices.Clone(to.Legends) }, nil})
	}
	return out
}

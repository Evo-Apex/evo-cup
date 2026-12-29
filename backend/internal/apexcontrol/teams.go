package apexcontrol

import (
	"context"
	"fmt"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
)

// 可选的批量接口。观察者的进局、取消和断线仍由同一条连接检查。
type teamBatcher interface {
	PipelineEnabled() bool
	SetTeams(context.Context, []apexwire.TeamEdit) error
}

// 同种字段一起写，避免连续改同一支队。切图后先读回，再应用禁用并完整读回，
// 这次读回同时作为分配落点前的第二次地图确认。
func groupChanges(actions []change) ([]change, bool) {
	var maps, bans, release, names, points []change
	for _, a := range actions {
		switch {
		case a.mapChange:
			maps = append(maps, a)
		case a.team == nil:
			bans = append(bans, a)
		case a.team.Name != nil:
			names = append(names, a)
		case *a.team.SpawnPoint == -1:
			release = append(release, a)
		default:
			points = append(points, a)
		}
	}
	out := make([]change, 0, len(actions))
	out = append(out, maps...)
	both := len(maps) > 0 && len(bans) > 0
	if both {
		out = append(out, bans...)
	}
	out = append(out, names...)
	out = append(out, release...)
	out = append(out, points...)
	if !both {
		out = append(out, bans...)
	}
	return out, both
}

func teamBatchEnd(actions []change, start int) int {
	// 交换落点时，先确认旧点已全部释放，不能和重新分配混在同一批。
	release := func(e *apexwire.TeamEdit) bool { return e.SpawnPoint != nil && *e.SpawnPoint == -1 }
	first := actions[start].team
	end := start + 1
	for end < len(actions) && end-start < apexwire.MaxTeamEdits {
		e := actions[end].team
		if e == nil || (e.Name == nil) != (first.Name == nil) || release(e) != release(first) {
			break
		}
		end++
	}
	return end
}

func teamBatchLabel(batch []change) string {
	first, last := batch[0].team.TeamID-1, batch[len(batch)-1].team.TeamID-1
	if len(batch) == 1 {
		return batch[0].label
	}
	if first == last {
		return fmt.Sprintf("核对第 %d 队", first)
	}
	field := "落点"
	if batch[0].team.Name != nil {
		field = "队名"
	}
	return fmt.Sprintf("核对第 %d 至 %d 队的%s", first, last, field)
}

// 部分应用时，每一个字段只能是本批前的原值或本批预期值。
// 出现其他变化时不得把外部编辑纳入还原点。
func teamSubset(before, goal, got apexwire.Room) bool {
	if len(before.Teams) != len(got.Teams) || len(before.Teams) != len(goal.Teams) {
		return false
	}
	candidate := cloneRoom(before)
	for i, t := range got.Teams {
		if t.Name == goal.Teams[i].Name {
			candidate.Teams[i].Name = t.Name
		}
		if t.SpawnPoint == goal.Teams[i].SpawnPoint {
			candidate.Teams[i].SpawnPoint = t.SpawnPoint
		}
	}
	return sameConfig(candidate, got)
}

func (o *operation) pushTeams(g teamBatcher, batch []change, before, goal apexwire.Room) error {
	for pass := 0; ; pass++ {
		edits := missingTeams(batch, before)
		if len(edits) == 0 {
			return errChanged
		}
		if pass > 0 {
			o.retried += len(edits)
			o.hub.mu.Lock()
			o.job.Message = fmt.Sprintf("补写 %d 个未生效的%s", len(edits), teamField(edits[0]))
			o.hub.mu.Unlock()
		}
		if err := o.guard(); err != nil {
			return err
		}
		o.undo.possible = &goal
		var writeErr error
		if pass < 2 {
			writeErr = g.SetTeams(o.ctx, edits)
		} else {
			// 若放慢后仍有遗漏，最后一次逐条等待回复，避免无限重发。
			for _, e := range edits {
				if err := o.guard(); err != nil {
					return err
				}
				if e.Name != nil {
					writeErr = o.c.game.SetTeamName(o.ctx, e.TeamID, *e.Name)
				} else {
					writeErr = o.c.game.SetSpawnPoint(o.ctx, e.TeamID, *e.SpawnPoint)
				}
				if writeErr != nil {
					break
				}
			}
		}
		for check := 0; check < 2; check++ {
			got, err := o.read()
			if err != nil {
				return err
			}
			if !teamSubset(before, goal, got) {
				return errChanged
			}
			o.undo.current = got
			o.undo.possible = nil
			if writeErr != nil {
				return writeErr
			}
			if sameConfig(got, goal) {
				return o.publish(got)
			}
			// 下一次检查只允许未生效字段向目标推进，不能覆盖已确认字段上的外部改动。
			before = got
			if check == 0 {
				select {
				case <-o.ctx.Done():
					return o.ctx.Err()
				case <-time.After(100 * time.Millisecond):
				}
			}
		}
		left := missingTeams(batch, before)
		if len(left) == 0 {
			return errChanged
		}
		if pass >= 2 {
			return fmt.Errorf("第 %d 队的%s未生效，已停止后续写入。", left[0].TeamID-1, teamField(left[0]))
		}
		if err := o.publish(before); err != nil {
			return err
		}
		if p, ok := g.(interface{ SlowTeamWrites() }); ok {
			p.SlowTeamWrites()
		}
	}
}

func teamField(edit apexwire.TeamEdit) string {
	if edit.Name != nil {
		return "队名"
	}
	return "落点"
}

func missingTeams(batch []change, got apexwire.Room) []apexwire.TeamEdit {
	var out []apexwire.TeamEdit
	for _, a := range batch {
		e := *a.team
		t := got.Teams[e.TeamID-2]
		if e.Name != nil && t.Name != *e.Name || e.SpawnPoint != nil && t.SpawnPoint != *e.SpawnPoint {
			out = append(out, e)
		}
	}
	return out
}

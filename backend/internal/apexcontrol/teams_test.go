package apexcontrol

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/apexrules"
	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
)

type batchGame struct {
	*fakeGame
	batches []int
}

func (g *batchGame) PipelineEnabled() bool { return true }

func (g *batchGame) SetTeams(ctx context.Context, edits []apexwire.TeamEdit) error {
	g.batches = append(g.batches, len(edits))
	for _, edit := range edits {
		var err error
		if edit.Name != nil {
			err = g.SetTeamName(ctx, edit.TeamID, *edit.Name)
		} else {
			err = g.SetSpawnPoint(ctx, edit.TeamID, *edit.SpawnPoint)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func bindBatch(t *testing.T, g *fakeGame) (*Hub, *batchGame) {
	t.Helper()
	h, b := NewHub("test"), &batchGame{fakeGame: g}
	if !h.Attach(clientID, b, time.Now().Add(time.Minute)) {
		t.Fatal("模拟客户端连接失败")
	}
	t.Cleanup(func() { h.Disconnect(clientID) })
	bindClient(t, h, clientID, eventID)
	return h, b
}

func batchConfig() Config {
	m, _ := apexrules.FindMap(world)
	cfg := Config{Game: 2, Scope: All, Playlist: world, Bans: []string{"pathfinder"}}
	for i := range 20 {
		cfg.Slots = append(cfg.Slots, Slot{Slot: i + 1, Name: fmt.Sprintf("测试%02d", i+1), Spots: map[string]string{world: m.Spots[i].ID}})
	}
	return cfg
}

func TestBatchRoomRoundTrip(t *testing.T) {
	f := newGame("room")
	f.room.Settings.PlaylistName = storm
	before := cloneRoom(f.room)
	h, g := bindBatch(t, f)
	cfg := batchConfig()
	s := runJob(t, h, "apply", cfg, "done")
	if !s.Undo || s.Job.Done != 42 || len(g.writes) != 42 || g.reads != 6 || s.Job.Reads != 5 || !slices.Equal(g.batches, []int{20, 20}) || g.writes[0].kind != "map" || g.writes[1].kind != "ban" || g.writes[21].kind != "name" || g.writes[22].kind != "point" {
		t.Fatalf("切图和禁用必须独立发送，每批完成须完整回读，批次 %v，查询轮次 %d", g.batches, g.reads)
	}
	s = runJob(t, h, "apply", cfg, "done")
	if !s.Undo || s.Job.Total != 0 || len(g.writes) != 42 || s.Job.Reads != 1 {
		t.Fatal("重复应用写入或丢失了还原点")
	}
	s = runJob(t, h, "restore", Config{}, "done")
	if s.Undo || !reflect.DeepEqual(g.room, before) || len(g.writes) != 84 {
		t.Fatal("还原后与最初房间不一致")
	}
}

func TestBatchStopsAndRestoresPartial(t *testing.T) {
	for _, kind := range []string{"failure", "late"} {
		t.Run(kind, func(t *testing.T) {
			h, g := bindBatch(t, newGame("room"))
			before := cloneRoom(g.room)
			switch kind {
			case "failure":
				g.fail = 3
			case "late":
				g.lateErr = 3
			}
			s := runJob(t, h, "apply", batchConfig(), "failed")
			if !s.Undo || s.Job.Done != 0 || len(g.batches) != 1 || len(g.writes) != 3 || s.Room.Teams[0].Name == "" || s.Room.Teams[5].Name != "" || s.Job.Retried != 0 {
				t.Fatal("异常后继续写入、误报整批成功或丢失可还原的部分")
			}
			runJob(t, h, "restore", Config{}, "done")
			if !reflect.DeepEqual(g.room, before) {
				t.Fatal("未按实际生效的字段还原")
			}
		})
	}
}

func TestBatchRefusesExternalChange(t *testing.T) {
	for _, kind := range []string{"foreign", "map", "player", "room", "ban"} {
		t.Run(kind, func(t *testing.T) {
			h, g := bindBatch(t, newGame("room"))
			g.onRead = func(g *fakeGame, n int) {
				if n != 3 {
					return
				}
				switch kind {
				case "foreign":
					g.room.Teams[3].Name = "外部变更"
				case "map":
					g.room.Settings.PlaylistName = storm
				case "player":
					g.room.Players++
					g.room.Teams[0].Players++
				case "room":
					g.room.Token = "other"
				case "ban":
					g.room.Legends[2].Banned = true
				}
			}
			s := runJob(t, h, "apply", batchConfig(), "failed")
			if len(g.writes) != 20 || len(g.batches) != 1 || kind != "player" && s.Undo {
				t.Fatalf("外部变化后不应继续写入或覆盖，%+v", s)
			}
		})
	}
}

func TestBatchReleasesSpotsBeforeSwap(t *testing.T) {
	f := newGame("room")
	f.room.Teams[0].SpawnPoint, f.room.Teams[1].SpawnPoint = 2, 1
	h, g := bindBatch(t, f)
	cfg := batchConfig()
	cfg.Scope = Drops
	cfg.Slots = cfg.Slots[:2]
	runJob(t, h, "apply", cfg, "done")
	if !slices.Equal(g.batches, []int{2, 2}) || g.writes[0].n != -1 || g.writes[1].n != -1 || g.writes[2].n != 1 || g.writes[3].n != 2 {
		t.Fatal("必须先释放并核对，才能分配互换的落点")
	}
}

func TestBatchRepairsOnlyConfirmedMiss(t *testing.T) {
	for _, kind := range []string{"miss", "delayed", "regression", "permanent", "recovered"} {
		t.Run(kind, func(t *testing.T) {
			h, g := bindBatch(t, newGame("room"))
			g.miss = 3
			cfg := namesConfig()
			want := "done"
			var retries int
			switch kind {
			case "miss":
				retries = 1
			case "permanent":
				want = "failed"
				retries = 2
			case "recovered":
				retries = 2
			case "regression":
				want = "failed"
			}
			g.onRead = func(g *fakeGame, n int) {
				if n == 4 {
					switch kind {
					case "delayed":
						g.room.Teams[2].Name = cfg.Slots[2].Name
					case "regression":
						g.room.Teams[0].Name = ""
					}
				}
				if kind == "permanent" || kind == "recovered" && n < 7 {
					g.room.Teams[2].Name = ""
				}
			}
			s := runJob(t, h, "apply", cfg, want)
			if s.Job.Retried != retries || len(g.writes) != 3+retries {
				t.Fatalf("重试数错误 %+v %+v", s.Job, g.writes)
			}
			for _, w := range g.writes[3:] {
				if w.id != 4 || w.kind != "name" {
					t.Fatal("重复写入了已经生效的字段")
				}
			}
			if want == "done" && s.Room.Teams[2].Name != cfg.Slots[2].Name {
				t.Fatal("不应误报成功")
			}
			if kind == "regression" && s.Undo {
				t.Fatal("不能还原覆盖其他人的修改")
			}
		})
	}
}

package apexwire

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func (g game) expectRoomPipeline() {
	g.t.Helper()
	g.want(settingsRequest)
	g.want(legendRequest)
	g.want(lobbyRequest)
}

func TestRoomPipelineOutOfOrder(t *testing.T) {
	c, g := pair(t, Options{Interval: time.Millisecond, Pipeline: true})
	if !c.PipelineEnabled() {
		t.Fatal("未启用加速")
	}
	ctx := t.Context()
	var room Room
	done := async(func() error { var err error; room, err = c.Read(ctx); return err })
	g.expectRoomPipeline()
	write := async(func() error { return c.SetTeamName(ctx, 2, "Evo") })
	g.send(`[{"success":true},{"category":"observerSwitched","playlistName":"bad"},{"playerToken":"room","players":[{"teamId":1}],"teams":[{"id":2,"name":"甲队","spawnPoint":16}]}]`)
	g.send(`[{"success":true},{"teams":[{"id":2}]},{"gameMessage":{"response":{"success":true,"result":{"@type":"type.googleapis.com/rtech.liveapi.CustomMatch_LegendBanStatus","value":{"legends":[{"reference":"crypto","banned":true}]}}}}}]`)
	g.send(`{"playlistName":"des_new_spawn_pm"}`)
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	if room.Token != "room" || room.Observers != 1 || room.Settings.PlaylistName != "des_new_spawn_pm" || len(room.Teams) != 1 || room.Teams[0].SpawnPoint != 16 || len(room.Legends) != 1 || !room.Legends[0].Banned {
		t.Fatalf("读回有误 %+v", room)
	}
	g.want(nameRequest)
	g.send(`{"success":true}`)
	if err := wait(t, write); err != nil {
		t.Fatal(err)
	}
	if st := c.Status(); st.Sent != 4 || st.Matched != 4 {
		t.Fatal("重复帧影响计数")
	}
}

func TestRoomPipelineStops(t *testing.T) {
	for _, kind := range []string{"timeout", "cancel", "match", "binary", "invalid", "reject"} {
		t.Run(kind, func(t *testing.T) {
			timeout := time.Second
			if kind == "timeout" {
				timeout = 130 * time.Millisecond
			}
			c, g := pair(t, Options{Interval: time.Millisecond, Pipeline: true, Timeout: timeout})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var room Room
			done := async(func() error { var err error; room, err = c.Read(ctx); return err })
			g.expectRoomPipeline()
			var want error
			switch kind {
			case "timeout":
				g.send(`[{"success":true},{"success":true},{"success":true}]`)
				want = ErrTimeout
			case "cancel":
				cancel()
				want = context.Canceled
			case "match":
				g.send(`[{"playlistName":"other"},{"category":"matchSetup"},{"teams":[{"id":2}]}]`)
				want = ErrInGame
			case "binary":
				if err := g.WriteMessage(websocket.BinaryMessage, []byte{1, 2, 3}); err != nil {
					t.Fatal(err)
				}
				want = ErrFormat
			case "invalid":
				g.send(`[{"playlistName":"other"},{"legends":[]},{"teams":[{"id":2}]}]`)
			case "reject":
				g.send(`[{"playlistName":"other"},{"legends":[{"reference":"path"}]},{"success":false,"status":"not in lobby"}]`)
			}
			if err := wait(t, done); err == nil || want != nil && !errors.Is(err, want) || room.Settings.PlaylistName != "" || len(room.Teams) > 0 {
				t.Fatalf("请求错误或泄漏部分快照 %v", err)
			}
			switch kind {
			case "timeout", "cancel":
				wait(t, c.Done())
			case "match":
				if !c.Status().InGame {
					t.Fatal("进局信号未锁定")
				}
			case "reject", "invalid":
				next := async(func() error { _, err := c.Read(ctx); return err })
				g.expectRoomPipeline()
				g.send(`[{"playlistName":"other"},{"legends":[{"reference":"path"}]},{"teams":[{"id":2}]}]`)
				if err := wait(t, next); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

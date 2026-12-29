package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
	"github.com/gorilla/websocket"
)

func writeAt(t *testing.T, r *room, at time.Time, action string, ok bool) {
	t.Helper()
	got := r.handle([]byte(`{"withAck":true,`+action+`}`), at)
	if got != (ack{Success: ok}) {
		t.Fatalf("写入应答错误，预期 success=%t", ok)
	}
}

func TestTeamCooldownUsesReceivedTime(t *testing.T) {
	r := newRoom()
	r.writes.cooldown = 100 * time.Millisecond
	start := time.Unix(1700000000, 0)
	at := func(ms int) time.Time { return start.Add(time.Duration(ms) * time.Millisecond) }
	name := `"customMatch_SetTeamName":{"teamId":2,"teamName":"A"}`
	spot := `"customMatch_SetSpawnPoint":{"teamId":3,"spawnPoint":8}`
	writeAt(t, r, at(0), name, true)
	writeAt(t, r, at(15), `"customMatch_SetTeamName":{"teamId":2}`, false)
	writeAt(t, r, at(85), `"customMatch_SetSpawnPoint":{"teamId":3,"spawnPoint":22}`, false)
	writeAt(t, r, at(99), spot, true)
	if r.teams[2].Name != "A" || r.teams[3].SpawnPoint != 0 {
		t.Fatal("冷却内跨队跨操作应确认成功但不改大厅")
	}
	writeAt(t, r, at(100), spot, true)
	if r.teams[3].SpawnPoint != 8 {
		t.Fatal("忽略的请求不应重置冷却，恰好到期应恢复")
	}
	writeAt(t, r, at(105), `"customMatch_SetSpawnPoint":{"teamId":2,"spawnPoint":8}`, false)
	writeAt(t, r, at(199), `"customMatch_SetTeamName":{"teamId":2,"teamName":""}`, true)
	if r.teams[2].Name != "A" {
		t.Fatal("已接受的落点写入应冷却后续队名")
	}
	writeAt(t, r, at(200), `"customMatch_SetTeamName":{"teamId":2,"teamName":""}`, true)
	if r.teams[2].Name != "" {
		t.Fatal("冷却结束后应恢复正常")
	}
}

func TestMissOnceCountsOnlyValidTeamWrites(t *testing.T) {
	r := newRoom()
	r.writes.missOnce = 2
	at := time.Unix(1700000000, 0)
	writeAt(t, r, at, `"customMatch_SetTeamName":{"teamId":2,"teamName":"A"}`, true)
	writeAt(t, r, at, `"customMatch_SetTeamName":{"teamId":1,"teamName":"B"}`, false)
	writeAt(t, r, at, `"customMatch_SetSpawnPoint":{"teamId":2,"spawnPoint":23}`, false)
	writeAt(t, r, at, `"customMatch_SetSettings":{"playlistName":"tropic_new_spawn_pm","adminChat":true,"teamRename":true,"selfAssign":true,"aimAssist":true,"anonMode":false,"fillBotsMode":0}`, true)
	writeAt(t, r, at, `"customMatch_SetLegendBan":{"legendRefs":["pathfinder"]}`, true)
	settings := r.handle([]byte(`{"withAck":true,"customMatch_GetSettings":{}}`), at).(apexwire.Settings)
	if settings.PlaylistName != "tropic_new_spawn_pm" {
		t.Fatal("地图操作不应受影响")
	}
	bans := r.handle([]byte(`{"withAck":true,"customMatch_GetLegendBanStatus":{}}`), at).(eventAfterACK)
	banned := false
	for _, l := range bans["legends"].([]apexwire.Legend) {
		if l.Reference == "pathfinder" {
			banned = l.Banned
		}
	}
	if !banned {
		t.Fatal("禁用操作不应受影响")
	}
	spot := `"customMatch_SetSpawnPoint":{"teamId":2,"spawnPoint":23}`
	writeAt(t, r, at, spot, true)
	if r.teams[2].SpawnPoint != 0 || r.teams[2].Name != "A" {
		t.Fatal("只应忽略第二条有效队伍写入")
	}
	writeAt(t, r, at, spot, true)
	if r.teams[2].SpawnPoint != 23 {
		t.Fatal("重试后应正常落地")
	}
}

func TestTeamFaultFlagsOverLoopback(t *testing.T) {
	args := []string{"-playlist", "tropic_new_spawn_pm", "-rtt", "10ms", "-split-ack", "-miss-team-once", "1", "-team-cooldown", "1h"}
	localPipeline(t, args, 0, func(conn *websocket.Conn) {
		// 首条有效写入只确认；第二条应立即生效；第三条被冷却忽略。
		commands := []string{
			`"customMatch_SetTeamName":{"teamId":1,"teamName":"INVALID"}`,
			`"customMatch_SetTeamName":{"teamId":2,"teamName":"TEST-NAME"}`,
			`"customMatch_SetSpawnPoint":{"teamId":2,"spawnPoint":23}`,
			`"customMatch_SetTeamName":{"teamId":3,"teamName":"LATE"}`,
			`"customMatch_SetSpawnPoint":{"teamId":3,"spawnPoint":23}`,
			`"customMatch_GetLobbyPlayers":{}`,
		}
		for _, cmd := range commands {
			raw := fmt.Sprintf(`{"withAck":true,%s}`, cmd)
			if err := conn.WriteMessage(websocket.TextMessage, []byte(raw)); err != nil {
				t.Fatal("发送模拟请求失败")
			}
		}
		for i, want := range []bool{false, true, true, true, false, true} {
			var a struct{ Success *bool }
			if err := conn.ReadJSON(&a); err != nil || a.Success == nil || *a.Success != want {
				t.Fatalf("第 %d 条应答错误", i+1)
			}
		}
		var snapshot struct{ Teams []team }
		if err := conn.ReadJSON(&snapshot); err != nil || len(snapshot.Teams) != 22 {
			t.Fatal("缺少分帧的大厅快照")
		}
		if snapshot.Teams[2].Name != "" || snapshot.Teams[2].SpawnPoint != 23 ||
			snapshot.Teams[3].Name != "" || snapshot.Teams[3].SpawnPoint != 0 {
			t.Fatal("回读应只保留冷却前真正生效的写入")
		}
	})
}

func TestTeamFaultFlagsRejectInvalidValues(t *testing.T) {
	for _, args := range [][]string{
		{"-team-cooldown", "-1ns"}, {"-team-cooldown", fakePath}, {"-miss-team-once", "-1"}, {"-miss-team-once", fakePath},
	} {
		in := strings.NewReader(fakePath)
		var out bytes.Buffer
		if run(t.Context(), args, in, &out) != 2 || in.Len() != len(fakePath) || strings.Contains(out.String(), "TEST_ONLY") {
			t.Fatal("无效故障参数应在读取专属地址前拒绝，且不得回显")
		}
	}
}

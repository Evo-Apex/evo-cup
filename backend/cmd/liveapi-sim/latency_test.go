package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
	"github.com/gorilla/websocket"
)

func TestDelayedFlagsDoNotEchoSecrets(t *testing.T) {
	for _, args := range [][]string{{"-rtt", "-1ns"}, {"-rtt", fakePath}, {"-split-ack=" + fakePath}, {"-split-ack", fakePath}} {
		in := strings.NewReader(fakePath)
		var out bytes.Buffer
		if code := run(t.Context(), args, in, &out); code != 2 || in.Len() != len(fakePath) || strings.Contains(out.String(), "TEST_ONLY") {
			t.Fatal("应在读取地址前拒绝无效参数，且不回显参数")
		}
	}
}

// 仅使用本机随机端口、内存大厅与虚构的专属地址。先收 init，确保 RTT 只作用于请求。
func localPipeline(t *testing.T, args []string, wantExit int, exercise func(*websocket.Conn)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	conns := make(chan *websocket.Conn, 1)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error("模拟客户端握手失败")
			return
		}
		conns <- conn
	}))
	defer s.Close()
	var out bytes.Buffer
	done := make(chan int, 1)
	go func() {
		addr := strings.Replace(s.URL, "http:", "ws:", 1) + fakePath
		done <- run(ctx, args, strings.NewReader(addr), &out)
	}()
	var conn *websocket.Conn
	select {
	case conn = <-conns:
	case <-ctx.Done():
		t.Fatal("等待本机客户端超时")
	case code := <-done:
		t.Fatalf("握手前退出 %d", code)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var init struct{ Category string }
	if err := conn.ReadJSON(&init); err != nil || init.Category != "init" {
		t.Fatal("未及时收到初始化帧")
	}
	exercise(conn)
	if wantExit == 0 {
		cancel()
	}
	select {
	case code := <-done:
		if code != wantExit {
			t.Fatalf("退出状态 %d，预期 %d", code, wantExit)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("有待处理帧时未及时退出")
	}
	for _, secret := range []string{"TEST_ONLY", "127.0.0.1", "TEST-NAME", "TEST-KEY", "SIMULATED-"} {
		if strings.Contains(out.String(), secret) {
			t.Fatal("模拟器不应在日志中输出连接、房间或命令数据")
		}
	}
}

func TestPipelinedRTTAndSplitACK(t *testing.T) {
	localPipeline(t, []string{"-rtt", "300ms", "-split-ack"}, 0, func(conn *websocket.Conn) {
		start := time.Now()
		// 9 条请求若逐条阻塞至少需 2.7 秒；全部在途时应只等一个往返。
		_ = conn.SetReadDeadline(start.Add(2 * time.Second))
		for _, raw := range []string{
			`{"withAck":true,"preSharedKey":"TEST-KEY","customMatch_GetSettings":{}}`,
			`{"withAck":true,"customMatch_GetLegendBanStatus":{}}`,
			`{"withAck":true,"customMatch_SetLegendBan":{"legendRefs":["crypto"]}}`,
			`{"withAck":true,"customMatch_GetLegendBanStatus":{}}`,
			`{"withAck":true,"customMatch_GetLobbyPlayers":{}}`,
			`{"withAck":true,"customMatch_SetTeamName":{"teamId":2,"teamName":"TEST-NAME"}}`,
			`{"withAck":true,"customMatch_GetLobbyPlayers":{}}`,
			`{"withAck":true,"customMatch_GetLobbyPlayers":{},"customMatch_GetLegendBanStatus":{}}`,
			`{"withAck":false,"customMatch_GetLegendBanStatus":{}}`,
		} {
			if err := conn.WriteMessage(websocket.TextMessage, []byte(raw)); err != nil {
				t.Fatal("写入本机测试请求失败")
			}
		}
		expected := []string{"settings", "ok", "legends-before", "ok", "ok", "legends-after",
			"ok", "lobby-before", "ok", "ok", "lobby-after", "reject", "reject"}
		for i, want := range expected {
			var frame struct {
				Success      *bool
				PlaylistName string
				Legends      []apexwire.Legend
				Teams        []team
			}
			if err := conn.ReadJSON(&frame); err != nil {
				t.Fatalf("第 %d 帧超时或格式错误，不能串行累计 RTT", i+1)
			}
			if time.Since(start) < 300*time.Millisecond {
				t.Fatal("应答早于设定的往返延迟")
			}
			switch want {
			case "ok", "reject":
				if frame.Success == nil || *frame.Success != (want == "ok") || len(frame.Teams) != 0 || len(frame.Legends) != 0 {
					t.Fatalf("第 %d 帧应为独立的 %s", i+1, want)
				}
			case "settings":
				if frame.Success != nil || frame.PlaylistName != "des_new_spawn_pm" {
					t.Fatal("设置查询不拆 ACK")
				}
			case "legends-before", "legends-after":
				if frame.Success != nil || len(frame.Legends) != 28 {
					t.Fatal("缺少独立禁用数据帧")
				}
				for _, l := range frame.Legends {
					if l.Banned != (want == "legends-after" && l.Reference == "crypto") {
						t.Fatal("后续写操作污染了较早的禁用快照")
					}
				}
			case "lobby-before", "lobby-after":
				if frame.Success != nil || len(frame.Teams) != 22 || (frame.Teams[2].Name == "TEST-NAME") != (want == "lobby-after") {
					t.Fatal("队名快照或大厅应答顺序错误")
				}
			}
		}
	})
}

func TestDelayedQueueShutdown(t *testing.T) {
	for _, tc := range []struct {
		name           string
		requests, exit int
	}{
		{"取消在途请求", 3, 0}, {"队列满则断开", replyQueueSize + 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			localPipeline(t, []string{"-rtt", "1h"}, tc.exit, func(conn *websocket.Conn) {
				_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
				for i := 0; i < tc.requests; i++ {
					err := conn.WriteMessage(websocket.TextMessage, []byte(`{"withAck":true,"customMatch_GetSettings":{}}`))
					if err != nil && i < replyQueueSize {
						t.Fatal("队列未满提前断开")
					}
				}
			})
		})
	}
}

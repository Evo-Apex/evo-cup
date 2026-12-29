package main

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/apexrules"
	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
	"github.com/gorilla/websocket"
)

const fakePath = "/liveapi/v1/TEST_ONLY-Abc123"

func TestStrictEndpointAndSilentErrors(t *testing.T) {
	for _, prefix := range []string{"wss://example.invalid", "wss://example.invalid:443", "ws://127.0.0.1:7777"} {
		if !validEndpoint(prefix + fakePath) {
			t.Fatal("合法专属地址被拒绝")
		}
	}
	for _, line := range []string{
		"ws://example.invalid:7777" + fakePath, "ws://localhost:7777" + fakePath,
		"ws://127.0.0.1" + fakePath, "ws://127.0.0.1:0" + fakePath, "ws://127.0.0.1:65536" + fakePath,
		"ws://127.0.0.1:9@evil.invalid" + fakePath, "wss://user@example.invalid" + fakePath,
		"https://example.invalid" + fakePath, "wss://example.invalid/liveapi/v1/",
		"wss://example.invalid" + fakePath + "?a=b", "wss://example.invalid" + fakePath + "#",
		"wss://example.invalid" + fakePath + "%2Fmore", "wss://example.invalid" + fakePath + "/more",
	} {
		if validEndpoint(line) {
			t.Fatal("非法专属地址通过了检查")
		}
	}
	for _, args := range [][]string{{fakePath}, {"-duration", fakePath}, {"-" + fakePath}, {"-duration", "0s"}, {"-squads", "-1"}, {"-squads", "21"}, nil} {
		var log bytes.Buffer
		if run(t.Context(), args, strings.NewReader(fakePath), &log) != 2 || strings.Contains(log.String(), "TEST_ONLY") {
			t.Fatal("命令行参数或输入错误被回显")
		}
	}
}

func TestSyntheticMultiplayerLobby(t *testing.T) {
	for n := 0; n <= 20; n++ {
		r := newRoom()
		r.squads = n
		p := r.players()
		if len(p) != 1+n*3 || p[0]["teamId"] != 1 {
			t.Fatal("观察者或总人数错误")
		}
		seen := map[any]bool{}
		for i, member := range p {
			id := member["nucleusHash"]
			if id == nil || seen[id] || i > 0 && member["teamId"] != 2+(i-1)/3 {
				t.Fatal("存在空身份、重复队员或队号错位")
			}
			seen[id] = true
		}
	}
}

func TestUntrustedCertificateRejected(t *testing.T) {
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("不应放宽 TLS 证书验证")
	}))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	defer s.Close()
	var out bytes.Buffer
	endpoint := strings.Replace(s.URL, "https:", "wss:", 1) + fakePath
	if code := run(t.Context(), nil, strings.NewReader(endpoint), &out); code != 1 {
		t.Fatal("应拒绝未受信任的证书")
	}
	if strings.Contains(out.String(), "TEST_ONLY") || strings.Contains(out.String(), "127.0.0.1") {
		t.Fatal("连接失败时泄漏专属地址")
	}
}

func TestSimulatorWithLiveAPIWire(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conns := make(chan *websocket.Conn, 1)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != fakePath {
			t.Error("专属路径不匹配")
			return
		}
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error("无法建立模拟连接")
			return
		}
		conns <- conn
	}))
	defer s.Close()
	var out bytes.Buffer
	done := make(chan int, 1)
	go func() {
		in := strings.Replace(s.URL, "http:", "ws:", 1) + fakePath + "\r\nignored\n"
		done <- run(ctx, nil, strings.NewReader(in), &out)
	}()
	var c *apexwire.Client
	select {
	case conn := <-conns:
		c = apexwire.New(conn, apexwire.Options{Interval: time.Millisecond, PSK: "fake-psk"})
		defer c.Close()
	case <-ctx.Done():
		t.Fatal("未连接模拟客户端")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	initial, err := c.Read(ctx)
	must(err)
	if c.Status().Version != "LiveAPI 2.4" || initial.Token == "" || initial.Players != 1 ||
		len(initial.Teams) != 20 || len(initial.Legends) != 28 || initial.Settings.FillBotsMode == nil {
		t.Fatal("模拟大厅不完整")
	}
	for i, team := range initial.Teams {
		if team.ID != i+2 || team.Players != 0 || team.Name != "" || team.SpawnPoint != 0 {
			t.Fatal("模拟大厅的队号、观察者、队名或默认落点不正确")
		}
	}
	must(c.SetTeamName(ctx, 2, "TEST-SQUAD"))
	must(c.SetLegendBan(ctx, []string{"crypto", "madmaggie"}))
	if c.SetLegendBan(ctx, []string{"WRAITH"}) == nil {
		t.Fatal("英雄引用区分大小写")
	}
	settings := initial.Settings
	settings.PlaylistName = "tropic_new_spawn_pm"
	must(c.SetSettings(ctx, settings))
	must(c.SetSpawnPoint(ctx, 2, 23))
	if c.SetSpawnPoint(ctx, 3, 23) == nil {
		t.Fatal("不能重复占点")
	}
	maps := apexrules.Maps()
	if len(maps) != 5 {
		t.Fatal("地图目录不完整")
	}
	for _, m := range maps {
		settings.PlaylistName = m.Playlist
		must(c.SetSettings(ctx, settings))
		current, err := c.Read(ctx)
		must(err)
		var banned []string
		for _, l := range current.Legends {
			if l.Banned {
				banned = append(banned, l.Reference)
			}
		}
		slices.Sort(banned)
		if current.Token != initial.Token || current.Settings.PlaylistName != m.Playlist ||
			current.Teams[0].Name != "TEST-SQUAD" || current.Teams[0].SpawnPoint != 23 ||
			!slices.Equal(banned, []string{"crypto", "madmaggie"}) {
			t.Fatal("切图时丢失房间设置")
		}
	}
	if c.SetSpawnPoint(ctx, 3, 21) == nil {
		t.Fatal("不应接受超出新图范围的落点")
	}
	must(c.SetSpawnPoint(ctx, 2, -1))
	must(c.SetTeamName(ctx, 2, ""))
	must(c.SetLegendBan(ctx, nil))
	must(c.SendChat(ctx, "TEST-MESSAGE"))
	after, err := c.Read(ctx)
	must(err)
	if after.Teams[0].SpawnPoint != -1 || after.Teams[0].Name != "" || !slices.Equal(initial.Legends, after.Legends) {
		t.Fatal("清空已设置的配置失败")
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatal("模拟客户端未正常退出")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("模拟客户端超时未退出")
	}
	for _, secret := range []string{"TEST_ONLY", "127.0.0.1", "TEST-SQUAD", "TEST-MESSAGE", "fake-psk", initial.Token} {
		if strings.Contains(out.String(), secret) {
			t.Fatal("模拟客户端输出敏感数据")
		}
	}
}

func TestRejectInvalidActions(t *testing.T) {
	r := newRoom()
	for _, raw := range []string{
		`{"customMatch_GetSettings":{}}`,
		`{"withAck":true,"customMatch_GetSettings":{},"customMatch_GetLobbyPlayers":{}}`,
		`{"withAck":true,"customMatch_SetMatchmaking":{"enabled":true}}`,
		`{"withAck":true,"customMatch_SetTeamName":{"teamId":1,"teamName":"reserved"}}`,
		`{"withAck":true,"customMatch_SetSpawnPoint":{"teamId":2,"spawnPoint":22}}`,
		`{"withAck":true,"customMatch_SetSettings":{"playlistName":"des_new_spawn_pm","fillBotsMode":0}}`,
		`{"withAck":true,"customMatch_SetLegendBan":{"legendRefs":null}}`,
		`{"withAck":true,"customMatch_SendChat":{"text":""}}`,
	} {
		if got, ok := r.handle([]byte(raw), time.Now()).(ack); !ok || got.Success {
			t.Fatal("非法请求未拒绝")
		}
	}
}

func TestDurationAndDisconnectNeverReconnect(t *testing.T) {
	for _, disconnect := range []bool{false, true} {
		var attempts atomic.Int32
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			upgrader := websocket.Upgrader{}
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				t.Error("模拟客户端握手失败")
				return
			}
			defer conn.Close()
			_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			if _, _, err := conn.ReadMessage(); err != nil {
				t.Error("没有收到模拟客户端初始化帧")
				return
			}
			if !disconnect {
				_, _, _ = conn.ReadMessage()
			}
		}))
		in := strings.NewReader(strings.Replace(s.URL, "http:", "ws:", 1) + fakePath)
		code := run(t.Context(), []string{"-duration", "250ms"}, in, io.Discard)
		s.Close()
		if attempts.Load() != 1 || disconnect != (code == 1) {
			t.Fatal("连接次数或退出状态异常")
		}
	}
}

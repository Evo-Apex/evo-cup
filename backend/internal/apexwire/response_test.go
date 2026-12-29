package apexwire

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRejectionsAreSanitized(t *testing.T) {
	c, g := pair(t, Options{Interval: time.Millisecond})
	for _, tc := range []struct{ status, hint string }{
		{"pre-shared key", "密钥"}, {"Could not parse", "解析"}, {"admin", "权限"},
		{"not in lobby", "大厅"}, {"playlist", "地图"}, {"invalid", "参数"}, {"other", "拒绝"},
	} {
		done := async(func() error { return c.SetTeamName(t.Context(), 2, "Evo") })
		g.want(nameRequest)
		g.send(`{"response":{"success":false,"result":{"@type":"rtech.liveapi.RequestStatus","value":{"status":"` + tc.status + ` PRIVATE-TOKEN"}}}}`)
		got := wait(t, done)
		if got == nil || strings.Contains(got.Error(), "PRIVATE") || !strings.Contains(got.Error(), tc.hint) {
			t.Fatal("游戏拒绝原因未正确归类或脱敏")
		}
	}
	for _, raw := range []string{
		`{"result":{"@type":"rtech.liveapi.RequestStatus","status":"PRIVATE"}}`,
		`{"success":"false","status":"PRIVATE"}`,
		`{"success":0,"status":"PRIVATE"}`,
		`{"success":"unexpected","status":"PRIVATE"}`,
	} {
		res, ok := unpack([]byte(raw), object([]byte(raw)), setName)
		if !ok || res.err == nil || strings.Contains(res.err.Error(), "PRIVATE") {
			t.Fatal("非法或失败的应答被误判或未脱敏")
		}
	}
}

func TestStrictRoomData(t *testing.T) {
	for _, tc := range []struct {
		read func(*Room, []byte) error
		raw  string
	}{
		{(*Room).readLobby, `{"teams":[{"id":2},{"id":"2"}]}`},
		{(*Room).readLobby, `{"teams":[{"id":2,"spawnPoint":-2}]}`},
		{(*Room).readLobby, `{"teams":[{"id":2.5}]}`},
		{(*Room).readLobby, `{"teams":[null]}`},
		{(*Room).readLobby, `{"teams":[{"id":2}],"players":[null]}`},
		{(*Room).readLobby, `{"teams":[{"id":22}]}`},
		{(*Room).readLobby, `{"teams":[]}`},
		{(*Room).readSettings, `{"adminChat":true}`},
		{(*Room).readSettings, `{"playlistName":"x","adminChat":2}`},
		{(*Room).readSettings, `{"playlistName":"x","fillBotsMode":"unknown"}`},
		{(*Room).readSettings, `{"playlistName":"x","fillBotsMode":null}`},
		{(*Room).readLegends, `{"legends":[{"reference":"x"},{"reference":"x"}]}`},
		{(*Room).readLegends, `{"legends":[{"reference":" "}]}`},
		{(*Room).readLegends, `{"legends":[{"reference":"x","banned":"unknown"}]}`},
		{(*Room).readLegends, `{"legends":[]}`},
	} {
		if err := tc.read(&Room{}, []byte(tc.raw)); err == nil {
			t.Fatal("无效数据未拦截", tc.raw)
		}
	}
}

func TestWhitelistBeforeSend(t *testing.T) {
	c, g := pair(t, Options{Interval: time.Millisecond, Timeout: 200 * time.Millisecond})
	ctx := t.Context()
	for _, got := range []error{
		c.write(ctx, "SetMatchmaking", struct{}{}),
		c.SetTeamName(ctx, 1, "reserved"),
		c.SetTeamName(ctx, 22, "outside"),
		c.SetTeamName(ctx, 2, "hidden\u200b"),
		c.SetTeamName(ctx, 2, strings.Repeat("长", 17)),
		c.SetSpawnPoint(ctx, 0, 3),
		c.SetSpawnPoint(ctx, 2, -2),
		c.SetSettings(ctx, Settings{}),
		c.SetLegendBan(ctx, []string{"x", "x"}),
		c.SetLegendBan(ctx, []string{"random"}),
		c.SetLegendBan(ctx, []string{"dummie"}),
		c.SendChat(ctx, "a\nb"),
	} {
		if !errors.Is(got, errInvalid) {
			t.Fatal("无效参数未拦截", got)
		}
	}
	done := async(func() error { return c.SetTeamName(ctx, 2, "Evo") })
	g.want(nameRequest)
	g.send(`{"success":true,"result":{"@type":"rtech.liveapi.CustomMatch_LobbyPlayers","teams":[{"id":2}]}}`)
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
}

func TestUnpackTypedAndUnrelatedFrames(t *testing.T) {
	for _, tc := range []struct {
		want command
		raw  string
		ok   bool
	}{
		{getSettings, `{"success":true}`, false},
		{getSettings, `{"category":"matchSetup","playlistName":"des"}`, false},
		{getSettings, `{"category":"playerConnected","status":"online"}`, false},
		{getLegends, `{"result":{"@type":"rtech.liveapi.CustomMatch_LegendBanStatus","value":{"legends":[]}}}`, true},
		{getLobby, `{"result":{"value":{"category":"customMatch_LobbyPlayers","teams":[]}}}`, true},
		{setSettings, `{"success":true,"result":{"playlistName":"des"}}`, true},
		{setBan, `{"success":true,"result":{"legends":[]}}`, true},
		{setSpawn, `{"teams":[{"id":2}]}`, false},
		{sendChat, `{"success":true,"result":{"teams":[{"id":2}]}}`, false},
	} {
		res, ok := unpack([]byte(tc.raw), object([]byte(tc.raw)), tc.want)
		if ok != tc.ok || res.err != nil {
			t.Fatal("回复识别结果异常", tc.raw)
		}
	}
	if version([]byte(`{"majorNum":2,"minorNum":5}`)) != "LiveAPI 2.5" ||
		version([]byte(`{"majorNum":"private","minorNum":5}`)) != "LiveAPI" {
		t.Fatal("版本解析或脱敏异常")
	}
}

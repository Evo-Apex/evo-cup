package apexwire

import (
	"context"
	"errors"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 不向上层暴露通用指令或原始 JSON 发送入口。
type command string

const (
	getSettings command = "GetSettings"
	getLegends  command = "GetLegendBanStatus"
	getLobby    command = "GetLobbyPlayers"
	setSettings command = "SetSettings"
	setName     command = "SetTeamName"
	setSpawn    command = "SetSpawnPoint"
	setBan      command = "SetLegendBan"
	sendChat    command = "SendChat"
)

func (cmd command) isWrite() bool {
	return cmd != getSettings && cmd != getLegends && cmd != getLobby
}

func (cmd command) echo() command {
	switch cmd {
	case setSettings:
		return getSettings
	case setName, setSpawn:
		return getLobby
	case setBan:
		return getLegends
	}
	return ""
}

var errInvalid = errors.New("无效的大厅指令或参数。")

func visible(s string) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	})
}

func (c *Client) write(ctx context.Context, cmd command, fields any) error {
	return c.run(ctx, true, func(epoch <-chan struct{}) error {
		_, err := c.request(ctx, epoch, cmd, fields)
		return err
	})
}

// SetSettings 发送完整设置，包括值为 false 的开关和游戏提供的 fillBotsMode。
func (c *Client) SetSettings(ctx context.Context, settings Settings) error {
	if !visible(settings.PlaylistName) {
		return errInvalid
	}
	return c.write(ctx, setSettings, settings)
}

func validTeamName(teamID int, name string) bool {
	// 空字符串用于还原游戏默认队名。
	return playable(teamID) && (name == "" || visible(name)) && utf8.RuneCountInString(name) <= 16
}

func validSpawnPoint(teamID, point int) bool {
	return playable(teamID) && point >= -1 && point <= math.MaxInt32
}

func (c *Client) SetTeamName(ctx context.Context, teamID int, name string) error {
	if !validTeamName(teamID, name) {
		return errInvalid
	}
	return c.write(ctx, setName, map[string]any{"teamId": teamID, "teamName": name})
}

func (c *Client) SetSpawnPoint(ctx context.Context, teamID, point int) error {
	if !validSpawnPoint(teamID, point) {
		return errInvalid
	}
	return c.write(ctx, setSpawn, map[string]any{"teamId": teamID, "spawnPoint": point})
}

// SetLegendBan 每次替换完整禁用表。清空必须发送 []，不能发 null。
func (c *Client) SetLegendBan(ctx context.Context, refs []string) error {
	seen := make(map[string]bool)
	for _, ref := range refs {
		if !visible(ref) || seen[ref] || strings.EqualFold(ref, "random") || strings.EqualFold(ref, "dummie") {
			return errInvalid
		}
		seen[ref] = true
	}
	if refs == nil {
		refs = []string{}
	}
	return c.write(ctx, setBan, map[string]any{"legendRefs": refs})
}

func (c *Client) SendChat(ctx context.Context, text string) error {
	if !visible(text) || utf8.RuneCountInString(text) > 120 {
		return errInvalid
	}
	return c.write(ctx, sendChat, map[string]any{"text": text})
}

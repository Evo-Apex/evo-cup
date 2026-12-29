package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/YtMour/ApexNexus/backend/internal/apexrules"
	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
)

type team struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	SpawnPoint int    `json:"spawnPoint"`
}

type room struct {
	id       string
	teams    [22]team
	legends  []apexwire.Legend
	settings apexwire.Settings
	writes   teamWrites
	squads   int
}

// 模拟管理员加若干支三人队，虚构标识只在回包中出现。
func (r *room) players() []map[string]any {
	out := []map[string]any{{"teamId": 1, "nucleusHash": "sim-admin", "hardwareName": "PC"}}
	for i := 0; i < 3*r.squads; i++ {
		out = append(out, map[string]any{"teamId": 2 + i/3, "nucleusHash": fmt.Sprintf("sim-%02d", i), "hardwareName": "PC"})
	}
	return out
}

// 队名和落点共用冷却时间。只统计通过校验的请求，忽略的写入不延长冷却。
type teamWrites struct {
	cooldown time.Duration
	missOnce int
	count    int
	last     time.Time
}

func (w *teamWrites) accept(received time.Time) bool {
	w.count++
	if w.count == w.missOnce || (w.cooldown > 0 && !w.last.IsZero() && received.Sub(w.last) < w.cooldown) {
		return false
	}
	w.last = received
	return true
}

func newRoom() *room {
	mode := 0
	r := &room{
		id: fmt.Sprintf("SIMULATED-%d", time.Now().UnixNano()),
		settings: apexwire.Settings{
			PlaylistName: "des_new_spawn_pm", AdminChat: true, SelfAssign: true, AimAssist: true,
			FillBotsMode: &mode,
		},
	}
	// 2.4 实机空房的参赛队使用默认空名，落点均为 0。
	for i := range r.teams {
		r.teams[i].ID = i
	}
	r.teams[0].Name, r.teams[1].Name = "Unassigned", "Observers"
	for _, l := range apexrules.Legends() {
		// 复用第一阶段演练的 reference，疯玛吉在网站上的 key 是 mad_maggie。
		ref := strings.ReplaceAll(l.Key, "_", "")
		r.legends = append(r.legends, apexwire.Legend{Reference: ref, Name: l.Name})
	}
	return r
}

type ack struct {
	Success bool `json:"success"`
}

// LiveAPI 2.4 的这两种读请求可先收到成功 ACK，再收到独立的数据帧。
type eventAfterACK map[string]any

func (r *room) handle(raw []byte, received time.Time) any {
	var req map[string]json.RawMessage
	if json.Unmarshal(raw, &req) != nil || string(req["withAck"]) != "true" {
		return ack{}
	}
	delete(req, "withAck")
	delete(req, "preSharedKey")
	if len(req) != 1 {
		return ack{}
	}
	for action, args := range req {
		if len(args) == 0 || args[0] != '{' {
			return ack{}
		}
		switch action {
		case "customMatch_GetSettings":
			return r.settings
		case "customMatch_GetLobbyPlayers":
			return eventAfterACK{
				"playerToken": r.id, "teams": r.teams,
				"players": r.players(),
			}
		case "customMatch_GetLegendBanStatus":
			// 延迟发送时后续请求可能已改禁用，保留读取当时的快照。
			return eventAfterACK{"legends": slices.Clone(r.legends)}
		case "customMatch_SetSettings":
			return ack{r.setSettings(args)}
		case "customMatch_SetLegendBan":
			return ack{r.setBans(args)}
		case "customMatch_SetTeamName", "customMatch_SetSpawnPoint":
			return ack{r.updateTeam(action, args, received)}
		case "customMatch_SendChat":
			// 只确认收到，禁止保存或输出聊天内容。
			var msg struct{ Text string }
			return ack{json.Unmarshal(args, &msg) == nil && visible(msg.Text, 120)}
		}
	}
	return ack{}
}

func (r *room) setSettings(args []byte) bool {
	var next apexwire.Settings
	var fields map[string]json.RawMessage
	if json.Unmarshal(args, &next) != nil || json.Unmarshal(args, &fields) != nil || next.FillBotsMode == nil {
		return false
	}
	for _, k := range []string{"adminChat", "teamRename", "selfAssign", "aimAssist", "anonMode"} {
		if v := string(fields[k]); v != "true" && v != "false" {
			return false
		}
	}
	if _, ok := apexrules.FindMap(next.PlaylistName); !ok {
		return false
	}
	// 模拟实机切图，保留原队名、旧落点编号（包括超出新图范围的编号）和禁用。
	r.settings = next
	return true
}

func (r *room) setBans(args []byte) bool {
	var req struct{ LegendRefs []string }
	if json.Unmarshal(args, &req) != nil || req.LegendRefs == nil {
		return false
	}
	index := make(map[string]int, len(r.legends))
	for i, l := range r.legends {
		index[l.Reference] = i
	}
	banned := make([]bool, len(r.legends))
	for _, ref := range req.LegendRefs {
		i, ok := index[ref]
		if !ok || banned[i] {
			return false
		}
		banned[i] = true
	}
	for i := range r.legends {
		r.legends[i].Banned = banned[i]
	}
	return true
}

func (r *room) updateTeam(action string, args []byte, received time.Time) bool {
	var req struct {
		TeamID     int
		TeamName   *string
		SpawnPoint *int
	}
	if json.Unmarshal(args, &req) != nil || req.TeamID < 2 || req.TeamID >= len(r.teams) {
		return false
	}
	next := r.teams[req.TeamID]
	if action == "customMatch_SetTeamName" {
		if req.TeamName == nil || (*req.TeamName != "" && !visible(*req.TeamName, 16)) {
			return false
		}
		next.Name = *req.TeamName
	} else {
		m, ok := apexrules.FindMap(r.settings.PlaylistName)
		if !ok || req.SpawnPoint == nil || *req.SpawnPoint < -1 || *req.SpawnPoint > len(m.Spots) {
			return false
		}
		next.SpawnPoint = *req.SpawnPoint
		for _, other := range r.teams {
			if next.SpawnPoint > 0 && other.ID != next.ID && other.SpawnPoint == next.SpawnPoint {
				return false
			}
		}
	}
	// 模拟游戏确认收到、但回读仍是原值的情况。无效命令始终在上面返回失败。
	if r.writes.accept(received) {
		r.teams[req.TeamID] = next
	}
	return true
}

func visible(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= limit && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	})
}

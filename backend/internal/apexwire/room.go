package apexwire

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
)

type Room struct {
	Token     string   `json:"-"` // playerToken 只在内存中用于比对房间
	Players   int      `json:"players"`
	Observers int      `json:"observers"`
	Teams     []Team   `json:"teams"`
	Settings  Settings `json:"settings"`
	Legends   []Legend `json:"legends"`
	members   *memberStamp
}

// PublicView 清除只供连接内部比较的房间和成员标识。切片由调用方另行复制。
func (r Room) PublicView() Room {
	r.Token = ""
	r.members = nil
	return r
}

// SameMembers 始终核对人数。各队、观察席和待分配席分别比较两次都完整的标识。
func (r Room) SameMembers(other Room) bool {
	if r.Players != other.Players || r.Observers != other.Observers || len(r.Teams) != len(other.Teams) {
		return false
	}
	for i, t := range r.Teams { // readLobby 已按队号排序
		if t.ID != other.Teams[i].ID || t.Players != other.Teams[i].Players {
			return false
		}
	}
	a, b := r.members, other.members
	if a == nil || b == nil {
		return true
	}
	if len(a.seats) != len(b.seats) {
		return false
	}
	for id, prev := range a.seats {
		next, ok := b.seats[id]
		if !ok || prev.count != next.count {
			return false
		}
		if prev.accounts != nil && next.accounts != nil && !hmac.Equal(prev.accounts, next.accounts) {
			return false
		}
		if prev.platforms != nil && next.platforms != nil && !hmac.Equal(prev.platforms, next.platforms) {
			return false
		}
	}
	return true
}

type Team struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Players    int    `json:"players"`
	SpawnPoint int    `json:"spawnPoint"`
}

type Settings struct {
	PlaylistName string `json:"playlistName"`
	AdminChat    bool   `json:"adminChat"`
	TeamRename   bool   `json:"teamRename"`
	SelfAssign   bool   `json:"selfAssign"`
	AimAssist    bool   `json:"aimAssist"`
	AnonMode     bool   `json:"anonMode"`
	FillBotsMode *int   `json:"fillBotsMode,omitempty"`
}

type Legend struct {
	Reference string `json:"reference"`
	Name      string `json:"name"`
	Banned    bool   `json:"banned"`
}

// Read 先读设置和禁用，最后确认房间与人数，失败时不向调用方提供部分快照。
// 只有对应本次 GetLobbyPlayers 的有效回复才允许解除进局锁定。
func (c *Client) Read(ctx context.Context) (Room, error) {
	var room Room
	err := c.run(ctx, false, func(epoch <-chan struct{}) error {
		var snapshot map[command][]byte
		var err error
		if c.opts.Pipeline {
			snapshot, err = c.readTogether(ctx, epoch)
			if err != nil {
				return err
			}
		}
		for _, cmd := range roomCommands {
			raw := snapshot[cmd]
			if !c.opts.Pipeline {
				raw, err = c.request(ctx, epoch, cmd, struct{}{})
				if err != nil {
					return err
				}
			}
			switch cmd {
			case getSettings:
				err = room.readSettings(raw)
			case getLegends:
				err = room.readLegends(raw)
			case getLobby:
				err = room.readLobby(raw)
			}
			if err != nil {
				return err
			}
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if err := c.checkLocked(ctx, epoch, false); err != nil {
			return err
		}
		c.status.InGame = false
		return nil
	})
	if err != nil {
		return Room{}, err
	}
	return room, nil
}

// ProtoJSON 可省略 false 和数字零。显式的非法值不能按缺省值写回。
type flag bool

func (v *flag) UnmarshalJSON(raw []byte) error {
	switch string(raw) {
	case "true", `"true"`, "1":
		*v = true
	case "false", `"false"`, "0":
		*v = false
	default:
		return errInvalid
	}
	return nil
}

type number int

func (v *number) UnmarshalJSON(raw []byte) error {
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		raw = raw[1 : len(raw)-1]
	}
	n, err := strconv.ParseInt(string(raw), 10, 32)
	if err != nil {
		return errInvalid
	}
	*v = number(n)
	return nil
}

func (r *Room) readSettings(raw []byte) error {
	var data struct {
		PlaylistName string          `json:"playlistName"`
		AdminChat    flag            `json:"adminChat"`
		TeamRename   flag            `json:"teamRename"`
		SelfAssign   flag            `json:"selfAssign"`
		AimAssist    flag            `json:"aimAssist"`
		AnonMode     flag            `json:"anonMode"`
		FillBotsMode json.RawMessage `json:"fillBotsMode"`
	}
	if json.Unmarshal(raw, &data) != nil || !visible(data.PlaylistName) {
		return errors.New("游戏返回的房间模式或开关异常，请重新读取。")
	}
	settings := Settings{
		PlaylistName: data.PlaylistName, AdminChat: bool(data.AdminChat), TeamRename: bool(data.TeamRename),
		SelfAssign: bool(data.SelfAssign), AimAssist: bool(data.AimAssist), AnonMode: bool(data.AnonMode),
	}
	// LiveAPI 2.4 实机会随设置返回该字段，旧版 events.proto 中未列出。
	if data.FillBotsMode != nil {
		if json.Unmarshal(data.FillBotsMode, &settings.FillBotsMode) != nil || settings.FillBotsMode == nil {
			return errors.New("游戏返回的机器人填充模式异常，请重新读取。")
		}
	}
	r.Settings = settings
	return nil
}

func (r *Room) readLegends(raw []byte) error {
	var data struct {
		Legends []struct {
			Reference string `json:"reference"`
			Name      string `json:"name"`
			Banned    flag   `json:"banned"`
		} `json:"legends"`
	}
	if json.Unmarshal(raw, &data) != nil || len(data.Legends) == 0 {
		return errors.New("未读到有效的英雄名单，请重新读取。")
	}
	seen := make(map[string]bool)
	for _, item := range data.Legends {
		if !visible(item.Reference) || seen[item.Reference] {
			return errors.New("游戏返回的英雄引用缺失或重复，请重新读取。")
		}
		seen[item.Reference] = true
		if item.Name == "" {
			item.Name = item.Reference
		}
		r.Legends = append(r.Legends, Legend{Reference: item.Reference, Name: item.Name, Banned: bool(item.Banned)})
	}
	return nil
}

func playable(id int) bool { return id >= 2 && id <= 21 }

type lobbyPlayer struct {
	TeamID       number          `json:"teamId"`
	NucleusHash  json.RawMessage `json:"nucleusHash"`
	HardwareName json.RawMessage `json:"hardwareName"`
}

// 只保留不可跨进程复用的分席摘要。原始账号、平台和姓名不进入房间快照。
var memberKey = []byte(rand.Text())

type memberStamp struct {
	seats map[number]seatStamp
}

type seatStamp struct {
	count     int
	accounts  []byte
	platforms []byte
}

func stampMembers(players []*lobbyPlayer) *memberStamp {
	if len(players) == 0 {
		return nil
	}
	seats := make(map[number][]*lobbyPlayer)
	for _, p := range players {
		seats[p.TeamID] = append(seats[p.TeamID], p)
	}
	digest := func(entries []string) []byte {
		slices.Sort(entries)
		mac := hmac.New(sha256.New, memberKey)
		mac.Write([]byte(strings.Join(entries, "\n")))
		return mac.Sum(nil)
	}
	stamp := &memberStamp{seats: make(map[number]seatStamp, len(seats))}
	for id, group := range seats {
		accounts := make([]string, 0, len(group))
		platforms := make([]string, 0, len(group))
		for _, p := range group {
			var account, platform string
			if json.Unmarshal(p.NucleusHash, &account) != nil || strings.TrimSpace(account) == "" {
				continue
			}
			entry := strconv.Itoa(int(id)) + ":" + strconv.Quote(strings.TrimSpace(account))
			accounts = append(accounts, entry)
			if json.Unmarshal(p.HardwareName, &platform) == nil && strings.TrimSpace(platform) != "" {
				platforms = append(platforms, entry+":"+strconv.Quote(strings.ToLower(strings.TrimSpace(platform))))
			}
		}
		// 个别玩家没有标识时，仅该席位退化为人数比较。缺平台仍可核对账号。
		seat := seatStamp{count: len(group)}
		if len(accounts) == seat.count {
			seat.accounts = digest(accounts)
		}
		if len(platforms) == seat.count {
			seat.platforms = digest(platforms)
		}
		stamp.seats[id] = seat
	}
	return stamp
}

func (r *Room) readLobby(raw []byte) error {
	var data struct {
		PlayerToken string         `json:"playerToken"`
		Players     []*lobbyPlayer `json:"players"`
		Teams       []*struct {
			ID         number `json:"id"`
			Name       string `json:"name"`
			SpawnPoint number `json:"spawnPoint"`
		} `json:"teams"`
	}
	if json.Unmarshal(raw, &data) != nil || len(data.Teams) == 0 {
		return errors.New("未读到有效的队伍，请确认已进入自定义房间。")
	}
	count := make(map[number]int)
	for _, p := range data.Players {
		if p == nil || p.TeamID < 0 {
			return errors.New("游戏返回的房间成员异常，请重新读取。")
		}
		count[p.TeamID]++
	}
	seen := make(map[number]bool)
	for _, t := range data.Teams {
		if t == nil || t.ID < 0 || seen[t.ID] || t.SpawnPoint < -1 {
			return errors.New("游戏返回的队位重复或落点异常，请重新读取。")
		}
		seen[t.ID] = true
		if playable(int(t.ID)) {
			// 实机空房的默认落点为 0，主动取消落点后为 -1，保留原值供回读核对。
			r.Teams = append(r.Teams, Team{ID: int(t.ID), Name: t.Name, Players: count[t.ID], SpawnPoint: int(t.SpawnPoint)})
		}
	}
	if len(r.Teams) == 0 {
		return errors.New("未读到参赛队位，请核对自定义房间模式。")
	}
	slices.SortFunc(r.Teams, func(a, b Team) int { return a.ID - b.ID })
	r.Token = data.PlayerToken
	r.Players = len(data.Players) // 包括待分配玩家及观察者
	r.Observers = count[1]
	r.members = stampMembers(data.Players)
	return nil
}

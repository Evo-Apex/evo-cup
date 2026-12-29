package apexwire

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"github.com/gorilla/websocket"
)

// 只解包协议字段。原帧可能带房间码、账号和平台标识，不能写入日志或错误。
type message map[string]json.RawMessage

func object(raw []byte) message {
	var m message
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m
}

func (m message) text(field string) string {
	var s string
	_ = json.Unmarshal(m[field], &s)
	return s
}

func key(s string) string {
	if i := strings.LastIndexAny(s, "./"); i >= 0 {
		s = s[i+1:]
	}
	return strings.ToLower(strings.ReplaceAll(s, "_", ""))
}

func (m message) kind() string {
	if k := m.text("category"); k != "" {
		return key(k)
	}
	return key(m.text("@type"))
}

func version(raw []byte) string {
	v := object(raw)
	part := func(camel, snake string) string {
		num := v[camel]
		if num == nil {
			num = v[snake]
		}
		s := string(num)
		if len(s) > 1 && s[0] == '"' && s[len(s)-1] == '"' {
			s = s[1 : len(s)-1]
		}
		if len(s) < 1 || len(s) > 4 || strings.Trim(s, "0123456789") != "" {
			return ""
		}
		return s
	}
	major, minor := part("majorNum", "major_num"), part("minorNum", "minor_num")
	if major == "" || minor == "" {
		return "LiveAPI"
	}
	return "LiveAPI " + major + "." + minor
}

func (c *Client) receive(kind int, raw []byte) {
	raw = bytes.TrimSpace(bytes.TrimRight(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), "\x00"))
	var frames []json.RawMessage
	if len(raw) > 0 && raw[0] == '[' {
		_ = json.Unmarshal(raw, &frames)
	} else if len(raw) > 0 && raw[0] == '{' && json.Valid(raw) {
		frames = []json.RawMessage{raw}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if frames == nil {
		if kind == websocket.BinaryMessage && c.status.Format == "" {
			c.status.Format = "Protobuf"
			c.completeLocked(reply{err: ErrFormat})
			if c.reading != nil {
				c.reading.notify()
			}
			if c.batch != nil {
				c.batch.notify()
			}
		}
		return
	}
	c.status.Format = "JSON"
	// 同一帧中的进局信号优先于任何应答，防止一帧内的旧 ACK 解锁下一次写入。
	for _, frame := range frames {
		m := object(frame)
		if nested := m["gameMessage"]; nested != nil {
			frame, m = nested, object(nested)
		}
		category := m.kind()
		if category == "init" || (m["apiVersion"] != nil && m["gameVersion"] != nil) {
			c.status.Version = version(m["apiVersion"])
			continue
		}
		switch category {
		case "matchsetup", "characterselected", "gamestatechanged":
			state := key(m.text("state"))
			if state == "postmatch" || state == "resolution" {
				continue
			}
			if !c.status.InGame {
				c.status.Epoch++
				c.status.InGame = true
			}
			close(c.epoch)
			c.epoch = make(chan struct{})
			c.pending = nil
			c.batch = nil
			c.reading = nil
			continue
		}
		if c.batch != nil {
			if c.batch.offer(frame, m) {
				c.status.Matched++
			}
			continue
		}
		if c.reading != nil {
			c.reading.offer(frame, m)
			continue
		}
		if c.pending == nil {
			continue
		}
		if res, ok := unpack(frame, m, c.pending.want); ok {
			c.completeLocked(res)
		}
	}
}

// 调用方须持有 c.mu。每条请求只有一个容量为 1 的结果通道。
func (c *Client) completeLocked(res reply) {
	if c.pending != nil {
		if !errors.Is(res.err, ErrFormat) {
			c.status.Matched++
		}
		c.pending.ch <- res
		c.pending = nil
	}
}

type reply struct {
	data []byte
	err  error
}

// JSON 可能直接返回数据，也可能带 Response、Any 或嵌套 value。
// 只有读请求接受独立的数据帧。写请求必须有明确的 success，生效与否由上层另行回读。
func unpack(raw []byte, m message, want command) (reply, bool) {
	if nested := m["response"]; nested != nil {
		raw, m = nested, object(nested)
	}
	payload := m
	if nested := m["result"]; nested != nil {
		raw, payload = nested, object(nested)
	}
	kind := payload.kind()
	if nested := payload["value"]; nested != nil {
		if value := object(nested); value != nil {
			raw, payload = nested, value
			if value.kind() != "" {
				kind = value.kind()
			}
		}
	}
	var ack flag
	if success := m["success"]; success != nil {
		if ack.UnmarshalJSON(success) != nil || !ack {
			return reply{err: rejection(payload.text("status") + " " + m.text("status"))}, true
		}
	}
	if !ack && (kind == "requeststatus" || (kind == "" || kind == "response") && payload["status"] != nil) {
		return reply{err: rejection(payload.text("status"))}, true
	}
	var got command
	switch kind {
	case "custommatchlobbyplayers":
		got = getLobby
	case "custommatchlegendbanstatus":
		got = getLegends
	case "custommatchsetsettings", "custommatchsettings":
		got = getSettings
	case "", "response", "requeststatus":
		switch {
		case payload["teams"] != nil || payload["players"] != nil:
			got = getLobby
		case payload["legends"] != nil:
			got = getLegends
		case payload["playlistName"] != nil:
			got = getSettings
		}
	default:
		return reply{}, false
	}
	if want.isWrite() {
		return reply{}, bool(ack) && (got == "" || got == want.echo())
	}
	return reply{data: raw}, got == want
}

func rejection(status string) error {
	s := strings.ToLower(status)
	contains := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(s, word) {
				return true
			}
		}
		return false
	}
	switch {
	case contains("pre-shared", "preshared", "pre shared", "psk", "authenticat"):
		return errors.New("游戏拒绝了请求验证，请核对 LiveAPI 请求密钥。")
	case contains("pars", "malform", "decode", "invalid request"):
		return errors.New("游戏无法解析请求，请核对协议格式和发送频率。")
	case contains("admin", "access", "permission", "privilege", "not authorized"):
		return errors.New("当前账号或房间没有这项管理权限。")
	case contains("lobby", "custom match", "not in", "party"):
		return errors.New("游戏拒绝了大厅请求，请先进入自定义房间。")
	case contains("playlist", "map"):
		return errors.New("当前房间不支持该地图或模式。")
	case contains("invalid", "range", "unsupport"):
		return errors.New("游戏不接受该参数或当前模式不支持此操作。")
	default:
		return errors.New("游戏拒绝了请求，请检查房间、管理权限和参数。")
	}
}

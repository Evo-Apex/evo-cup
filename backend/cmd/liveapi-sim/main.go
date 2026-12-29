// 命令 liveapi-sim 用内存中的虚构大厅演练 LiveAPI。专属地址只从标准输入读取一行。
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/apexrules"
	"github.com/gorilla/websocket"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdin, os.Stderr)
	stop()
	os.Exit(code)
}

var endpointPath = regexp.MustCompile(`^/liveapi/v1/[A-Za-z0-9_-]+$`)

func validEndpoint(line string) bool {
	u, err := url.Parse(line)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(line, "%?#\\, \t\n\r") || !endpointPath.MatchString(u.Path) {
		return false
	}
	if strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	return u.Scheme == "wss" || (u.Scheme == "ws" && u.Port() != "" && u.Host == "127.0.0.1:"+u.Port())
}

func run(parent context.Context, args []string, in io.Reader, out io.Writer) int {
	flags := flag.NewFlagSet("liveapi-sim", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // 参数解析错误也不能回显误填的专属地址。
	duration := flags.Duration("duration", 15*time.Minute, "")
	rtt := flags.Duration("rtt", 0, "")
	splitACK := flags.Bool("split-ack", false, "")
	playlist := flags.String("playlist", "des_new_spawn_pm", "")
	cooldown := flags.Duration("team-cooldown", 0, "")
	missOnce := flags.Int("miss-team-once", 0, "")
	squads := flags.Int("squads", 0, "")
	pathfinder := flags.Bool("ban-pathfinder", false, "")
	if flags.Parse(args) != nil || flags.NArg() != 0 || *duration <= 0 || *rtt < 0 || *cooldown < 0 || *missOnce < 0 || *squads < 0 || *squads > 20 {
		fmt.Fprintln(out, "支持 -duration 演练时长、-rtt 往返延迟、-split-ack 分帧应答、-playlist 初始模式、-squads 0 到 20 支满编队、-ban-pathfinder 初始禁用探路者、-team-cooldown 队伍写入间隔和 -miss-team-once 忽略第几次有效队伍写入。延迟、间隔和序号不能为负。请从标准输入提供专属地址。")
		return 2
	}
	if _, ok := apexrules.FindMap(*playlist); !ok {
		fmt.Fprintln(out, "不支持该初始模式。")
		return 2
	}
	line, truncated, err := bufio.NewReader(in).ReadLine()
	if err != nil || truncated || !validEndpoint(string(line)) {
		fmt.Fprintln(out, "专属地址格式错误，仅支持安全连接或本机环回地址。")
		return 2
	}
	ctx, cancel := context.WithTimeout(parent, *duration)
	defer cancel()
	// 使用系统证书验证，不经过环境变量中的代理，不跟随重定向。
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, resp, err := dialer.DialContext(ctx, string(line), nil)
	if err != nil {
		if resp != nil {
			_ = resp.Body.Close()
		}
		fmt.Fprintln(out, "模拟连接失败，请核对专属地址、有效期和证书。")
		return 1
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	conn.SetReadLimit(64 << 10)
	init := map[string]any{
		"category": "init", "gameVersion": "SIMULATED", "platform": "PC",
		"apiVersion": map[string]int{"majorNum": 2, "minorNum": 4},
	}
	if !send(conn, init) {
		fmt.Fprintln(out, "模拟客户端初始化失败。")
		return 1
	}
	fmt.Fprintln(out, "模拟大厅已连接，等待操作。")
	r := newRoom()
	r.squads = *squads
	if *pathfinder {
		for i, l := range r.legends {
			if l.Reference == "pathfinder" {
				r.legends[i].Banned = true
			}
		}
	}
	r.settings.PlaylistName = *playlist
	r.writes = teamWrites{cooldown: *cooldown, missOnce: *missOnce}
	exchange(ctx, conn, *rtt, *splitACK, r)
	if ctx.Err() != nil {
		fmt.Fprintln(out, "模拟演练结束。")
		return 0
	}
	fmt.Fprintln(out, "模拟连接已断开，不会自动重连。")
	return 1
}

const replyQueueSize = 128

type pendingReply struct {
	due  time.Time
	body any
}

// 读取协程独占大厅，按收包时间计算每条应答的到期时刻。写入等待时仍能处理后续请求。
func exchange(parent context.Context, conn *websocket.Conn, rtt time.Duration, splitACK bool, r *room) {
	ctx, cancel := context.WithCancel(parent)
	queue := make(chan pendingReply, replyQueueSize)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancel()
		for ctx.Err() == nil {
			kind, raw, err := conn.ReadMessage()
			if err != nil || kind != websocket.TextMessage {
				return
			}
			received := time.Now()
			reply := pendingReply{due: received.Add(rtt), body: r.handle(raw, received)}
			select {
			case queue <- reply:
			default:
				// 应答没有请求 ID，队列满时断开，避免丢一帧导致后续 ACK 错配。
				return
			}
		}
	}()
	defer func() {
		cancel()
		_ = conn.Close() // 写入失败时解除读取阻塞，等读取协程退出。
		<-done
	}()

	// 只有当前协程写帧。多条在途请求分别等到自己的截止时间，不逐条叠加 RTT。
	for {
		select {
		case <-ctx.Done():
			return
		case reply := <-queue:
			if wait := time.Until(reply.due); wait > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
			}
			if ctx.Err() != nil {
				return
			}
			if _, ok := reply.body.(eventAfterACK); splitACK && ok && !send(conn, ack{true}) {
				return
			}
			if !send(conn, reply.body) {
				return
			}
		}
	}
}

func send(conn *websocket.Conn, v any) bool {
	return conn.SetWriteDeadline(time.Now().Add(3*time.Second)) == nil && conn.WriteJSON(v) == nil
}

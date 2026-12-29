package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"

	"github.com/YtMour/ApexNexus/backend/internal/apexcontrol"
	"github.com/YtMour/ApexNexus/backend/internal/apexrules"
	"github.com/YtMour/ApexNexus/backend/internal/apexwire"
	"github.com/YtMour/ApexNexus/backend/internal/config"
	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/YtMour/ApexNexus/backend/internal/service"
)

// liveConfig 是 LiveAPI 的运行配置。启动时取 env 基线，随后被 DB 单例行覆盖；
// 后台「连接设置」页保存后热生效（波 P126.9），不必重建容器。
type liveConfig struct {
	mode   string
	origin string
	psk    string
	fast   bool
}

func (c liveConfig) wireOpts() apexwire.Options {
	opts := apexwire.Options{PSK: c.psk}
	if c.fast {
		opts.Pipeline = true
		opts.Interval = 25 * time.Millisecond
		opts.TeamInterval = 145 * time.Millisecond
	}
	if strings.HasPrefix(c.origin, "wss://") {
		opts.Timeout = 6 * time.Second
	}
	return opts
}

// normalizeLiveConfig 与启动口径一致：origin 非法或模式不认识都退回 off。
func normalizeLiveConfig(c liveConfig) liveConfig {
	c.origin = liveOrigin(c.origin)
	if c.origin == "" || c.mode != "read" && c.mode != "test" && c.mode != "live" && c.mode != apexcontrol.Lineup {
		c.mode, c.origin = "off", ""
	}
	return c
}

type liveHandler struct {
	svc     *service.Service
	limiter *rateLimiter

	cfgMu   sync.RWMutex
	cfg     liveConfig
	envCfg  liveConfig // 启动 env 基线，只供设置界面展示来源
	dbSaved bool
	dbAt    time.Time

	hub    *apexcontrol.Hub
	tokens sync.Mutex
}

func (h *liveHandler) current() liveConfig {
	h.cfgMu.RLock()
	defer h.cfgMu.RUnlock()
	return h.cfg
}

func newLiveHandler(s *service.Service, cfg config.Config, limiter *rateLimiter) *liveHandler {
	origin, mode := liveOrigin(cfg.LiveAPIOrigin), cfg.LiveAPIMode
	if origin == "" || mode != "read" && mode != "test" && mode != "live" && mode != apexcontrol.Lineup {
		mode = "off"
		origin = ""
	}
	base := liveConfig{mode: mode, origin: origin, psk: cfg.LiveAPIPSK, fast: cfg.LiveAPIFast}
	h := &liveHandler{svc: s, limiter: limiter, envCfg: base, cfg: base}
	// DB 单例行覆盖 env：设置页改过之后重启也还是 DB 的值。
	// 路由守卫类测试用 service.New(nil, ...) 起引擎（不连库），先判 nil。
	var row model.ApexSetting
	if s.DB != nil {
		if err := s.DB.Where("id = ?", 1).First(&row).Error; err == nil {
			h.dbSaved, h.dbAt = true, row.UpdatedAt
			h.cfg = normalizeLiveConfig(liveConfig{mode: row.Mode, origin: row.Origin, psk: row.PSK, fast: row.Fast})
		}
	}
	h.hub = apexcontrol.NewHub(h.cfg.mode)
	return h
}

// 绝不从 Host 或 X-Forwarded-Host 生成带凭据的入口。明文地址只供本机回环联调。
func liveOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(raw, "#%\\, \t\n\r") || strings.HasSuffix(u.Host, ":") {
		return ""
	}
	if u.Scheme == "wss" && (u.Port() == "" || u.Port() == "443") {
		return "wss://" + u.Host
	}
	if port, e := strconv.ParseUint(u.Port(), 10, 16); u.Scheme == "ws" && u.Hostname() == "127.0.0.1" && e == nil && port > 0 {
		return "ws://" + u.Host
	}
	return ""
}

func hashLiveToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (h *liveHandler) upgrade(c *gin.Context) {
	defer func() {
		if recover() != nil {
			c.AbortWithStatus(http.StatusInternalServerError)
		}
	}()
	c.Header("Cache-Control", "no-store")
	cfg := h.current()
	if cfg.mode == "off" || c.Request.Method != "GET" || !websocket.IsWebSocketUpgrade(c.Request) || c.GetHeader("Origin") != "" || c.Request.URL.RawQuery != "" || c.Request.URL.RawPath != "" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	ip := h.limiter.resolver.ClientIP(c.Request)
	if ok, _ := h.limiter.allow("liveapi|"+ip, 30, time.Now()); !ok {
		c.AbortWithStatus(http.StatusTooManyRequests)
		return
	}
	token, ok := strings.CutPrefix(c.Param("credential"), "/v1/")
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if !ok || err != nil || len(raw) != 32 || len(token) != 43 {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	digest := hashLiveToken(token)
	h.tokens.Lock()
	defer h.tokens.Unlock()
	var client model.ApexClient
	if res := h.svc.DB.WithContext(c.Request.Context()).Where("token_hash = ? AND revoked_at IS NULL AND expires_at > ?", digest, time.Now()).Limit(1).Find(&client); res.Error != nil || res.RowsAffected != 1 {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	if !h.allowOwner(c.Request.Context(), client.OwnerID) {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	if h.hub.Session(client.ID) != nil {
		c.AbortWithStatus(http.StatusConflict)
		return
	}
	upgrader := websocket.Upgrader{HandshakeTimeout: 3 * time.Second, CheckOrigin: func(r *http.Request) bool { return len(r.Header.Values("Origin")) == 0 }}
	ws, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	game := apexwire.New(ws, cfg.wireOpts())
	if !h.hub.Attach(client.ID, game, client.ExpiresAt) {
		game.Close()
		return
	}
	go h.watchOwner(game, client.OwnerID)
}

func (h *liveHandler) allowOwner(ctx context.Context, owner string) bool {
	var u model.User
	if err := h.svc.DB.WithContext(ctx).Select("id", "role", "status").Where("id = ?", owner).First(&u).Error; err != nil {
		return false
	}
	return h.ownerAllowed(&u)
}

func (h *liveHandler) ownerAllowed(u *model.User) bool {
	return u != nil && u.Status != service.UserStatusSuspended && authorizeAdmin(h.svc, u) == nil && h.svc.RequirePermissionForUser(u, service.PermLiveAPIManage) == nil
}

// 连接寿命可能远长于一个网页会话。沿用后台权限闸门，撤权或停号后不继续收取游戏数据。
func (h *liveHandler) watchOwner(game *apexwire.Client, owner string) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-game.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			allowed := h.allowOwner(ctx, owner)
			cancel()
			if !allowed {
				game.Close()
				return
			}
		}
	}
}

func (h *liveHandler) register(admin *gin.RouterGroup) {
	g := admin.Group("/liveapi", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if err := h.svc.RequirePermissionForUser(currentUser(c), service.PermLiveAPIManage); err != nil {
			respondError(c, err)
			return
		}
		c.Next()
	})
	g.GET("", h.index)
	g.GET("/clients", h.list)
	g.POST("/clients", h.issue)
	g.POST("/clients/:id/rotate", h.issue)
	g.POST("/clients/:id/revoke", h.revoke)
	g.POST("/clients/:id/room", h.room)
	g.GET("/events/:id", h.event)
	g.PUT("/events/:id", h.save)
	g.GET("/settings", h.settingsGet)
	g.PUT("/settings", h.settingsPut)
}

func (h *liveHandler) index(c *gin.Context) {
	type item struct {
		ID     string                 `json:"id"`
		Title  string                 `json:"title"`
		Status model.TournamentStatus `json:"status"`
	}
	events := []item{}
	if err := h.svc.DB.Model(&model.Tournament{}).Select("id,title,status").Order("starts_at desc").Scan(&events).Error; err != nil {
		respondError(c, err)
		return
	}
	cfg := h.current()
	respondOK(c, 200, gin.H{"mode": cfg.mode, "origin": cfg.origin, "maps": apexrules.Maps(), "legends": apexrules.Legends(), "events": events, "psk": cfg.psk != ""})
}

type liveClientView struct {
	model.ApexClient
	Session  *apexcontrol.Session `json:"session,omitempty"`
	Previous *apexwire.Status     `json:"previous,omitempty"`
}

func (h *liveHandler) list(c *gin.Context) {
	var clients []model.ApexClient
	if err := h.svc.DB.Where("owner_id = ? AND revoked_at IS NULL", currentUser(c).ID).Order("created_at DESC").Find(&clients).Error; err != nil {
		respondError(c, err)
		return
	}
	items := make([]liveClientView, 0, len(clients))
	for _, v := range clients {
		items = append(items, liveClientView{ApexClient: v, Session: h.hub.Session(v.ID), Previous: h.hub.Previous(v.ID)})
	}
	respondOK(c, 200, items)
}

func (h *liveHandler) owned(c *gin.Context) (*model.ApexClient, error) {
	id := c.Param("id")
	if _, err := uuid.Parse(id); err != nil {
		return nil, service.NotFound("客户端不存在。")
	}
	var client model.ApexClient
	res := h.svc.DB.Where("id = ? AND owner_id = ? AND revoked_at IS NULL", id, currentUser(c).ID).Limit(1).Find(&client)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected != 1 {
		return nil, service.NotFound("客户端不存在或已撤销。")
	}
	return &client, nil
}

func (h *liveHandler) issue(c *gin.Context) {
	cfg := h.current()
	if cfg.mode == "off" {
		respondError(c, service.Conflict("请先在服务器配置 LiveAPI。"))
		return
	}
	actor := currentUser(c)
	h.tokens.Lock()
	defer h.tokens.Unlock()
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		respondError(c, err)
		return
	}
	secret := base64.RawURLEncoding.EncodeToString(token)
	days := 90
	if cfg.mode == "test" {
		days = 1
	}
	expires := time.Now().UTC().Add(time.Duration(days) * 24 * time.Hour)
	var client *model.ApexClient
	var err error
	action := "issue"
	if c.Param("id") == "" {
		var body struct {
			Label string `json:"label"`
		}
		if !bindJSON(c, &body) {
			return
		}
		body.Label = strings.TrimSpace(body.Label)
		if !apexcontrol.Visible(body.Label, 36) {
			respondError(c, service.BadRequest("请输入 1 至 36 字客户端名称。"))
			return
		}
		var count int64
		if err = h.svc.DB.Model(&model.ApexClient{}).Where("owner_id = ? AND revoked_at IS NULL", actor.ID).Count(&count).Error; err != nil {
			respondError(c, err)
			return
		}
		if count >= 12 {
			respondError(c, service.Conflict("最多保留 12 个客户端，请先撤销不用的地址。"))
			return
		}
		client = &model.ApexClient{ID: uuid.NewString(), OwnerID: actor.ID, Label: body.Label, TokenHash: hashLiveToken(secret), ExpiresAt: expires}
		err = h.svc.DB.Create(client).Error
	} else {
		action = "rotate"
		client, err = h.owned(c)
		if err == nil {
			err = h.svc.DB.Model(client).Updates(map[string]any{"token_hash": hashLiveToken(secret), "expires_at": expires}).Error
			if err == nil {
				h.hub.Disconnect(client.ID)
			}
		}
	}
	if err != nil {
		respondError(c, err)
		return
	}
	h.svc.RecordAudit(actor, "liveapi."+action, "apex_client", client.ID, "签发专属连接，旧连接立即失效")
	respondOK(c, 200, gin.H{"id": client.ID, "url": cfg.origin + "/liveapi/v1/" + secret, "expiresAt": expires})
}

func (h *liveHandler) revoke(c *gin.Context) {
	h.tokens.Lock()
	defer h.tokens.Unlock()
	client, err := h.owned(c)
	if err != nil {
		respondError(c, err)
		return
	}
	if err = h.svc.DB.Model(client).Update("revoked_at", time.Now().UTC()).Error; err != nil {
		respondError(c, err)
		return
	}
	h.hub.Disconnect(client.ID)
	h.svc.RecordAudit(currentUser(c), "liveapi.revoke", "apex_client", client.ID, "撤销专属连接")
	respondOK(c, 200, gin.H{"revoked": true})
}

func liveTournament(db *gorm.DB, id string) (*model.Tournament, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, service.BadRequest("赛事编号无效。")
	}
	var t model.Tournament
	if err := db.Where("id = ?", id).First(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

// ── 连接设置（波 P126.9）──
// env 是启动基线；这里存 DB 单例行并热覆盖。origin 校验与 liveOrigin 同口径，
// 模式枚举与启动一致——两条路进来的值必须走同一把尺子。

type liveSettingsInput struct {
	Mode   string  `json:"mode"`
	Origin string  `json:"origin"`
	PSK    *string `json:"psk"` // nil=不改，""=清空
	Fast   bool    `json:"fast"`
}

func (h *liveHandler) settingsView(saved bool, at time.Time) gin.H {
	cfg := h.current()
	source := "env"
	if saved {
		source = "db"
	}
	return gin.H{
		"mode": cfg.mode, "origin": cfg.origin, "psk": cfg.psk, "fast": cfg.fast,
		"source":    source,
		"env":       gin.H{"mode": h.envCfg.mode, "origin": h.envCfg.origin, "fast": h.envCfg.fast},
		"updatedAt": at,
	}
}

func (h *liveHandler) settingsGet(c *gin.Context) {
	h.cfgMu.RLock()
	saved, at := h.dbSaved, h.dbAt
	h.cfgMu.RUnlock()
	respondOK(c, 200, h.settingsView(saved, at))
}

func (h *liveHandler) settingsPut(c *gin.Context) {
	var in liveSettingsInput
	if err := c.ShouldBindJSON(&in); err != nil {
		respondError(c, service.BadRequest("参数格式有误。"))
		return
	}
	mode := strings.TrimSpace(in.Mode)
	if mode != "off" && mode != "read" && mode != "test" && mode != "live" && mode != apexcontrol.Lineup {
		respondError(c, service.BadRequest("模式只能是 off / read / lineup / test / live。"))
		return
	}
	origin := strings.TrimSpace(in.Origin)
	if origin != "" && liveOrigin(origin) == "" {
		respondError(c, service.BadRequest("入口只认 wss://域名[:443]，或本机联调的 ws://127.0.0.1:端口。"))
		return
	}
	if mode != "off" && origin == "" {
		respondError(c, service.BadRequest("非 off 模式需要填写游戏侧 WSS 入口。"))
		return
	}
	psk := h.current().psk
	if in.PSK != nil {
		psk = strings.TrimSpace(*in.PSK)
		if len(psk) > 128 {
			respondError(c, service.BadRequest("PSK 最长 128 字符。"))
			return
		}
	}
	row := model.ApexSetting{
		ID: 1, Mode: mode, Origin: origin, PSK: psk, Fast: in.Fast,
		UpdatedBy: currentUser(c).ID, UpdatedAt: time.Now(),
	}
	if err := h.svc.DB.Save(&row).Error; err != nil {
		respondError(c, err)
		return
	}
	cfg := normalizeLiveConfig(liveConfig{mode: mode, origin: origin, psk: psk, fast: in.Fast})
	h.cfgMu.Lock()
	h.cfg, h.dbSaved, h.dbAt = cfg, true, row.UpdatedAt
	h.cfgMu.Unlock()
	h.hub.SetMode(cfg.mode)
	respondOK(c, 200, h.settingsView(true, row.UpdatedAt))
}

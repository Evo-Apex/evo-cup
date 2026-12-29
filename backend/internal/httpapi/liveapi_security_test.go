package httpapi

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/YtMour/ApexNexus/backend/internal/config"
	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/YtMour/ApexNexus/backend/internal/service"
)

func TestLiveAPITLSRejectsInvalidEndpointsAndDoesNotLogSecrets(t *testing.T) {
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(old)
	server := httptest.NewTLSServer(newRoutedEngine(t, config.Config{LiveAPIOrigin: "wss://example.invalid:443", LiveAPIMode: "test"}))
	defer server.Close()
	tlsClient := server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	dialer := websocket.Dialer{TLSClientConfig: tlsClient}
	secret := "no-record-this-lab-fixture"
	wsURL := "wss" + strings.TrimPrefix(server.URL, "https")
	for _, tc := range []struct {
		path, origin string
		status       int
	}{
		{"/liveapi/v1/" + secret, "", 401},
		{"/liveapi/v1/" + secret + "?anything=" + secret, "", 404},
		{"/liveapi/v1/" + secret, "https://other.invalid", 404},
		{"/liveapi/v2/" + secret, "", 401},
	} {
		h := http.Header{}
		if tc.origin != "" {
			h.Set("Origin", tc.origin)
		}
		conn, response, err := dialer.Dial(wsURL+tc.path, h)
		if conn != nil {
			conn.Close()
			t.Fatal("无效凭据握手成功")
		}
		if err == nil || response == nil || response.StatusCode != tc.status {
			t.Fatal("未按预期拒绝游戏连接")
		}
		response.Body.Close()
	}
	for _, method := range []string{"GET", "POST", "HEAD", "OPTIONS"} {
		req, _ := http.NewRequest(method, server.URL+"/liveapi/v1/"+secret+"?anything="+secret, nil)
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal("测试访问失败")
		}
		res.Body.Close()
	}
	server.Close()
	if strings.Contains(logs.String(), secret) {
		t.Fatal("原始握手地址进入访问日志")
	}
}

func TestLiveAPIOffAndRateLimit(t *testing.T) {
	for _, mode := range []string{"off", "typo", "read"} {
		router := newRoutedEngine(t, config.Config{LiveAPIOrigin: "wss://example.invalid", LiveAPIMode: mode})
		for i := 0; i < 31; i++ {
			req := httptest.NewRequest("GET", "/liveapi/v1/not-a-real-client", nil)
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "websocket")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			want := 404
			if mode == "read" {
				want = 401
				if i >= 30 {
					want = 429
				}
			}
			if w.Code != want {
				t.Fatalf("mode %s attempt %d got %d want %d", mode, i+1, w.Code, want)
			}
		}
	}
}

func TestLiveAPIHasIndependentPermissionAndPrivateClientFields(t *testing.T) {
	s := service.New(nil, nil, nil, "test")
	h := newLiveHandler(s, config.Config{}, nil)
	if !h.ownerAllowed(&model.User{Role: model.RoleAdmin}) || h.ownerAllowed(nil) || h.ownerAllowed(&model.User{Role: model.RoleAdmin, Status: service.UserStatusSuspended}) {
		t.Fatal("签发人被停用或删除后不允许游戏连接")
	}
	for _, role := range []model.Role{model.RoleMaintainer, model.RoleOrganizer, model.RoleCaptain, model.RolePlayer} {
		if h.ownerAllowed(&model.User{Role: role}) {
			t.Fatal("新权限未授权", role)
		}
		r := gin.New()
		g := r.Group("/admin", func(c *gin.Context) { c.Set(ctxUser, &model.User{ID: "demo", Role: role}) })
		h.register(g)
		for _, route := range r.Routes() {
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest(route.Method, route.Path, nil))
			if rec.Code != 403 {
				t.Fatalf("%s 未显式授权却可访问 %s", role, route.Path)
			}
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("缺少禁止缓存响应头")
			}
		}
	}
	payload, err := json.Marshal(liveClientView{ApexClient: model.ApexClient{ID: "visible", OwnerID: "sensitive-owner", TokenHash: "sensitive-digest"}})
	if err != nil || bytes.Contains(payload, []byte("sensitive")) || !bytes.Contains(payload, []byte("visible")) {
		t.Fatal("客户端列表序列化不符合约定")
	}
}

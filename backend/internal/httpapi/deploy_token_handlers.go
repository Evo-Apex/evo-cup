package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/YtMour/ApexNexus/backend/internal/service"
)

/**
 * 部署令牌（波 P129.6）：更新接口的机器凭据。
 *
 * 两块东西：
 *  1. deployGate——update 六条路由的组级网关：Authorization 头是
 *     `Bearer apnx_…` 就走令牌校验（命中打 ctxDeployToken 旗，
 *     requireUpdatePerm 见旗放行——令牌 scope 只有 update，闸就是它自己）；
 *     否则回落到会话链路（Authenticate + authorizeAdmin，与 admin 组同口径）。
 *     前缀分流而不是「先试令牌再试 JWT」：两条形目在头里就分得清，
 *     没有「JWT 被拿去当令牌哈希查一遍库」的探测面。
 *  2. deployTokenHandler——令牌管理三件套（列表 / 创建 / 吊销），挂在
 *     admin 组里：管理动作本身要会话登录态，令牌只管消费侧。
 */

const ctxDeployToken = "apexnexus.deploy-token"

// deployGate 是 update 组的网关：令牌或会话，二选一进门。
// 分流看两刀：先切 "Bearer "，再看剩串是不是 apnx_ 开头——是才进令牌分支
// （Verify 里还有一道前缀+长度粗筛）；不是就老老实实走会话链路。
// 第一版只切了 "Bearer " 就丢给 Verify，会话 JWT 也被当令牌查库，
// 查不到直接 401 invalid_token——journey 第 13 步 GET schedule 三连挂实锤。
func (h *updateHandler) deployGate(c *gin.Context) {
	if raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer "); ok {
		raw = strings.TrimSpace(raw)
		if strings.HasPrefix(raw, service.DeployTokenPrefix) {
			if h.svc.VerifyDeployToken(raw) {
				c.Set(ctxDeployToken, true)
				return // 旗已落，gin 顺着链走到 handler。
			}
			respondUpdateError(c, http.StatusUnauthorized, "invalid_token", "部署令牌无效或已吊销")
			return
		}
	}
	user, err := h.svc.Authenticate(bearer(c))
	if err != nil {
		respondError(c, err)
		return
	}
	if err := authorizeAdmin(h.svc, user); err != nil {
		respondError(c, err)
		return
	}
	c.Set(ctxUser, user)
}

// ---------- 管理三件套（会话登录态） ----------

type deployTokenHandler struct {
	svc *service.Service
}

func (h *deployTokenHandler) list(c *gin.Context) {
	respondOK(c, http.StatusOK, gin.H{"tokens": h.svc.ListDeployTokens()})
}

// create 创建令牌：明文只在回包里出现一次（库里只有 sha256），前端当场
// 弹框展示 + 复制，关了就再也看不到——丢了就吊销重建。
func (h *deployTokenHandler) create(c *gin.Context) {
	var in struct {
		Name string `json:"name"`
	}
	if !bindJSONOptional(c, &in) {
		return
	}
	user := currentUser(c)
	createdBy := ""
	if user != nil {
		createdBy = user.ID
	}
	row, plain, err := h.svc.CreateDeployToken(in.Name, createdBy)
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, gin.H{
		"id":        row.ID,
		"name":      row.Name,
		"scope":     row.Scope,
		"token":     plain, // 仅这一次。
		"createdAt": row.CreatedAt,
	})
}

func (h *deployTokenHandler) revoke(c *gin.Context) {
	if err := h.svc.RevokeDeployToken(c.Param("id")); err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, gin.H{"revoked": c.Param("id")})
}
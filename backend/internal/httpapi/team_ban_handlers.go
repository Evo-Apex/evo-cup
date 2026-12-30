package httpapi

// 波 P130.4 战队禁赛：后台三条路由——开处罚、查历史、提前解除。
// 选手信息的处罚记录走 /users/:id/bans（所在 + 曾任队长战队，新到旧）。

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/YtMour/ApexNexus/backend/internal/service"
)

type teamBanInput struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	Until  string `json:"until"` // RFC3339 或空（永久）
}

type revokeBanInput struct {
	Reason string `json:"reason"`
}

// issueTeamBan POST /api/admin/teams/:id/bans
func (h *adminHandler) issueTeamBan(c *gin.Context) {
	var in teamBanInput
	if !bindJSON(c, &in) {
		return
	}
	var until *time.Time
	if strings.TrimSpace(in.Until) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(in.Until))
		if err != nil {
			respondError(c, service.BadRequest("禁赛结束时间格式不对"))
			return
		}
		until = &parsed
	}
	ban, err := h.svc.IssueTeamBan(currentUser(c), c.Param("id"), service.TeamBanInput{
		Kind: in.Kind, Reason: in.Reason, Until: until,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, ban)
}

// teamBans GET /api/admin/teams/:id/bans
func (h *adminHandler) teamBans(c *gin.Context) {
	bans, err := h.svc.ListTeamBans(c.Param("id"))
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, gin.H{"items": bans})
}

// revokeTeamBan POST /api/admin/bans/:id/revoke
func (h *adminHandler) revokeTeamBan(c *gin.Context) {
	var in revokeBanInput
	if !bindJSON(c, &in) {
		return
	}
	ban, err := h.svc.RevokeTeamBan(currentUser(c), c.Param("id"), in.Reason)
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, ban)
}

// userTeamBans GET /api/admin/users/:id/bans —— 选手信息里的处罚记录。
func (h *adminHandler) userTeamBans(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	items, err := h.svc.BansForUserTeams(id)
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, gin.H{"items": items})
}
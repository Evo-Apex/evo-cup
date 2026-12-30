package httpapi

// 波 P137 队伍签到：公开读签到墙，登录写（队员签自己队 / 管理员签任何队），
// DELETE 清空是管理员动作。

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type teamCheckinInput struct {
	TeamID string `json:"teamId"`
	Undo   bool   `json:"undo"`
}

// tournamentCheckin GET /api/tournaments/:id/checkin —— 签到墙（公开只读）。
func (h *tournamentHandler) tournamentCheckin(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	view, err := h.svc.TournamentCheckinView(id)
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, view)
}

// teamCheckin POST /api/tournaments/:id/checkin —— 签到 / 撤销。
func (h *tournamentHandler) teamCheckin(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var in teamCheckinInput
	if !bindJSON(c, &in) {
		return
	}
	view, err := h.svc.TeamCheckin(currentUser(c), id, in.TeamID, in.Undo)
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, view)
}

// clearTeamCheckins DELETE /api/tournaments/:id/checkin —— 管理员清空。
func (h *tournamentHandler) clearTeamCheckins(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	view, err := h.svc.ClearTeamCheckins(currentUser(c), id)
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, view)
}
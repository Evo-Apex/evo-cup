package httpapi

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/apexcontrol"
	"github.com/YtMour/ApexNexus/backend/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *liveHandler) room(c *gin.Context) {
	var body roomRequest
	if !bindJSON(c, &body) {
		return
	}
	client, err := h.owned(c)
	if err != nil {
		respondError(c, err)
		return
	}
	if !time.Now().Before(client.ExpiresAt) || h.current().mode == "off" {
		respondError(c, service.Conflict("连接地址已过期或入口已关闭。"))
		return
	}
	id, actor, ctx := client.ID, currentUser(c), c.Request.Context()
	var session *apexcontrol.Session
	switch body.Action {
	case "read":
		session, err = h.hub.Read(ctx, id, body.Ticket, "")
	case "bind":
		if _, e := liveTournament(h.svc.DB.WithContext(ctx), body.Event); e != nil {
			respondError(c, e)
			return
		}
		session, err = h.hub.Read(ctx, id, body.Ticket, body.Event)
		if err == nil {
			h.svc.RecordAudit(actor, "liveapi.bind", "tournament", body.Event, "绑定客户端 "+id)
		}
	case "unbind":
		err = h.hub.Unbind(id, body.Ticket)
		if err == nil {
			h.svc.RecordAudit(actor, "liveapi.unbind", "apex_client", id, "解除赛事绑定")
		}
	case "stop":
		err = h.hub.Stop(id, body.Ticket, body.JobID)
	case "apply", "restore", "announce":
		cfg := apexcontrol.Config{}
		if body.Action == "apply" {
			reports := body.Scope == apexcontrol.All || body.Scope == apexcontrol.Bans
			data, e := loadLiveData(h.svc.DB.WithContext(ctx), body.Event, reports)
			if e != nil {
				respondError(c, e)
				return
			}
			cfg, e = data.config(body)
			if e != nil {
				respondError(c, e)
				return
			}
			cfg.VerifyPlan = func(jobCtx context.Context) error {
				// 入队后 HTTP 请求会结束，使用任务的独立上下文，不保留 Gin 请求。
				checkCtx, cancel := context.WithTimeout(jobCtx, 3*time.Second)
				defer cancel()
				current, err := loadLiveData(h.svc.DB.WithContext(checkCtx), body.Event, reports)
				if err != nil {
					return errors.New("无法复核站内配置，已停止推送，请重读大厅。")
				}
				if _, err = current.config(body); err != nil {
					return errors.New("站内名单、选点或本局配置已变化，已停止推送，请重新读取并核对。")
				}
				return nil
			}
		}
		if body.Action == "announce" {
			view := h.hub.Session(id)
			if view == nil || view.Ticket != body.Ticket || body.Announcement == "" || view.Announcement != body.Announcement {
				respondError(c, service.Conflict("公告与当前房间禁用不一致，请重新核对。"))
				return
			}
		}
		// 审计只记录操作结果，绝不包含游戏令牌、握手地址、选手资料或大厅原始报文。
		session, err = h.hub.Start(id, body.Ticket, body.Event, body.Action, cfg, func(j apexcontrol.Job) {
			detail := fmt.Sprintf("客户端 %s，版本 %d，局次 %d，%s %s，%s，%d/%d，%s", id, body.Revision, j.Game, cfg.Scope, cfg.Playlist, j.State, j.Done, j.Total, j.Message)
			h.svc.RecordAudit(actor, "liveapi."+j.Action, "tournament", body.Event, detail)
		})
	default:
		respondError(c, service.BadRequest("不支持该操作。"))
		return
	}
	if err != nil {
		respondError(c, service.Conflict("%s", err))
		return
	}
	if session == nil {
		session = h.hub.Session(id)
	}
	respondOK(c, 200, session)
}

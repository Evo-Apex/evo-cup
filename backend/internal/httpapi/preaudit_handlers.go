package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/YtMour/ApexNexus/backend/internal/service"
)

// preauditHandler 是「选手截图预审」的三组入口：
//
//	后台队列与设置   /api/admin/preaudit/*
//	判决落库         PATCH /api/admin/player-verifications/:id（顺带写判决）
//	密钥拉训练数据   /api/v1/preaudit/training/*
//
// 三组放同一个文件：它们围绕同一张表，拆三个文件会让「设置改了以后谁受影响」
// 散在三处读不出来。
type preauditHandler struct {
	svc *service.Service
}

// ================================================================ 队列

// queue 返回预审队列一页。status 过滤选手审核状态，tier 过滤分流档位。
func (h *preauditHandler) queue(c *gin.Context) {
	items, total, err := h.svc.Preaudit().Queue(service.PreauditQueueInput{
		Status: c.Query("status"),
		Tier:   c.Query("tier"),
		Q:      c.Query("q"),
		Limit:  queryInt(c, "limit", 50),
		Offset: queryInt(c, "offset", 0),
	})
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, gin.H{"items": items, "total": total})
}

// summaries 是列表页用的批量摘要：一次 50 个 userId 换一张 map。
//
//	GET /api/admin/preaudit/summary?ids=a,b,c
//
// 为什么不做成队列接口的一个字段：队列走的是 /admin/player-verifications
// （选手审核页自己那套分页），预审徽章要挂在**那一页**的行上，不是挂在
// 预审队列的行上。两个页面各自分页，只能按 id 批量点查。
func (h *preauditHandler) summaries(c *gin.Context) {
	raw := c.Query("ids")
	ids := make([]string, 0, 64)
	for _, part := range strings.Split(raw, ",") {
		if t := strings.TrimSpace(part); t != "" {
			ids = append(ids, t)
		}
	}
	items, err := h.svc.Preaudit().PreauditSummaries(ids)
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, gin.H{"items": items})
}

// detail 返回一个人的完整预审结果（含高亮框坐标）。
func (h *preauditHandler) detail(c *gin.Context) {
	id, ok := pathID(c, "userId")
	if !ok {
		return
	}
	res, verdicts, user, err := h.svc.Preaudit().PreauditDetail(id)
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, gin.H{
		"result": res, "verdicts": verdicts, "user": user, "rules": h.svc.Preaudit().Rules(),
	})
}

// stats 返回后台统计。
func (h *preauditHandler) stats(c *gin.Context) {
	st, err := h.svc.Preaudit().PreauditStats()
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, st)
}

// ================================================================ 跑批

// run 跑一轮。body 可选 {userIds, force, limit, async}。
//
// 什么时候走后台：`async` 显式给了就听它的；没给时看「force + 没指定人 + 没限流」
// 这三个条件——同时成立就必然是全量重算，652 人走 sidecar 要几分钟，同步跑必然
// 撞网关的响应超时。生产上实锤过：审核员点「全部重算」拿到 504，回后台一看
// total 429、byTier 全是 look，跑批其实还在后台跑，只是响应丢了，页面上完全
// 读不出来。返回 `{async: true, job: {...}}`，前端轮 runStatus。
//
// 单人重算 / 抽查 N 人仍然同步（limit 1 那类一秒就回）。
func (h *preauditHandler) run(c *gin.Context) {
	var in struct {
		UserIDs []string `json:"userIds"`
		Force   bool     `json:"force"`
		Limit   int      `json:"limit"`
		Async   *bool    `json:"async"`
	}
	_ = bindJSONOptional(c, &in)
	input := service.PreauditRunInput{UserIDs: in.UserIDs, Force: in.Force, Limit: in.Limit}

	async := in.Async != nil && *in.Async
	if in.Async == nil && in.Force && len(in.UserIDs) == 0 && in.Limit == 0 {
		async = true
	}

	if async {
		st, err := h.svc.Preaudit().PreauditRunAsync(input)
		if err != nil {
			respondError(c, err)
			return
		}
		h.svc.RecordAudit(currentUser(c), "preaudit.run", "preaudit", "",
			"预审跑批转后台 job "+st.ID+"：队列 "+strconv.Itoa(st.Scanned)+" 人")
		respondOK(c, http.StatusOK, gin.H{"async": true, "job": st})
		return
	}

	rep, err := h.svc.Preaudit().PreauditRun(c.Request.Context(), input)
	if err != nil {
		respondError(c, err)
		return
	}
	h.svc.RecordAudit(currentUser(c), "preaudit.run", "preaudit", "",
		"预审跑批："+strconv.Itoa(rep.Done)+"/"+strconv.Itoa(rep.Scanned))
	respondOK(c, http.StatusOK, rep)
}

// runStatus 查后台跑批的进度。前端每 2 秒轮一次，finished 之后停。
func (h *preauditHandler) runStatus(c *gin.Context) {
	id, ok := pathID(c, "jobId")
	if !ok {
		return
	}
	st, err := h.svc.Preaudit().PreauditJobProgress(id)
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, st)
}

// recompute 重算一个人。
func (h *preauditHandler) recompute(c *gin.Context) {
	id, ok := pathID(c, "userId")
	if !ok {
		return
	}
	res, err := h.svc.Preaudit().PreauditRecompute(id)
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, res)
}

// ================================================================ 判决

// verdictInput 是 PATCH /api/admin/player-verifications/:id 上挂的判决字段。
type verdictInput struct {
	Decision string `json:"preauditDecision"` // approved | rejected | need_review | ""
	Note     string `json:"preauditNote"`
	// OcrVerdict 是机器评判那一组：ok | wrong | ""（没点）。
	OcrVerdict string `json:"preauditOcr"`
	// Source 区分队列点的还是训练页点的。
	Source string `json:"source"`
}

// recordVerdict 单独记一条判决（不动 verify_status）。
func (h *preauditHandler) recordVerdict(c *gin.Context) {
	id, ok := pathID(c, "userId")
	if !ok {
		return
	}
	var in verdictInput
	if !bindJSON(c, &in) {
		return
	}
	v, err := h.svc.Preaudit().RecordPreauditVerdict(currentUser(c), id, in.Decision, in.Note, in.OcrVerdict, in.Source)
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, v)
}

// trainDraw 训练页抽一批：随机 n 个有预审结果的人。
//
//	GET /api/admin/preaudit/train/draw?seed=…&n=30
//
// seed 缺省取当前时间——进页面第一次自动抽一批；前端「刷新抽取」换新 seed。
// 同 seed 同批，审核员中途刷页面不会换一批人。
func (h *preauditHandler) trainDraw(c *gin.Context) {
	seed, err := strconv.ParseInt(strings.TrimSpace(c.Query("seed")), 10, 64)
	if err != nil || seed == 0 {
		seed = time.Now().UnixNano() % 1_000_000_000
	}
	n := queryInt(c, "n", 30)
	items, derr := h.svc.Preaudit().TrainDraw(n, seed)
	if derr != nil {
		respondError(c, derr)
		return
	}
	respondOK(c, http.StatusOK, gin.H{"items": items, "seed": seed, "n": len(items)})
}

// ================================================================ 设置

// getSettings 返回设置 + 默认值（前端做「恢复默认」的 diff 用）。
func (h *preauditHandler) getSettings(c *gin.Context) {
	cur := h.svc.Preaudit().Settings()
	dft := h.svc.Preaudit().SettingsDefault()
	respondOK(c, http.StatusOK, gin.H{"settings": cur, "defaults": dft, "rules": h.svc.Preaudit().Rules()})
}

// saveSettings 存设置。前端把改过的键发过来。
func (h *preauditHandler) saveSettings(c *gin.Context) {
	var body map[string]any
	if !bindJSON(c, &body) {
		return
	}
	str := func(k string) (string, bool) {
		v, ok := body[k]
		if !ok {
			return "", false
		}
		switch t := v.(type) {
		case string:
			return t, true
		case float64:
			return strconv.FormatFloat(t, 'f', -1, 64), true
		case bool:
			return strconv.FormatBool(t), true
		}
		return "", false
	}
	keys := []string{
		"autoMin", "fastMin", "dupHamMax", "dupNccMin", "dupIronNcc", "dupCapConf",
		"seasonCur", "seasonLast", "seasonMinValid",
		"rankedFamily", "nonRankedModes", "navTokens", "careerTokens", "careerHard", "tpTokens", "headers",
		"counterRe", "penSplit", "penFewLines", "penTiny", "penSoloVote",
		"penSeasonOld", "penModeOdd", "penNoSeason", "penDup", "penSeasonMis", "penNoSeasonR", "penSwap",
		"fewLines", "tinySide", "badgeNavN", "ocrBase", "uploadDir", "ocrTimeout", "workers",
	}
	pair := map[string]string{}
	for _, k := range keys {
		if v, ok := str(k); ok {
			pair["preaudit."+k] = v
		}
	}
	if err := h.svc.Preaudit().SaveSettings(pair, currentUser(c)); err != nil {
		respondError(c, err)
		return
	}
	h.svc.RecordAudit(currentUser(c), "preaudit.settings", "preaudit", "",
		"更新预审设置："+strconv.Itoa(len(pair))+" 项")
	respondOK(c, http.StatusOK, gin.H{"saved": len(pair)})
}

// ================================================================ 密钥

// listKeys 列出密钥。
func (h *preauditHandler) listKeys(c *gin.Context) {
	keys, err := h.svc.Preaudit().ListKeys()
	if err != nil {
		respondError(c, err)
		return
	}
	respondOK(c, http.StatusOK, gin.H{"items": keys})
}

// createKey 生成一把密钥，明文只回这一次。
func (h *preauditHandler) createKey(c *gin.Context) {
	var in struct {
		Name   string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	_ = bindJSONOptional(c, &in)
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "训练拉取 " + time.Now().Format("01-02 15:04")
	}
	view, err := h.svc.Preaudit().CreateKey(name, in.Scopes, currentUser(c))
	if err != nil {
		respondError(c, err)
		return
	}
	h.svc.RecordAudit(currentUser(c), "preaudit.key.create", "preaudit", view.ID, "新建预审密钥："+name)
	respondOK(c, http.StatusOK, view)
}

// revokeKey 吊销。
func (h *preauditHandler) revokeKey(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	if err := h.svc.Preaudit().RevokeKey(id); err != nil {
		respondError(c, err)
		return
	}
	h.svc.RecordAudit(currentUser(c), "preaudit.key.revoke", "preaudit", id, "吊销预审密钥")
	respondOK(c, http.StatusOK, gin.H{"ok": true})
}

// ================================================================ 密钥拉取

// trainingExport 是给人 / 脚本吃的训练导出。
//
//	GET /api/v1/preaudit/training/export?token=pa_xxx
//	GET /api/v1/preaudit/training/export   （X-Preaudit-Key: pa_xxx）
//
// 两种传法都行：脚本放 query 里省事，长驻进程放 header 里。
// 返回 verdict JOIN result：每条带人工判决 + 机器当时的结论 + 图 URL。
func (h *preauditHandler) trainingExport(c *gin.Context) {
	raw := c.GetHeader("X-Preaudit-Key")
	if raw == "" {
		raw = c.Query("token")
	}
	since := time.Time{}
	if v := c.Query("since"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			since = t
		}
	}
	limit := queryInt(c, "limit", 500)
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	// 导出走密钥，不占权限系统：所以 scope 校验在这里做，不走 RequirePermission。
	if _, err := h.svc.Preaudit().AuthorizeKey(raw, "training:read"); err != nil {
		respondError(c, err)
		return
	}
	pairs, err := h.svc.Preaudit().TrainingExport(service.TrainingExportInput{
		Since: since, Status: c.Query("status"), Limit: limit,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="preaudit-training.json"`)
	respondOK(c, http.StatusOK, gin.H{
		"exportedAt": time.Now().UTC(),
		"count":      len(pairs),
		"items":      pairs,
	})
}

// trainingManifest 是密钥能力的自描述：脚本先打这个，知道该打哪些路。
func (h *preauditHandler) trainingManifest(c *gin.Context) {
	respondOK(c, http.StatusOK, gin.H{
		"name":    "ApexNexus 截图预审训练接口",
		"version": "v1",
		"auth":    "X-Preaudit-Key: <token> 或 ?token=<token>，scope training:read",
		"endpoints": []gin.H{
			{"path": "/api/v1/preaudit/training/export", "method": "GET",
				"desc": "判决 + 机器结论的训练对", "params": "since(RFC3339) status approved|rejected|need_review limit<=5000"},
			{"path": "/api/v1/preaudit/training/manifest", "method": "GET", "desc": "本清单"},
		},
	})
}

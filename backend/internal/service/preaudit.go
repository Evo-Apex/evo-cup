package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/YtMour/ApexNexus/backend/internal/preaudit"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ================================================================ 接线

// Preaudit 是 service 上的预审入口集合。
type Preaudit struct{ s *Service }

// Preaudit 返回预审服务句柄。
func (s *Service) Preaudit() *Preaudit { return &Preaudit{s: s} }

// 跑批的 Runner 必须单例。job 进度表挂在 Runner 上，而 Preaudit 是
// `Service.Preaudit()` 每次 new 出来的——跟着 new 就等于每次查进度都是空表，
// 永远 404。
var (
	runOnce   sync.Once
	runRunner *preaudit.Runner
)

func (p *Preaudit) runner() *preaudit.Runner {
	runOnce.Do(func() { runRunner = preaudit.NewRunner(p.s.DB) })
	return runRunner
}

func (p *Preaudit) get(key string) (string, bool) {
	var st model.Setting
	if err := p.s.DB.Where("key = ?", "preaudit."+key).First(&st).Error; err != nil {
		return "", false
	}
	return st.Value, true
}

// Settings 返回当前设置。
func (p *Preaudit) Settings() preaudit.Settings {
	return preaudit.LoadSettings(p.get)
}

// SettingsDefault 返回出厂默认值，后台「恢复默认」用。
func (p *Preaudit) SettingsDefault() preaudit.Settings {
	return preaudit.LoadSettings(func(string) (string, bool) { return "", false })
}

const preauditSettingPrefix = "preaudit."

// SaveSettings 把后台表单存进 KV。只存「跟默认值不同的键」——
// 加新字段时不用迁移老库，缺的键自动落默认值。
func (p *Preaudit) SaveSettings(in map[string]string, actor *model.User) error {
	now := time.Now().UTC()
	by := ""
	if actor != nil {
		by = actor.ID
	}
	return p.s.DB.Transaction(func(tx *gorm.DB) error {
		for k, v := range in {
			if !strings.HasPrefix(k, preauditSettingPrefix) {
				continue
			}
			suffix := strings.TrimPrefix(k, preauditSettingPrefix)
			if suffix == "" || strings.ContainsAny(suffix, ".") {
				continue // 防注入：只允许 preaudit.<单层名>
			}
			row := model.Setting{Key: k, Value: v, UpdatedBy: by, UpdatedAt: now}
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ================================================================ 队列

// PreauditQueueInput 是队列查询参数。
type PreauditQueueInput struct {
	Status string
	Tier   string
	Q      string
	Limit  int
	Offset int
}

// PreauditQueue 返回一页预审队列。
func (p *Preaudit) Queue(in PreauditQueueInput) ([]preaudit.QueueItem, int, error) {
	return p.runner().Queue(in.Status, in.Tier, in.Q, in.Limit, in.Offset)
}

// TrainDraw 训练页抽一批：随机 n 个有预审结果的人，seed 可复现。
func (p *Preaudit) TrainDraw(n int, seed int64) ([]preaudit.QueueItem, error) {
	return p.runner().TrainDraw(n, seed)
}

// PreauditSummaries 一次返回多个用户的预审摘要。
//
// 队列一屏 50 行，行内各查一次就是 50 个请求。审核员进页面那一下
// 该是一次批量拿完，行内只读 map。返回 map 而不是数组：前端按 userId
// 取，不用再扫一遍。
func (p *Preaudit) PreauditSummaries(userIDs []string) (map[string]preaudit.QueueItem, error) {
	out := map[string]preaudit.QueueItem{}
	if len(userIDs) == 0 {
		return out, nil
	}
	if len(userIDs) > 500 {
		userIDs = userIDs[:500]
	}
	var rows []preaudit.QueueItem
	err := p.s.DB.Table("users AS u").
		Joins("LEFT JOIN preaudit_results pr ON pr.user_id = u.id").
		Where("u.id IN ?", userIDs).
		Select(`u.id, u.username, u.nickname, u.ea_id, u.qq, u.avatar_url,
			u.rank_screenshot_url, u.history_rank_screenshot_url, u.verify_status,
			u.created_at AS subm_at,
			pr.user_id, pr.tier, pr.tier_label, pr.confidence, pr.rules, pr.soft_signals, pr.suggestions,
			pr.dup_kind, pr.dup_distance, pr.dup_ncc, pr.engine_version, pr.computed_at`).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.UserID] = r
	}
	return out, nil
}

// PreauditStats 返回后台统计。
func (p *Preaudit) PreauditStats() (preaudit.Stats, error) { return p.runner().Stats() }

// PreauditDetail 返回单个用户的完整预审结果 + 判决历史。
func (p *Preaudit) PreauditDetail(userID string) (*model.PreauditResult, []model.PreauditVerdict, *model.User, error) {
	var res model.PreauditResult
	err := p.s.DB.Where("user_id = ?", userID).First(&res).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return nil, nil, nil, err
	}
	var vs []model.PreauditVerdict
	p.s.DB.Where("user_id = ?", userID).Order("created_at DESC").Limit(20).Find(&vs)
	var u model.User
	if err := p.s.DB.Select("id", "username", "nickname", "ea_id", "qq", "avatar_url",
		"rank_screenshot_url", "history_rank_screenshot_url", "verify_status", "verify_note", "rank_tier").
		First(&u, "id = ?", userID).Error; err != nil {
		return nil, nil, nil, NotFound("选手不存在")
	}
	if err != nil {
		return &res, vs, &u, nil
	}
	return &res, vs, &u, nil
}

// ================================================================ 跑批

// PreauditRunInput 是跑批参数。
type PreauditRunInput struct {
	UserIDs []string
	Force   bool
	Limit   int
}

// PreauditRun 跑一轮。同步执行（后台点一下等结果）；worker 二进制走同一条路。
func (p *Preaudit) PreauditRun(ctx context.Context, in PreauditRunInput) (*preaudit.JobReport, error) {
	s := p.Settings()
	return p.runner().Run(ctx, s, preaudit.Job{UserIDs: in.UserIDs, Force: in.Force, Limit: in.Limit}, nil)
}

// PreauditRunAsync 后台跑一轮，立刻返回 job 进度快照。
//
// 跟 PreauditRun 的区别只是「谁等结果」：这条把 Run 扔进 goroutine 就返回，
// 前端轮 GET /admin/preaudit/run/:jobId 看进度。全量 652 人走 sidecar 要几分钟，
// 同步跑必然撞网关的响应超时。
func (p *Preaudit) PreauditRunAsync(in PreauditRunInput) (*preaudit.JobState, error) {
	return p.runner().RunAsync(p.Settings(), preaudit.Job{UserIDs: in.UserIDs, Force: in.Force, Limit: in.Limit})
}

// PreauditJobProgress 查一个后台跑批的进度。
func (p *Preaudit) PreauditJobProgress(id string) (*preaudit.JobState, error) {
	st, ok := p.runner().JobProgress(id)
	if !ok {
		return nil, NotFound("跑批任务不存在——可能进程重启过")
	}
	return st, nil
}

// PreauditRecompute 重算一个人。
func (p *Preaudit) PreauditRecompute(userID string) (*model.PreauditResult, error) {
	var u model.User
	if err := p.s.DB.First(&u, "id = ?", userID).Error; err != nil {
		return nil, NotFound("选手不存在")
	}
	eng := preaudit.NewEngine(p.Settings())
	res, err := eng.Analyze(u.ID, u.RankScreenshotURL, u.HistoryRankScreenshotURL)
	if err != nil && res == nil {
		return nil, err
	}
	now := time.Now().UTC()
	res.ComputedAt = now
	if err := p.s.DB.Save(res).Error; err != nil {
		return nil, ErrFromDB(err, "保存预审结果失败")
	}
	return res, nil
}

// ================================================================ 波 P129.7 自动预审

const (
	// preauditSweepInterval 是扫尾间隔：选手审核页的「未预审」徽章过去要
	// 管理员手动点跑批才消——钩子漏掉的（sidecar 重启窗口、老数据）由扫尾兜。
	preauditSweepInterval = 90 * time.Second
	// preauditSweepLimit 是单轮扫尾上限：正常积压只有几个，100 是防
	// 首次上线一次性涌进大量老数据时把 sidecar 打满。
	preauditSweepLimit = 100
)

// schedulePreaudit 把一个人的预审扔进后台跑。同一人已有在跑的轮次时直接吞掉：
// 资料页一次 PATCH 可能同时带排位图和历史图，两个键各调一次也只该跑一轮 OCR。
// 失败只记日志——结果留在「未预审」，下一轮扫尾会再捡起来。
// 锁和集合是包级的，不进 Service 结构体：测试里有按值拷 Service 的写法，
// 塞一把 sync.Mutex 进去就是一片 copylocks（跟 runner 单例同一个理由）。
var (
	preauditSchedMu      sync.Mutex
	preauditSchedRunning = map[string]struct{}{}
)

func (s *Service) schedulePreaudit(userID string) {
	preauditSchedMu.Lock()
	if _, ok := preauditSchedRunning[userID]; ok {
		preauditSchedMu.Unlock()
		return
	}
	preauditSchedRunning[userID] = struct{}{}
	preauditSchedMu.Unlock()
	go func() {
		defer func() {
			preauditSchedMu.Lock()
			delete(preauditSchedRunning, userID)
			preauditSchedMu.Unlock()
		}()
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[preaudit] 自动预审 panic user=%s: %v", userID, r)
			}
		}()
		if _, err := s.Preaudit().PreauditRecompute(userID); err != nil {
			log.Printf("[preaudit] 自动预审失败 user=%s: %v", userID, err)
			return
		}
		log.Printf("[preaudit] 自动预审完成 user=%s", userID)
	}()
}

// StartSweep 起扫尾循环：每 90 秒把「有截图但还没有预审结果」的人跑一轮。
// 循环里是同步 PreauditRun——一轮没跑完下一个 tick 自然落空，不会叠出
// 两个 goroutine 同时打 sidecar。main 起一次就够。
func (p *Preaudit) StartSweep() {
	go func() {
		t := time.NewTicker(preauditSweepInterval)
		defer t.Stop()
		for range t.C {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			rep, err := p.PreauditRun(ctx, PreauditRunInput{Limit: preauditSweepLimit})
			cancel()
			if err != nil {
				log.Printf("[preaudit] 扫尾失败：%v", err)
				continue
			}
			if rep.Scanned > 0 {
				log.Printf("[preaudit] 扫尾 %d/%d 成功", rep.Done, rep.Scanned)
			}
		}
	}()
}

// ================================================================ 判决

// RecordPreauditVerdict 落一条人工判决。审核员在队列点通过 / 驳回 / 需复审时调。
//
// 单独一张表而不是写 users.verify_note：判决要带着「当时机器怎么判的」
// 一起存，才能回答「阈值改了以后，同样的图还会不会判错」。
func (p *Preaudit) RecordPreauditVerdict(actor *model.User, userID, decision, note, ocrVerdict, source string) (*model.PreauditVerdict, error) {
	decision = strings.ToLower(strings.TrimSpace(decision))
	switch decision {
	case "", "approved", "rejected", "need_review":
		// 空串 = 只点了机器评判那一组（同意/错误），人判还没点。
	default:
		return nil, BadRequest("判决状态只支持 approved / rejected / need_review")
	}
	ocrVerdict = strings.ToLower(strings.TrimSpace(ocrVerdict))
	switch ocrVerdict {
	case "", "ok", "wrong":
	default:
		return nil, BadRequest("机器评判只支持 ok / wrong")
	}
	source = strings.ToLower(strings.TrimSpace(source))
	switch source {
	case "", "queue", "train":
	default:
		return nil, BadRequest("判决来源只支持 queue / train")
	}
	var u model.User
	if err := p.s.DB.First(&u, "id = ?", userID).Error; err != nil {
		return nil, NotFound("选手不存在")
	}
	var res model.PreauditResult
	conf, tier, ver := 0, "", ""
	if err := p.s.DB.Where("user_id = ?", userID).First(&res).Error; err == nil {
		conf, tier, ver = res.Confidence, string(res.Tier), res.EngineVersion
	}
	v := model.PreauditVerdict{
		ID: uuid.NewString(), UserID: u.ID, Reviewer: idOf(actor),
		Decision: decision, Note: strings.TrimSpace(note),
		OcrVerdict: ocrVerdict, Source: source,
		ConfidenceAt: conf, TierAt: tier, EngineVersion: ver,
		CreatedAt: time.Now().UTC(),
	}
	if err := p.s.DB.Create(&v).Error; err != nil {
		return nil, ErrFromDB(err, "保存判决失败")
	}
	return &v, nil
}

func idOf(u *model.User) string {
	if u == nil {
		return ""
	}
	return u.ID
}

// VerdictHistory 返回一个用户的全部判决。
func (p *Preaudit) VerdictHistory(userID string) ([]model.PreauditVerdict, error) {
	var vs []model.PreauditVerdict
	err := p.s.DB.Where("user_id = ?", userID).Order("created_at DESC").Find(&vs).Error
	return vs, err
}

// ================================================================ 密钥

// PreauditKeyView 是列表里的密钥（不含明文）。
type PreauditKeyView struct {
	model.PreauditKey
	Plaintext string `json:"plaintext,omitempty"` // 只有创建那一次回
}

// ListKeys 列出全部密钥（含已吊销）。
func (p *Preaudit) ListKeys() ([]PreauditKeyView, error) {
	var keys []model.PreauditKey
	if err := p.s.DB.Order("created_at DESC").Find(&keys).Error; err != nil {
		return nil, err
	}
	out := make([]PreauditKeyView, 0, len(keys))
	for _, k := range keys {
		out = append(out, PreauditKeyView{PreauditKey: k})
	}
	return out, nil
}

// CreateKey 生成一把密钥，明文只在这一次返回。
func (p *Preaudit) CreateKey(name string, scopes []string, actor *model.User) (*PreauditKeyView, error) {
	raw, err := randomToken()
	if err != nil {
		return nil, err
	}
	if len(scopes) == 0 {
		scopes = []string{"training:read"}
	}
	k := model.PreauditKey{
		ID: uuid.NewString(), Name: name,
		KeyHash: hashToken(raw), Prefix: raw[:8], Scopes: scopes,
		CreatedBy: idOf(actor), CreatedAt: time.Now().UTC(),
	}
	if err := p.s.DB.Create(&k).Error; err != nil {
		return nil, ErrFromDB(err, "创建密钥失败")
	}
	return &PreauditKeyView{PreauditKey: k, Plaintext: raw}, nil
}

// RevokeKey 吊销。
func (p *Preaudit) RevokeKey(id string) error {
	now := time.Now().UTC()
	r := p.s.DB.Model(&model.PreauditKey{}).Where("id = ?", id).Updates(map[string]any{"revoked_at": now})
	if r.Error != nil {
		return ErrFromDB(r.Error, "吊销失败")
	}
	if r.RowsAffected == 0 {
		return NotFound("密钥不存在")
	}
	return nil
}

// AuthorizeKey 校验密钥，返回 key 行。
func (p *Preaudit) AuthorizeKey(raw, scope string) (*model.PreauditKey, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, Unauthorized("缺少 X-Preaudit-Key 或 token 参数")
	}
	var k model.PreauditKey
	if err := p.s.DB.Where("key_hash = ?", hashToken(raw)).First(&k).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, Unauthorized("密钥无效")
		}
		return nil, err
	}
	if k.RevokedAt != nil && !k.RevokedAt.IsZero() {
		return nil, Unauthorized("密钥已吊销")
	}
	ok := false
	for _, s := range k.Scopes {
		if s == scope || s == "*" {
			ok = true
			break
		}
	}
	if !ok {
		return nil, Forbidden("密钥缺少 %s 权限", scope)
	}
	now := time.Now().UTC()
	p.s.DB.Model(&model.PreauditKey{}).Where("id = ?", k.ID).
		Updates(map[string]any{"last_used": now, "use_count": gorm.Expr("use_count + 1")})
	return &k, nil
}

func randomToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "pa_" + hex.EncodeToString(b), nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// ================================================================ 训练导出

// TrainingExportInput 是导出参数。
type TrainingExportInput struct {
	Since  time.Time
	Status string // 判决状态过滤，空 = 全部
	Limit  int
}

// TrainingPair 是训练集的一条：机器结论 + 人工判决。
type TrainingPair struct {
	UserID    string    `json:"userId"`
	Username  string    `json:"username"`
	Decision  string    `json:"decision"`
	Note      string    `json:"note"`
	VerdictAt time.Time `json:"verdictAt"`
	EngineVer string    `json:"engineVersion"`
	ConfAt    int       `json:"confidenceAt"`
	TierAt    string    `json:"tierAt"`
	// ---- 机器当前结论（重算后）----
	Confidence  int                 `json:"confidence"`
	Tier        string              `json:"tier"`
	Rules       []string            `json:"rules"`
	SoftSignals []string            `json:"softSignals"`
	DupKind     string              `json:"dupKind"`
	DupNCC      float64             `json:"dupNcc"`
	RankSlot    *model.PreauditSlot `json:"rankSlot"`
	HistSlot    *model.PreauditSlot `json:"histSlot"`
	// ---- 图片 URL（拉去自己算特征）----
	RankURL string `json:"rankScreenshotUrl"`
	HistURL string `json:"historyRankScreenshotUrl"`
}

// TrainingExport 导出判决对。密钥接口和后台按钮共用。
func (p *Preaudit) TrainingExport(in TrainingExportInput) ([]TrainingPair, error) {
	type row struct {
		UserID        string
		Username      string
		Decision      string
		Note          string
		CreatedAt     time.Time
		EngineVersion string
		ConfidenceAt  int
		TierAt        string
		Confidence    int
		Tier          string
		Rules         []string
		SoftSignals   []string
		DupKind       string
		DupNCC        float64
		RankSlot      []byte
		HistSlot      []byte
		RankURL       string
		HistURL       string
	}
	q := p.s.DB.Table("preaudit_verdicts AS pv").
		Select(`pv.user_id, pv.decision, pv.note, pv.created_at, pv.confidence_at, pv.tier_at,
			u.username, u.rank_screenshot_url, u.history_rank_screenshot_url,
			pr.engine_version, pr.confidence, pr.tier, pr.rules, pr.soft_signals,
			pr.dup_kind, pr.dup_ncc, pr.rank_slot, pr.hist_slot`).
		Joins("LEFT JOIN users u ON u.id = pv.user_id").
		Joins("LEFT JOIN preaudit_results pr ON pr.user_id = pv.user_id").
		Where("pv.created_at = (SELECT MAX(created_at) FROM preaudit_verdicts WHERE user_id = pv.user_id)")
	if !in.Since.IsZero() {
		q = q.Where("pv.created_at >= ?", in.Since)
	}
	if st := trimSpace(in.Status); st != "" {
		q = q.Where("pv.decision = ?", st)
	}
	q = q.Order("pv.created_at DESC")
	if in.Limit > 0 {
		q = q.Limit(in.Limit)
	}
	var rows []row
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]TrainingPair, 0, len(rows))
	for _, x := range rows {
		tp := TrainingPair{
			UserID: x.UserID, Username: x.Username, Decision: x.Decision, Note: x.Note,
			VerdictAt: x.CreatedAt, EngineVer: x.EngineVersion, ConfAt: x.ConfidenceAt, TierAt: x.TierAt,
			Confidence: x.Confidence, Tier: x.Tier, DupKind: x.DupKind, DupNCC: x.DupNCC,
			RankURL: x.RankURL, HistURL: x.HistURL,
		}
		tp.Rules = orEmpty(x.Rules)
		tp.SoftSignals = orEmpty(x.SoftSignals)
		tp.RankSlot = decodeSlot(x.RankSlot)
		tp.HistSlot = decodeSlot(x.HistSlot)
		out = append(out, tp)
	}
	return out, nil
}

func decodeSlot(b []byte) *model.PreauditSlot {
	if len(b) == 0 {
		return nil
	}
	var s model.PreauditSlot
	if err := json.Unmarshal(b, &s); err != nil {
		return nil
	}
	return &s
}

func orEmpty(a []string) []string {
	if a == nil {
		return []string{}
	}
	return a
}

func trimSpace(s string) string { return strings.TrimSpace(s) }

// ================================================================ 规则文档

// RuleDoc 是一份规则说明，给后台展示「这条规则哪来的」。
type RuleDoc struct {
	Key      string `json:"key"`
	Text     string `json:"text"`
	Evidence string `json:"evidence"`
	Tier     string `json:"tier"` // hard | soft
}

// Rules 返回规则清单。
func (p *Preaudit) Rules() []RuleDoc {
	return []RuleDoc{
		{"两槽同一张图", "pHash 距离 <= 4 且 NCC >= 0.93 判定同图，强制 manual 档、置信度上限 50", "已审 12 例同图：驳回 7 / 通过 5。压档对，当驳回理由不对", "hard"},
		{"rank槽模式非排位", "rank 槽读出了赛季但模式不在排位家族（破译天机 / 诸神烙印 等）", "FL_Cat / Aurora / rapeterwu 三例 3/3 驳回", "hard"},
		{"两槽都非排位模式", "两槽都读出赛季且都非排位", "4 例命中，零误伤", "hard"},
		{"两槽都是生涯页", "rank 槽和 hist 槽都判成 career —— 勋章墙一张都没有", "24 例命中，已审 6 例 5 驳 1 过（唯一那过是 knox 两槽同图）。只认「两槽都是」不认「hist 是」：hist 是生涯页但 rank 是勋章墙的那批是槽放反了，39 例 5 驳 5 过，没区分力", "hard"},
		{"两槽都判不出型", "两槽 tiebreak 都走到兜底 empty", "empty 不是空图，是「86 行字读出来了但既无赛季行也无计数器也无硬词」。13 例命中已审 8 例 2 驳 6 过 —— 压 manual 只多花 withy 一个 fast 档的人看一眼", "hard"},
		{"只有单槽", "缺 rank 或缺 hist", "Extreme（只有一张历史徽章页面）驳回", "hard"},
		{"单槽低信息", "只有一槽且 OCR 行数 < 12", "Yugui 2 行驳回 vs cxk 26 行通过", "hard"},
		{"第三方 app", "槽判型 third-party（战绩 / 数据库 / 开箱 等词）", "En0ugh「第二张是其他 app 中的，非游戏画面」", "hard"},
		{"两槽赛季不一致", "两槽都读出 >= 17 的赛季号且不同，扣 10 分落 look", "ikun2542 30/31、271 31/30、GGbonddd 30/29 驳回；勋章墙滚动位置不同会读出不同赛季号，噪声大，不置顶 manual", "soft"},
		{"rank槽无赛季行", "扣 8 分", "47 例命中", "soft"},
		{"双槽可互换", "rank 是勋章墙、hist 是生涯页，扣 4 分", "5 例抽样 5 通过 —— 双槽互换可修复，不该驳回", "soft"},
		{"五路投票分歧", "五路各投一个判型，出现两种以上扣 30 分。数的是票不是分数 —— header 取 0/3/6、nav 取 0/1，量纲不同，比大小永远不等", "77 人交叉表里只有分歧有判别力，旗标没有。第一版比分数值，477 人 249 个被判分歧，auto 档从 247 塌到 1", "conf"},
		{"OCR 行数少", "行数 < 12 扣 14", "小图 + 少行是低信号图", "conf"},
		{"图太小", "短边 < 400 扣 10", "778x325 这类卡片截图", "conf"},
		{"赛季偏老", "rank 槽赛季不在 30/31 扣 20", "当前赛季 31、期望上赛季 30", "conf"},
	}
}

var _ = sort.Strings
var _ = fmt.Sprintf
var _ = context.Background

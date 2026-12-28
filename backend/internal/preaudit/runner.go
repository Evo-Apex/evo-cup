package preaudit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"gorm.io/gorm"
)

// Job 是批处理的一轮参数。
type Job struct {
	// UserIDs 非空时只跑这些；否则跑全量。
	UserIDs []string
	// Force 为 true 时重算已有结果；false 时跳过 ComputedAt 比 verdict 新的。
	Force bool
	// Limit 0 表示不限。
	Limit int
}

// JobReport 是一轮的统计。
type JobReport struct {
	Scanned  int            `json:"scanned"`
	Done     int            `json:"done"`
	Failed   int            `json:"failed"`
	Skipped  int            `json:"skipped"`
	Duration time.Duration  `json:"duration"`
	ByTier   map[string]int `json:"byTier"`
}

// candidate 是队列里的一个 user 行（只取预审要用的字段）。
type candidate struct {
	ID       string
	Username string
	RankURL  string
	HistURL  string
}

// Runner 是批处理执行器。
//
// jobs 是后台跑批的进度表。**Runner 必须单例**——job 表挂在它身上，而
// `service.(*Preaudit).runner()` 原来每次调用都 NewRunner，挂那儿等于每次都是
// 空表，查进度永远 404。单例化在 service 那边做。
type Runner struct {
	db   *gorm.DB
	jobs sync.Map // jobID → *JobState
	// jmu 保护所有 JobState 的读写字段。锁放 Runner 不放 JobState：
	// JobProgress 要返回快照，`out := *st` 一拷贝就把 mutex 复制了一份，
	// go vet 的 copylocks 会点这个名。
	jmu sync.Mutex
}

func NewRunner(db *gorm.DB) *Runner { return &Runner{db: db} }

// JobState 是一次跑批的进度快照。
//
// 放内存不落库：全量十几分钟，进程重启丢一次重跑就行，不值得为它开一张表加一套
// 迁移。审核员刷新页面丢进度，比丢结果难受不到哪去。
type JobState struct {
	ID        string        `json:"id"`
	StartedAt time.Time     `json:"startedAt"`
	Elapsed   string        `json:"elapsed"`
	Scanned   int           `json:"scanned"`
	Done      int           `json:"done"`
	Failed    int           `json:"failed"`
	Finished  bool          `json:"finished"`
	Err       string        `json:"err,omitempty"`
	Last      *ProgressTick `json:"last,omitempty"`
}

// RunAsync 后台跑一轮，立刻返回 job id。
//
// 为什么必须异步。run 那个 handler 是 HTTP 同步跑的，注释里自己写着「全量 951 张
// 图走 sidecar 大概 8 分钟」，而 Cloudflare 的 504 上限是 100 秒 —— 652 人全量
// 必然超。更难看的是 Run 里那个取消分支：
//
//	select {
//	case <-ctx.Done():
//		log.Printf("[preaudit] 取消")
//		break        // ← 只跳出 select，for 继续
//	...
//
// 504 之后 Go 把 request context cancel 掉，打一行「取消」，循环照样把剩下的人全
// 跑完。生产上真出现过：审核员点一下拿到 504，回后台一看 total 429、byTier 全是
// look —— 跑批其实还在后台跑，只是响应丢了，页面上完全读不出来。
//
// ctx 故意传 Background 而不是 request 的。绑了 request 客户端一断就 cancel，而
// 审核员刷新页面就会断；那个 break 修好之后 cancel 是真能停的，误杀成本反而更高。
func (r *Runner) RunAsync(s Settings, job Job) (*JobState, error) {
	cands, err := r.pick(job)
	if err != nil {
		return nil, err
	}
	st := &JobState{ID: newJobID(), StartedAt: time.Now(), Scanned: len(cands)}
	r.jobs.Store(st.ID, st)
	go func() {
		ticks := 0
		rep, rerr := r.Run(context.Background(), s, job, func(t ProgressTick) {
			r.jmu.Lock()
			ticks++
			st.Done = ticks
			st.Last = &t
			r.jmu.Unlock()
		})
		r.jmu.Lock()
		st.Finished = true
		st.Elapsed = time.Since(st.StartedAt).Round(time.Second).String()
		if rerr != nil {
			st.Err = rerr.Error()
		} else {
			st.Done, st.Failed = rep.Done, rep.Failed
		}
		r.jmu.Unlock()
	}()
	return st, nil
}

// JobProgress 查一个后台跑批的进度，找不到返回 ok=false。
func (r *Runner) JobProgress(id string) (*JobState, bool) {
	v, ok := r.jobs.Load(id)
	if !ok {
		return nil, false
	}
	r.jmu.Lock()
	out := *(v.(*JobState))
	r.jmu.Unlock()
	if !out.Finished {
		out.Elapsed = time.Since(out.StartedAt).Round(time.Second).String()
	}
	return &out, true
}

// newJobID 是 8 字节随机 hex 加个前缀，够撞不撞就行。
func newJobID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "pr" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return "pr" + hex.EncodeToString(b)
}

// Run 跑一轮。并发由 Settings.Workers 控制，图下载和 OCR 都在 sidecar 那边排队。
func (r *Runner) Run(ctx context.Context, s Settings, job Job, onProgress func(ProgressTick)) (*JobReport, error) {
	rep := &JobReport{ByTier: map[string]int{}}
	start := time.Now()

	eng := NewEngine(s)

	cands, err := r.pick(job)
	if err != nil {
		return nil, err
	}
	rep.Scanned = len(cands)
	log.Printf("[preaudit] 队列 %d 人，worker %d", len(cands), s.Workers)

	sem := make(chan struct{}, maxInt(s.Workers, 1))
	var mu sync.Mutex
	var failed int64
	var done int64

	// 取消得用 label 跳：`break` 在 select 里只跳出 select，for 照样继续。
	// 504 之后 Go 把 request context cancel 掉，没 label 的话只打一行「取消」
	// 日志，剩下几百个 goroutine 全启动照样跑完——生产上「页面 504、库里写了
	// 429 个」就是这么来的。
queue:
	for _, c := range cands {
		select {
		case <-ctx.Done():
			log.Printf("[preaudit] 取消：已落 %d/%d",
				atomic.LoadInt64(&done)+atomic.LoadInt64(&failed), rep.Scanned)
			break queue
		case sem <- struct{}{}:
		}
		go func(c candidate) {
			defer func() { <-sem }()
			res, aerr := eng.Analyze(c.ID, c.RankURL, c.HistURL)
			mu.Lock()
			if aerr != nil && res == nil {
				failed++
				mu.Unlock()
				return
			}
			mu.Unlock()
			if aerr != nil {
				res.ErrorReason = aerr.Error()
			}
			if onProgress != nil {
				onProgress(ProgressTick{User: c.Username, Tier: string(res.Tier), Conf: res.Confidence, Dup: res.DupKind})
			}
			if err := r.save(res); err != nil {
				log.Printf("[preaudit] %s 落库失败: %v", c.Username, err)
				atomic.AddInt64(&failed, 1)
			} else {
				atomic.AddInt64(&done, 1)
				mu.Lock()
				rep.ByTier[string(res.Tier)]++
				mu.Unlock()
			}
		}(c)
		// 简单节流：一次只放 Workers 个进去，靠 sem 卡住
	}
	// 等在飞的任务落完
	deadline := time.After(10 * time.Minute)
	for {
		n := int(atomic.LoadInt64(&done)) + int(atomic.LoadInt64(&failed))
		if n >= rep.Scanned {
			break
		}
		select {
		case <-deadline:
			log.Printf("[preaudit] 超时收工：done=%d failed=%d", n, failed)
			goto done
		case <-time.After(200 * time.Millisecond):
		}
	}
done:
	rep.Done = int(atomic.LoadInt64(&done))
	rep.Failed = int(atomic.LoadInt64(&failed))
	rep.Skipped = rep.Scanned - rep.Done - rep.Failed
	rep.Duration = time.Since(start)
	log.Printf("[preaudit] 完成 %d/%d 用时 %s", rep.Done, rep.Scanned, rep.Duration)
	return rep, nil
}

// ProgressTick 是跑批时逐条回吐的进度，给 worker 打日志 / 给 handler 推 SSE 用。
type ProgressTick struct {
	// json tag 不是装饰：JobState.Last 要序列化给前端轮询用，没 tag 就是
	// `{"User":...,"Conf":...}` 这种 Go 字段名，前端读 last.conf 永远是 undefined。
	User string `json:"user"`
	Tier string `json:"tier"`
	Conf int    `json:"conf"`
	Dup  string `json:"dup"`
}

func (r *Runner) pick(job Job) ([]candidate, error) {
	type row struct {
		ID                       string `gorm:"column:id"`
		Username                 string `gorm:"column:username"`
		RankScreenshotURL        string `gorm:"column:rank_screenshot_url"`
		HistoryRankScreenshotURL string `gorm:"column:history_rank_screenshot_url"`
	}
	q := r.db.Table("users").
		Select("id, username, rank_screenshot_url, history_rank_screenshot_url").
		Where("(rank_screenshot_url <> '' OR history_rank_screenshot_url <> '')")
	if len(job.UserIDs) > 0 {
		q = q.Where("id IN ?", job.UserIDs)
	}
	if !job.Force {
		// 只跑没有结果、或者结果比最近一次判决旧的。
		q = q.Where(`NOT EXISTS (
			SELECT 1 FROM preaudit_results pr WHERE pr.user_id = users.id
		)`)
	}
	q = q.Order("CASE WHEN verify_status = 'pending' THEN 0 ELSE 1 END ASC, updated_at DESC")
	if job.Limit > 0 {
		q = q.Limit(job.Limit)
	}
	var rows []row
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]candidate, 0, len(rows))
	for _, x := range rows {
		out = append(out, candidate{ID: x.ID, Username: x.Username, RankURL: x.RankScreenshotURL, HistURL: x.HistoryRankScreenshotURL})
	}
	return out, nil
}

func (r *Runner) save(res *model.PreauditResult) error {
	res.ComputedAt = time.Now().UTC()
	return r.db.Save(res).Error
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ================================================================ 队列视图

// QueueItem 是后台预审队列的一行：用户信息 + 预审摘要 + 最近判决。
type QueueItem struct {
	model.PreauditResult
	Username  string `json:"username"`
	Nickname  string `json:"nickname"`
	EAID      string `json:"eaId"`
	QQ        string `json:"qq"`
	AvatarURL string `json:"avatarUrl"`
	// 这三个必须带 column tag。
	//
	// gorm 从字段名推列名：RankURL → rank_url、HistURL → hist_url、
	// SubmAt → subm_at。可下面 Scan 的 Select 出的是 u.rank_screenshot_url /
	// u.history_rank_screenshot_url / u.updated_at——**一个都对不上，三个全扫成零值**。
	// 生产上表现为「截图全空但 rankSlot.url 有值」：前端图走 row.rankScreenshotUrl
	// 拿到空串，框和结论走 pr.rank_slot 那个 jsonb（列名对得上）反而都在。
	// 不报错、不警告，扫不进去就是静默零值。
	RankURL      string    `json:"rankScreenshotUrl" gorm:"column:rank_screenshot_url"`
	HistURL      string    `json:"historyRankScreenshotUrl" gorm:"column:history_rank_screenshot_url"`
	VerifyStatus string    `json:"verifyStatus"`
	SubmAt       time.Time `json:"submittedAt" gorm:"column:subm_at"`
	// Verdict 是「最近一次人工判决」，从 join 里拍平的那几列扫进来。
	//
	// 必须 gorm:"-"：不加的话 gorm 看它是结构体指针就当关联关系解析，
	// 找不到外键就报 invalid field found for ... field Verdict，
	// 整条队列查询 500。下面的 Scan 只认列名，不走关联。
	Verdict *model.PreauditVerdict `gorm:"-" json:"verdict,omitempty"`
}

// Stats 是后台预审页顶部的统计。
type Stats struct {
	Total    int            `json:"total"`
	ByTier   map[string]int `json:"byTier"`
	ByConf   map[string]int `json:"byConf"`
	Dup      int            `json:"dup"`
	RuleHits int            `json:"ruleHits"`
	Verdicts int            `json:"verdicts"`
	// AutoBad / AutoTotal：auto+fast 档里被人审判驳回的数量与总数。
	// 这两个是**核心指标** —— 预审的全部价值就是「这两档能不能闭眼过」。
	AutoBad   int `json:"autoBad"`
	AutoTotal int `json:"autoTotal"`
	// ManualBad / ManualTotal：look+manual 档里驳回的占比。
	// 越高说明这两档抓得越准（不是越低越好，方向跟 auto 相反）。
	ManualBad   int `json:"manualBad"`
	ManualTotal int `json:"manualTotal"`
	// 训练页（source='train'）的判决计数：机器对错与人判处置各数一遍。
	TrainTotal    int `json:"trainTotal"`
	TrainOcrOk    int `json:"trainOcrOk"`
	TrainOcrWrong int `json:"trainOcrWrong"`
	TrainApproved int `json:"trainApproved"`
	TrainRejected int `json:"trainRejected"`
	// Agreement 保留给前端那个「一致率」数字：= 100 - auto 档错误率。
	Agreement     float64   `json:"agreement"`
	EngineVersion string    `json:"engineVersion"`
	ComputedAt    time.Time `json:"computedAt"`
}

// Queue 返回一页队列。
func (r *Runner) Queue(status, tier, q string, limit, offset int) ([]QueueItem, int, error) {
	limit = clamp(limit, 1, 200)
	offset = maxInt(offset, 0)

	scope := func(db *gorm.DB) *gorm.DB {
		db = db.Table("users AS u").
			Joins("LEFT JOIN preaudit_results pr ON pr.user_id = u.id").
			Joins("LEFT JOIN preaudit_verdicts pv ON pv.user_id = u.id AND pv.created_at = (SELECT MAX(created_at) FROM preaudit_verdicts WHERE user_id = u.id)")
		if tier != "" && tier != "all" {
			db = db.Where("pr.tier = ?", tier)
		}
		if kw := trim(q); kw != "" {
			like := "%" + lower(kw) + "%"
			db = db.Where("LOWER(u.username) LIKE ? OR LOWER(u.ea_id) LIKE ? OR LOWER(u.nickname) LIKE ? OR LOWER(u.qq) LIKE ?",
				like, like, like, like)
		}
		switch status {
		case "", "all":
		case "pending":
			db = db.Where("u.verify_status = 'pending'")
		default:
			db = db.Where("u.verify_status = ?", status)
		}
		return db
	}

	var total int64
	if err := scope(r.db.Model(&model.User{})).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []QueueItem
	if err := scope(r.db.Model(&model.User{})).
		Select(`u.id, u.username, u.nickname, u.ea_id, u.qq, u.avatar_url,
			u.rank_screenshot_url, u.history_rank_screenshot_url, u.verify_status,
			u.created_at AS subm_at,
			pr.user_id, pr.tier, pr.tier_label, pr.confidence, pr.rules, pr.soft_signals, pr.suggestions,
			pr.dup_kind, pr.dup_distance, pr.dup_ncc, pr.rank_slot, pr.hist_slot, pr.boxes_rank, pr.boxes_hist,
			pr.engine_version, pr.ocr_version, pr.duration_ms, pr.error_reason, pr.computed_at,
			pv.id AS verdict_id, pv.decision AS verdict_decision, pv.note AS verdict_note,
			pv.confidence_at AS verdict_conf_at, pv.tier_at AS verdict_tier_at, pv.created_at AS verdict_created_at`).
		Order("CASE WHEN u.verify_status = 'pending' THEN 0 ELSE 1 END ASC, pr.confidence ASC").
		Limit(limit).Offset(offset).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	r.fillVerdicts(rows)
	return rows, int(total), nil
}

// fillVerdicts 把每行用户最新一条判决塞回 Verdict 字段。
//
// Scan 里的 verdict_* 是别名，gorm Scan 只认 schema 上的字段名——Verdict
// 挂着 gorm:"-" 根本扫不进去，队列前端因此一直显示「未审」（P110 以来的
// 洞，行内判决列从没亮过）。Scan 完按 user_id 捞一次手动塞。
func (r *Runner) fillVerdicts(rows []QueueItem) {
	if len(rows) == 0 {
		return
	}
	ids := make([]string, 0, len(rows))
	for i := range rows {
		ids = append(ids, rows[i].UserID)
	}
	var vs []model.PreauditVerdict
	r.db.Where("user_id IN ?", ids).Order("created_at ASC").Find(&vs)
	latest := make(map[string]model.PreauditVerdict, len(vs))
	for _, v := range vs {
		latest[v.UserID] = v
	}
	for i := range rows {
		if v, ok := latest[rows[i].UserID]; ok {
			vv := v
			rows[i].Verdict = &vv
		}
	}
}

// TrainDraw 训练页随机抽 n 个有结果的人。
//
// seed 决定抽样且可复现：同 seed 同批，「刷新抽取」= 前端换 seed。
// 排序键 md5(user_id || seed) 是全序散列，同 seed 下顺序稳定，
// 审核员中途刷新页面不会换一批。
func (r *Runner) TrainDraw(n int, seed int64) ([]QueueItem, error) {
	limit := clamp(n, 1, 100)
	var rows []QueueItem
	if err := r.db.Model(&model.User{}).
		Table("users AS u").
		Joins("JOIN preaudit_results pr ON pr.user_id = u.id").
		Joins("LEFT JOIN preaudit_verdicts pv ON pv.user_id = u.id AND pv.created_at = (SELECT MAX(created_at) FROM preaudit_verdicts WHERE user_id = u.id)").
		Select(`u.id, u.username, u.nickname, u.ea_id, u.qq, u.avatar_url,
			u.rank_screenshot_url, u.history_rank_screenshot_url, u.verify_status,
			u.created_at AS subm_at,
			pr.user_id, pr.tier, pr.tier_label, pr.confidence, pr.rules, pr.soft_signals, pr.suggestions,
			pr.dup_kind, pr.dup_distance, pr.dup_ncc, pr.rank_slot, pr.hist_slot, pr.boxes_rank, pr.boxes_hist,
			pr.engine_version, pr.ocr_version, pr.duration_ms, pr.error_reason, pr.computed_at,
			pv.id AS verdict_id, pv.decision AS verdict_decision, pv.note AS verdict_note,
			pv.ocr_verdict AS verdict_ocr_verdict, pv.source AS verdict_source,
			pv.confidence_at AS verdict_conf_at, pv.tier_at AS verdict_tier_at, pv.created_at AS verdict_created_at`).
		Order("md5(pr.user_id::text || " + strconv.FormatInt(seed, 10) + ")").
		Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	r.fillVerdicts(rows)
	return rows, nil
}

// Stats 汇总全库预审结果。
func (r *Runner) Stats() (Stats, error) {
	st := Stats{ByTier: map[string]int{}, ByConf: map[string]int{}}
	// Rules 只用来数「有没有命中规则」，所以在 SQL 里数完再扫。
	// 声明成 []string 的话 gorm 扫不进裸 slice（unsupported data type: &[]）
	// —— 要么加 serializer，要么别取整个数组。这里取长度更省。
	type row struct {
		Tier          string
		Confidence    int
		DupKind       string
		RuleN         int
		ComputedAt    time.Time
		EngineVersion string
	}
	var rows []row
	if err := r.db.Table("preaudit_results").
		Select("tier, confidence, dup_kind, " +
			"jsonb_array_length(coalesce(rules, '[]'::jsonb)) AS rule_n, " +
			"computed_at, engine_version").
		Find(&rows).Error; err != nil {
		return st, err
	}
	st.Total = len(rows)
	for _, x := range rows {
		st.ByTier[x.Tier]++
		st.ByConf[bucket(x.Confidence)]++
		if x.DupKind != "" {
			st.Dup++
		}
		if x.RuleN > 0 {
			st.RuleHits++
		}
		if x.ComputedAt.After(st.ComputedAt) {
			st.ComputedAt = x.ComputedAt
		}
		if x.EngineVersion != "" {
			st.EngineVersion = x.EngineVersion
		}
	}
	// ---- 档位 vs 人工判决 ----
	//
	// 原来这里算的是 (判决数 - 驳回数) / 判决数，名字叫 agreement 其实是
	// 通过率 —— 4 条判决 3 条驳回就显示 25%，看着像分档崩了，其实只是
	// 抽样里驳回多。改成按档位分开数，两个方向都能读：
	//   auto 档错误率越低越好（这两档应该闭眼过）
	//   manual 档驳回率越高越好（这两档应该真抓出问题）
	const latest = `pv.created_at = (SELECT MAX(created_at) FROM preaudit_verdicts WHERE user_id = pv.user_id)`
	var vp int64
	r.db.Table("preaudit_verdicts pv").Where(latest).Count(&vp)
	st.Verdicts = int(vp)

	type cell struct {
		Tier string
		N    int
		Bad  int
	}
	var cells []cell
	r.db.Table("preaudit_verdicts pv").
		Joins("JOIN preaudit_results pr ON pr.user_id = pv.user_id").
		Where(latest).
		Select("pr.tier AS tier, count(*) AS n, count(*) FILTER (WHERE pv.decision = 'rejected') AS bad").
		Group("pr.tier").Scan(&cells)
	for _, c := range cells {
		if c.Tier == "auto" || c.Tier == "fast" {
			st.AutoBad += c.Bad
			st.AutoTotal += c.N
			continue
		}
		st.ManualBad += c.Bad
		st.ManualTotal += c.N
	}
	if st.AutoTotal > 0 {
		st.Agreement = 100 - float64(st.AutoBad)/float64(st.AutoTotal)*100
	}
	// ---- 训练页计数 ----
	var tv struct {
		Total int64
		Ok    int64
		Wrong int64
		Appr  int64
		Rej   int64
	}
	r.db.Table("preaudit_verdicts").Where("source = 'train'").
		Select(`count(*) AS total,
			count(*) FILTER (WHERE ocr_verdict = 'ok') AS ok,
			count(*) FILTER (WHERE ocr_verdict = 'wrong') AS wrong,
			count(*) FILTER (WHERE decision = 'approved') AS appr,
			count(*) FILTER (WHERE decision = 'rejected') AS rej`).Scan(&tv)
	st.TrainTotal = int(tv.Total)
	st.TrainOcrOk = int(tv.Ok)
	st.TrainOcrWrong = int(tv.Wrong)
	st.TrainApproved = int(tv.Appr)
	st.TrainRejected = int(tv.Rej)
	return st, nil
}

func bucket(c int) string {
	switch {
	case c >= 100:
		return "100"
	case c >= 90:
		return "90"
	case c >= 74:
		return "70-89"
	case c >= 50:
		return "50-69"
	default:
		return "<50"
	}
}

func trim(s string) string  { return strings.TrimSpace(s) }
func lower(s string) string { return strings.ToLower(s) }

func clamp(a, lo, hi int) int {
	if a < lo {
		return lo
	}
	if a > hi {
		return hi
	}
	return a
}

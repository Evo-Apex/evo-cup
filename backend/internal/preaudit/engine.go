package preaudit

import (
	"fmt"
	"image"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
)

// Version 是引擎版本。规则一改就 bump，落进每条 result 里 ——
// 训练对要能回答「这批判决是哪个版本的规则跑出来的」。
//
// v2.7：review-lab 四轮 109 张反标回灌——app 赛季徽章墙不算第三方、
// career-noseason 进缺勋章硬规则。
const Version = "v2.7"

// ================================================================ 设置

// Settings 是可调阈值。全部落在后台「预审」页，存 model.Setting 的 KV 里。
type Settings struct {
	// ---- 分流阈值 ----
	AutoMin int `json:"autoMin"` // 置信度 >= 此值 → auto（可直接通过）
	FastMin int `json:"fastMin"` // >= fastMin → fast（略缩图扫）

	// ---- 同图判定 ----
	DupHamMax  int     `json:"dupHamMax"`  // pHash 距离 <= 此值才算候选
	DupNCCMin  float64 `json:"dupNccMin"`  // 且 NCC >= 此值才算同图
	DupIronNCC float64 `json:"dupIronNcc"` // NCC >= 此值标「铁同图」
	DupCapConf int     `json:"dupCapConf"` // 同图时置信度上限（防止 100% 可直接通过）

	// ---- 赛季 ----
	SeasonCur      int      `json:"seasonCur"`      // 当前赛季
	SeasonLast     int      `json:"seasonLast"`     // 期望的排位数据赛季
	SeasonMinValid int      `json:"seasonMinValid"` // 小于此值当 OCR 噪声
	RankedFamily   []string `json:"rankedFamily"`   // 排位模式家族词
	NonRankedModes []string `json:"nonRankedModes"` // 已知非排位模式

	// ---- 词表 ----
	NavTokens    []string `json:"navTokens"`    // 勋章墙侧边导航
	CareerTokens []string `json:"careerTokens"` // 生涯页硬统计
	CAREER_HARD  []string `json:"careerHard"`   // 生涯页硬词（投票用）
	TPTokens     []string `json:"tpTokens"`     // 第三方 app
	Headers      []string `json:"headers"`      // 排位表头
	CounterRe    string   `json:"counterRe"`    // N/N 计数器正则

	// ---- 扣分 ----
	PenSplit     int `json:"penSplit"`     // 五路投票分歧
	PenFewLines  int `json:"penFewLines"`  // OCR 行数少
	PenTiny      int `json:"penTiny"`      // 图太小
	PenSoloVote  int `json:"penSoloVote"`  // 只有一路投票
	PenSeasonOld int `json:"penSeasonOld"` // 赛季过老
	PenModeOdd   int `json:"penModeOdd"`   // 模式非排位
	PenNoSeason  int `json:"penNoSeason"`  // 赛季行没读出来
	PenDup       int `json:"penDup"`       // 两槽同图
	PenSeasonMis int `json:"penSeasonMis"` // 两槽赛季不一致
	PenNoSeasonR int `json:"penNoSeasonR"` // rank 槽无赛季行
	PenSwap      int `json:"penSwap"`      // 双槽可互换

	// ---- 门槛 ----
	FewLines  int `json:"fewLines"`  // 行数少于此值算信息不足
	TinySide  int `json:"tinySide"`  // 短边小于此值算小图
	BadgeNavN int `json:"badgeNavN"` // 导航词命中数 >= 此值算勋章墙

	// ---- 运行 ----
	OCRBase    string `json:"ocrBase"`
	UploadDir  string `json:"uploadDir"`
	OCRTimeout int    `json:"ocrTimeout"` // 秒
	Workers    int    `json:"workers"`
}

// defaultSettings 的值全部来自 77 人三轮反标的实测结果，不是拍的。
func defaultSettings() Settings {
	return Settings{
		AutoMin: 88, FastMin: 74,

		DupHamMax: 4, DupNCCMin: 0.93, DupIronNCC: 0.99, DupCapConf: 50,

		SeasonCur: 31, SeasonLast: 30, SeasonMinValid: 17,
		RankedFamily:   []string{"排位", "排位赛", "积分赛", "積分賽", "横分赛", "分赛", "RANKED", "Ranked", "ranked"},
		NonRankedModes: []string{"破译天机", "诸神烙印", "破天機"},

		NavTokens: []string{"皮肤", "旗帜", "表情菜单", "追踪器", "开场台词", "边框", "姿势",
			"动画", "近战攻击", "个人资料", "击杀台词", "徽章", "希尔"},
		// ---- 生涯页判型的两张表 ----
		//
		// tiebreak 里 hasCareer = hard>0 && prog>=1，两个条件都要成立。
		//
		// 原来 prog 只有 3 个词（数据 / 账户进度 / 帳戶進度），代价是 305 那张
		// 图：图里明摆着「阵亡 167」（CAREER_HARD 本来就认）、「赛季伤害
		// 113,559」「击杀/阵亡比 1.43」，可那 3 个 prog 词一个都没出现 —— AND
		// 直接挂掉，92 个 71-83 行的生涯页大页全被 tiebreak 第 5 条
		// （sh.Season>0）兜到 crop-guess。而 crop-guess 的字面意思是「裁切了只能
		// 猜」，这 92 张的 ratio 中位数是 1.67，跟裁切半点关系没有。
		//
		// 第二件事：token 要单字，别写复合词。图里的 label 是**两行**的 ——
		//
		//	赛季
		//	比赛
		//	152
		//
		// OCR 分三行读出来，所以 `赛季比赛` `赛季伤害` `赛季击杀` 这种复合写法
		// 永远撞不上。countTokens 是子串匹配、一行只记一次，单 token 才对。
		//
		// 第三件事：OCR 噪声变体。`悵號等级` `膀利` `大逃毅` `統計敷據` 不是用户
		// 改了 UI，是 RapidOCR 在低分辨率小字上的错字 —— 同一张图里「账号等级」
		// 能出 6 种写法。这些是标注 219 个判型失败槽一条条读出来的，不是猜的。
		CareerTokens: []string{
			"数据", "數據", "统计数据", "統計敷據",
			"比赛", "勝利", "膀利", "膦利",
			"前5名", "大逃杀", "大逃殺", "大逃毅",
		},
		CAREER_HARD: []string{
			"账号等级", "帳戶等級", "号等级", "號等级", "悵號等级", "号號等级", "帳号等级",
			"账号进度", "帳號進度", "号進度", "號進度", "悵號進度", "号號進度",
			"经验值", "經驗值",
			"阵亡", "陣亡",
			"总生涯等级", "总生涯等級",
		},
		TPTokens:     []string{"战绩", "数据库", "开箱", "排位地图", "WIKI", "社区"},
		Headers:      []string{"排位", "積分賽", "积分赛", "RANKED", "Ranked", "ranked"},
		CounterRe:    `(\d{1,2})\s*/\s*(\d{1,2})`,

		PenSplit: 30, PenFewLines: 14, PenTiny: 10, PenSoloVote: 8,
		PenSeasonOld: 20, PenModeOdd: 16, PenNoSeason: 18,
		PenDup: 6, PenSeasonMis: 10, PenNoSeasonR: 8, PenSwap: 4,

		FewLines: 12, TinySide: 400, BadgeNavN: 8,

		// env 兜底顺序：KV 里的 preaudit.ocrBase > 环境变量 > 内置默认。
		// 后台改过就在 KV 里，没改过就走部署时的 env，都不给才用容器名。
		OCRBase:    envOr("PREAUDIT_OCR", "http://ocr-sidecar:8000"),
		UploadDir:  envOr("PREAUDIT_UPLOAD_DIR", envOr("UPLOAD_DIR", "uploads")),
		OCRTimeout: 60, Workers: 3,
	}
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

// LoadSettings 把 KV 里的设置盖到默认值上。缺哪个键就用默认值，
// 所以加新字段不需要迁移。
func LoadSettings(get func(key string) (string, bool)) Settings {
	s := defaultSettings()
	str := func(k string, dst *string) {
		if v, ok := get("preaudit." + k); ok && strings.TrimSpace(v) != "" {
			*dst = strings.TrimSpace(v)
		}
	}
	num := func(k string, dst *int) {
		if v, ok := get("preaudit." + k); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				*dst = n
			}
		}
	}
	f2 := func(k string, dst *float64) {
		if v, ok := get("preaudit." + k); ok {
			if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				*dst = f
			}
		}
	}
	list := func(k string, dst *[]string) {
		if v, ok := get("preaudit." + k); ok && strings.TrimSpace(v) != "" {
			parts := strings.Split(v, ",")
			out := make([]string, 0, len(parts))
			for _, p := range parts {
				if t := strings.TrimSpace(p); t != "" {
					out = append(out, t)
				}
			}
			if len(out) > 0 {
				*dst = out
			}
		}
	}
	str("ocrBase", &s.OCRBase)
	str("uploadDir", &s.UploadDir)
	str("counterRe", &s.CounterRe)
	num("autoMin", &s.AutoMin)
	num("fastMin", &s.FastMin)
	num("dupHamMax", &s.DupHamMax)
	f2("dupIronNcc", &s.DupIronNCC)
	num("dupCapConf", &s.DupCapConf)
	f2("dupIronNcc", &s.DupIronNCC)
	f2("dupNccMin", &s.DupNCCMin)
	num("seasonCur", &s.SeasonCur)
	num("seasonLast", &s.SeasonLast)
	num("seasonMinValid", &s.SeasonMinValid)
	list("rankedFamily", &s.RankedFamily)
	list("navTokens", &s.NavTokens)
	list("careerTokens", &s.CareerTokens)
	list("careerHard", &s.CAREER_HARD)
	list("tpTokens", &s.TPTokens)
	list("headers", &s.Headers)
	num("penSplit", &s.PenSplit)
	num("penFewLines", &s.PenFewLines)
	num("penTiny", &s.PenTiny)
	num("penSoloVote", &s.PenSoloVote)
	num("penSeasonOld", &s.PenSeasonOld)
	num("penModeOdd", &s.PenModeOdd)
	num("penNoSeason", &s.PenNoSeason)
	num("penDup", &s.PenDup)
	num("penSeasonMis", &s.PenSeasonMis)
	num("penNoSeasonR", &s.PenNoSeasonR)
	num("penSwap", &s.PenSwap)
	num("fewLines", &s.FewLines)
	num("tinySide", &s.TinySide)
	num("badgeNavN", &s.BadgeNavN)
	num("ocrTimeout", &s.OCRTimeout)
	num("workers", &s.Workers)
	return s
}

// =================================================================== 赛季

var seasonRe = regexp.MustCompile(`(?:第?\s*(\d{1,2})\s*赛季|赛季\s*(\d{1,2})\s*)[：:\s]*(\S{1,8})`)

// seasonScan 从一行行文字里找赛季行。
//
// 两个方向都要吃：游戏内是「第30赛季：排位」，但 OCR 经常读成
// 「赛季30:分赛」（数字在前还是后不稳定）。只认前一个方向时
// HoseaYoung 的「赛季30:分赛」整行匹配不上，被当成「没有赛季行」，
// 再被当成「有赛季但模式非排位」—— 三个通过的被误判就是这里来的。
type seasonHit struct {
	Season int
	Mode   string
	Family string
}

func seasonScan(lines []string, s Settings) *seasonHit {
	for _, t := range lines {
		m := seasonRe.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		a := 0
		if m[1] != "" {
			a, _ = strconv.Atoi(m[1])
		} else if m[2] != "" {
			a, _ = strconv.Atoi(m[2])
		}
		if a < 1 || a > 40 {
			continue
		}
		mode := m[3]
		fam := matchFamily(mode, s.RankedFamily)
		if fam == "" {
			// 模式词可能落在同一行的别处（「大逃杀 第30赛季：排位 生涯」）。
			fam = matchFamily(t, s.RankedFamily)
		}
		return &seasonHit{Season: a, Mode: mode, Family: fam}
	}
	return nil
}

func matchFamily(s string, fam []string) string {
	for _, f := range fam {
		if f != "" && strings.Contains(s, f) {
			return f
		}
	}
	return ""
}

var counterReCache = map[string]*regexp.Regexp{}

func counterRe(pat string) *regexp.Regexp {
	if r, ok := counterReCache[pat]; ok {
		return r
	}
	r, err := regexp.Compile(pat)
	if err != nil {
		r = regexp.MustCompile(`(\d{1,2})\s*/\s*(\d{1,2})`)
	}
	counterReCache[pat] = r
	return r
}

// =================================================================== 判型

// voteSlot 是一个槽的五路投票。
//
// 权重不是均分的：header + counter 各 3 票（这两个是排位数据的直接证据，
// 最可靠），nav / career-hard / tp 各 1 票。77 人反标时试过错权 2:2:1，
// 分歧率变高但准确率没变，就留在 3:3:1:1:1。
type voteSlot struct {
	Header int `json:"header"`
	Nav    int `json:"nav"`
	Career int `json:"career"`
	TP     int `json:"tp"`
	Color  int `json:"color"`
	Kind   string
	Split  bool
	// Ballots 是每一路投的判型：key 是路名，value 是 kind。
	// 这是 split / solo 的唯一依据，跟 review-lab 的 voter.py 一一对应。
	Ballots map[string]string `json:"-"`
}

func (v voteSlot) votes() map[string]int {
	return map[string]int{"header": v.Header, "nav": v.Nav, "career": v.Career, "tp": v.TP, "color": v.Color}
}

// split 数的是「几路投票投出了不同判型」。
//
// 移植第一版数的是「5 个分数里有几个不同的非零值」—— 完全错位：header 取
// 0/3/6，nav 取 0/1，career 取 0/1，量纲本来就不同，6 和 1 不相等是必然的。
// 于是真勋章墙（header=6 + nav=1）也判分歧，扣 30 掉到 70%。
// 全量 477 人 249 个 70%，review-lab 同口径只有 176 个，auto 档从 247 人
// 塌到 1 人。
//
// 分数是权重，Ballots 才是票。分歧只看票。
func (v voteSlot) split() bool {
	seen := map[string]bool{}
	for _, k := range v.Ballots {
		seen[k] = true
	}
	return len(seen) > 1
}

// solo 只有一路投了票 —— 没证据支持任何判型，扣一点。
func (v voteSlot) solo() bool { return len(v.Ballots) <= 1 }

// AnalyzeSlot 把一个槽的 OCR 结果 + 图像特征判成槽结论。
func AnalyzeSlot(slotName string, u string, w, h int, boxes []OCRBox,
	ph string, gray []float64, sat float64, s Settings) (*model.PreauditSlot, []model.PreauditBox) {

	lines := make([]string, 0, len(boxes))
	for _, b := range boxes {
		lines = append(lines, b.Text)
	}

	nav := countTokens(lines, s.NavTokens)
	tp := countTokens(lines, s.TPTokens)
	hard := countTokens(lines, s.CAREER_HARD)
	headers := countTokens(lines, s.Headers)

	// N/N 计数器：两个数必须相等且落在 2..40 才算（勋章墙的「拥有 N/总数」）。
	hasCounter := 0
	if re := counterRe(s.CounterRe); re != nil {
		for _, t := range lines {
			m := re.FindStringSubmatch(t)
			if m == nil {
				continue
			}
			a, e1 := strconv.Atoi(m[1])
			b, e2 := strconv.Atoi(m[2])
			if e1 == nil && e2 == nil && a == b && a >= 2 && a <= 40 {
				hasCounter = 1
				break
			}
		}
	}

	prog := countTokens(lines, s.CareerTokens)
	sh := seasonScan(lines, s)

	// ---- 五路投票 ----
	//
	// 分数是权重（3:3:1:1:1），票是 kind。两件事分开存。
	v := voteSlot{
		Header: headers*3 + hasCounter*3,
		Career: boolI(hard > 0),
		TP:     boolI(tp > 0),
		Ballots: map[string]string{},
	}
	// header 路只认 N/N 计数器。原来把 headers 也算进来，但生涯页本身就有一行
	// 「第30赛季：排位」—— 那个「排位」命中 Headers，于是生涯页也拿到 3 分，
	// 再跟 career 路的 1 分一起构成「分歧」。计数器才是勋章墙的直接证据
	// （右上角「拥有 N/总数」），生涯页没有。
	if hasCounter > 0 {
		v.Ballots["header"] = "badge-wall"
	}
	// nav 单独一路：>= badgeNavN 个导航词才算勋章墙侧边栏在。
	if nav >= s.BadgeNavN {
		v.Nav = 1
		v.Ballots["nav"] = "badge-wall"
	}
	if hard > 0 {
		v.Ballots["career"] = "career"
	}
	// 第三方 app 拆两半：带赛季徽章墙的（xhm8180 的 S28-S31 段位徽章）
	// 本身就是历史段位证据，投 badge-wall；不带赛季徽章的（En0ugh 的
	// 我的传奇/当前装备英雄）才是 En0ugh 那种缺勋章。sb 为真时 tp 路
	// 改投 badge-wall，不制造分歧票。
	sb := hasSeasonBadges(lines)
	if tp > 0 {
		if sb && hard == 0 {
			v.Ballots["tp"] = "badge-wall"
		} else {
			v.Ballots["tp"] = "third-party"
		}
	}
	// color 一路只在超宽时投票。
	//
	// 原来到处用 sat 0.25 当分界，但这批语料的饱和度普遍很低（真截图实测
	// sat 0.007），阈值全落在一侧，没有区分力，等于白扣一票还老跟别人撞出
	// 分歧。超宽 ratio > 2.6 才是有物理意义的信号 —— 两个面板拼一张。
	// Color 字段留着给前端显示，1 / 2 两档只是描述，不投票。
	switch {
	case h > 0 && float64(w)/float64(h) > 2.6:
		v.Color = 3
		v.Ballots["color"] = "crop-guess"
	case sat > 0.25:
		v.Color = 1
	default:
		v.Color = 2
	}
	v.Kind, _ = tiebreak(v, nav, hard, tp, hasCounter, prog, sh, sb, s)
	v.Split = v.split()

	isRanked := sh != nil && sh.Family != ""
	out := &model.PreauditSlot{
		Slot: slotName, URL: u, Width: w, Height: h,
		Kind: v.Kind, KindVote: v.votes(), Votes: v.votes(),
		Season: 0, Mode: "", Family: "", IsRanked: isRanked,
		Split:   v.Split,
		Ballots: v.Ballots,
		NLines: len(lines), Lines: lines,
	}
	if sh != nil {
		out.Season, out.Mode, out.Family = sh.Season, sh.Mode, sh.Family
	}

	// ---- 高亮框 ----
	bs := buildBoxes(boxes, s, slotName, isRanked)
	return out, bs
}

// soloWeak 只有一路投票、且判型本身也是猜的 —— 两个信号都弱才算「没证据」。
//
// 第一版是 `len(Ballots) <= 1`，直接打在生涯页身上：生涯页天然只命中
// career 一路，它本来就只有生涯词，不是证据不足。1922 / 19yy 两个
// 真驳回被这 8 分从 auto 拖到 fast。
//
// review-lab 不犯这个错是因为它那边是 5 个投票人各投一个 kind，真生涯页
// 5 个人都投 career —— 票满了，不 solo。移植过来路数变了，判据要跟着变。
func soloWeak(sl *model.PreauditSlot) bool {
	if len(sl.Ballots) > 1 {
		return false
	}
	switch sl.Kind {
	case "crop-guess", "other", "empty":
		return true
	}
	return false
}

func boolI(b bool) int {
	if b {
		return 1
	}
	return 0
}

// seasonBadgeRe 是 app 截图上的赛季徽章号（S28-S31）。
var seasonBadgeRe = regexp.MustCompile(`S\d{2}`)

// hasSeasonBadges 图里有没有 S\d{2} 赛季徽章号。xhm8180 的第三方 app 页
// 带 S31/S30/S29/S28 四季段位徽章——那是历史段位证据，不是缺勋章。
func hasSeasonBadges(lines []string) bool {
	for _, t := range lines {
		if seasonBadgeRe.MatchString(t) {
			return true
		}
	}
	return false
}

func countTokens(lines []string, toks []string) int {
	n := 0
	for _, t := range lines {
		for _, k := range toks {
			if k != "" && strings.Contains(t, k) {
				n++
				break
			}
		}
	}
	return n
}

// tiebreak 五路投票打平时按「勋章墙 > 生涯页 > 第三方 > 贴纸 > 裁切猜」定判型。
func tiebreak(v voteSlot, nav, hard, tp, hasCounter, prog int, sh *seasonHit, sb bool, s Settings) (string, []string) {
	// 真勋章墙：侧边栏在 + （有排位表头 或 导航够多）。
	//
	// v2.7：N/N 计数器是勋章墙的直接证据，不过 nav>=8 的闸——徽章墙侧边栏
	// 有时只读出 6-7 个导航词（边框|姿势|徽章|追踪器|开场台词|击杀台词），
	// 这时 counter 的 3 票单独成立。RrYY7 型驳回的 hist（纯生涯页）没有
	// N/N 计数器，不会误翻。
	realBadge := (nav >= s.BadgeNavN && (hasCounter > 0 || v.Nav > 0)) || hasCounter > 0
	hasCareer := hard > 0 && prog >= 1

	if realBadge && hasCareer {
		return "mixed", nil
	}
	if realBadge {
		return "badge-wall", nil
	}
	if hasCareer {
		if sh != nil && sh.Season > 0 {
			return "career", nil
		}
		return "career-noseason", nil
	}
	if sb && hard == 0 {
		// 带赛季徽章的 app 截图 = 勋章墙证据（xhm8180 的 S28-S31），不是
		// 第三方缺勋章。tp 词一个都没读出来（头部没有战绩/社区/排位地图）
		// 也认——S\d{2} 本身就是证据。纯生涯页不出现 S 格式（赛季行是
		// 「第31赛季」），En0ugh 的 app 页没有 S 号走下面的 third-party。
		return "badge-wall", nil
	}
	if tp >= 2 && hard == 0 {
		return "third-party", nil
	}
	if sh != nil && sh.Season > 0 {
		return "crop-guess", nil
	}
	// 一行都没读出来
	anyLine := false
	for _, l := range []string{} {
		_ = l
	}
	_ = anyLine
	if sh == nil && hasCounter == 0 {
		return "empty", nil
	}
	return "other", nil
}

// ================================================================ 高亮框

// buildBoxes 把 OCR 行按语义分组画框。审核员一眼锁定的是四件事：
//
//	season      赛季行 ——「第30赛季：排位」在哪
//	rank-header 排位表头 —— 这张图到底是不是排位页
//	counter     N/N 计数器 —— 右上角的拥有数
//	nav         勋章墙侧边栏 —— 有侧边栏才是勋章墙
//	career      账号等级 / 经验值 —— 这是生涯页
//	tp-app      第三方 app —— 不是游戏截图
// hasEndPunct 判断一行是不是句子（以句末标点收）。导航标签不会带句号。
func hasEndPunct(t string) bool {
	t = strings.TrimRight(t, " 　")
	if t == "" {
		return false
	}
	switch r := []rune(t)[len([]rune(t))-1]; r {
	case '。', '，', '：', '；', '、', '！', '？', '.', ',', ':', ';', '!', '?', '…':
		return true
	}
	return false
}

func buildBoxes(boxes []OCRBox, s Settings, slotName string, ranked bool) []model.PreauditBox {
	out := make([]model.PreauditBox, 0, 12)
	add := func(kind, text string, b [4]float64) {
		out = append(out, model.PreauditBox{
			Kind: kind, Text: text,
			X0: clamp01(b[0]), Y0: clamp01(b[1]), X1: clamp01(b[2]), Y1: clamp01(b[3]),
		})
	}
	navHits, careerHits := 0, 0
	for _, b := range boxes {
		t := b.Text
		if seasonRe.MatchString(t) {
			add("season", t, b.Box)
			continue
		}
		if matchFamily(t, s.Headers) != "" {
			add("rank-header", t, b.Box)
			continue
		}
		if re := counterRe(s.CounterRe); re != nil && re.MatchString(t) {
			m := re.FindStringSubmatch(t)
			if m != nil && m[1] == m[2] {
				add("counter", t, b.Box)
			}
			continue
		}
		// nav / career 词都是 2-6 字的短标签。侧边栏正文里也会夹一句
		// 「账户等级徽章上。」这种带同样词的话，框住就是一块长条糊在图上。
		//
		// 判据是「无句末标点」而不是「够短」：真导航词最长 6 字
		// （急救队友次数 / 重生队友次数），但按长度卡会把 7-8 字的合法
		// 标签一起挡掉，而那句正文刚好 8 字。标点才是两者的分界。
		// 框是用来定位的，不是用来标注句子的。
		short := !hasEndPunct(t)
		for _, k := range s.NavTokens {
			if k != "" && strings.Contains(t, k) {
				navHits++
				if short && navHits <= 4 { // 导航词太多会糊成一片，只框前 4 个
					add("nav", t, b.Box)
				}
				break
			}
		}
		for _, k := range s.CAREER_HARD {
			if k != "" && strings.Contains(t, k) {
				careerHits++
				if short && careerHits <= 3 {
					add("career", t, b.Box)
				}
				break
			}
		}
		for _, k := range s.TPTokens {
			if k != "" && strings.Contains(t, k) {
				add("tp-app", t, b.Box)
				break
			}
		}
	}
	_ = slotName
	_ = ranked
	return out
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// ================================================================ 分析

// Engine 是一次批处理里共享的东西（设置 + sidecar + 缓存）。
type Engine struct {
	S      Settings
	ocr    *ocrClient
	gray   map[string][]float64 // url -> 96x96 灰度，NCC 复用
	hash   map[string]string    // url -> pHash
	satMap map[string]float64
	// ocrVersion 记 sidecar 报的引擎名（rapidocr-ppocrv4 之类）。
	// 出回归时要能一眼看出「这批结果是哪版 OCR 出的」。
	ocrVersion string
	// dims 是 sidecar 回传的原图尺寸。之所以要单独存一份：sidecar 用 PIL
	// 解图，Go 用 x/image/webp —— 后者对部分 webp 变体（VP8X 带 alpha、
	// chunk 顺序不规整的）会报 unknown format。Go 解不出来时尺寸照拿，
	// 槽判型不会整条废掉，只是少了 pHash / NCC 两个信号。
	dims map[string][2]int
}

func NewEngine(s Settings) *Engine {
	return &Engine{
		S:      s,
		ocr:    newOCRClient(s.OCRBase, timeoutOf(s.OCRTimeout)),
		gray:   map[string][]float64{},
		hash:   map[string]string{},
		satMap: map[string]float64{},
		dims:   map[string][2]int{},
	}
}

func timeoutOf(sec int) time.Duration {
	if sec <= 0 {
		return 60 * time.Second
	}
	return time.Duration(sec) * time.Second
}

// Analyze 算一个用户的双槽预审结果。
func (e *Engine) Analyze(userID, rankURL, histURL string) (*model.PreauditResult, error) {
	t0 := time.Now()
	res := &model.PreauditResult{UserID: userID, EngineVersion: Version}
	rules, soft, sugg := []string{}, []string{}, []string{}

	var rankSlot, histSlot *model.PreauditSlot
	var rankBoxes, histBoxes []model.PreauditBox
	if rankURL != "" {
		s, bs, err := e.oneSlot("rank", rankURL)
		if err != nil {
			res.ErrorReason = "rank 槽：" + err.Error()
		} else {
			rankSlot, rankBoxes = s, bs
		}
	}
	if histURL != "" {
		s, bs, err := e.oneSlot("hist", histURL)
		if err != nil {
			res.ErrorReason = "hist 槽：" + err.Error()
		} else {
			histSlot, histBoxes = s, bs
		}
	}

	res.OCRVersion = e.ocrVersion
	defer func() { res.DurationMS = time.Since(t0).Milliseconds() }()

	conf := 100

	// ---- 同图 ----
	dupNCC := 0.0
	dupHam := 0
	if rankSlot != nil && histSlot != nil {
		rg := e.grayOf(rankURL)
		hg := e.grayOf(histURL)
		dupNCC = ncc(rg, hg)
		rh := e.hashOf(rankURL)
		hh := e.hashOf(histURL)
		dupHam = hamming(rh, hh)
		if dupHam <= e.S.DupHamMax && dupNCC >= e.S.DupNCCMin {
			if dupNCC >= e.S.DupIronNCC {
				res.DupKind, res.DupDistance, res.DupNCC = "铁同图", dupHam, dupNCC
			} else {
				res.DupKind, res.DupDistance, res.DupNCC = "近同图", dupHam, dupNCC
			}
			soft = append(soft, fmt.Sprintf("两槽同图 NCC %.3f", dupNCC))
			// 同图 = 只交了一份证据。压档不靠扣分，靠后面 Tier 里的硬拦截。
			if conf > e.S.DupCapConf {
				conf = e.S.DupCapConf
			}
		}
	}

	// ---- 槽内扣分 ----
	//
	// 口径是「按用户扣一次，取最差槽」，不是每槽各扣一遍。review-lab 的
	// 置信度就是这么算的：一个用户一份结论，两个槽是两份证据不是两次机会。
	// 按槽扣的话双槽都分歧就扣 60，100 分掉到 40，整个语料挤在 38/48 两档，
	// 分档失去意义 —— 这个口径差是拿 951 张图跑全量才暴露的。
	//
	// 赛季因子是唯一按槽扣的：只有 rank 槽该是排位数据。
	slotConf := 0
	for _, sl := range []*model.PreauditSlot{rankSlot, histSlot} {
		if sl == nil {
			continue
		}
		per := 0
		if sl.Split {
			per += e.S.PenSplit
		}
		if sl.NLines < e.S.FewLines {
			per += e.S.PenFewLines
		}
		if sl.Width > 0 && sl.Height > 0 && minInt(sl.Width, sl.Height) < e.S.TinySide {
			per += e.S.PenTiny
		}
		if soloWeak(sl) {
			per += e.S.PenSoloVote
		}
		if per > slotConf {
			slotConf = per
		}

		// 赛季因子：只影响 rank 槽
		if sl.Slot == "rank" && sl.Kind == "career" {
			switch {
			case sl.Family != "" && (sl.Season == e.S.SeasonCur || sl.Season == e.S.SeasonLast):
				// 有效排位数据，不扣
			case sl.Family != "" && sl.Season > 0:
				conf -= e.S.PenSeasonOld
				soft = append(soft, fmt.Sprintf("赛季 %d 偏老", sl.Season))
			case sl.Family == "" && sl.Season > 0:
				conf -= e.S.PenModeOdd
			case sl.Season == 0:
				conf -= e.S.PenNoSeason
			}
		}
	}
	conf -= slotConf

	// ---- 两槽联合 ----
	if rankSlot != nil && histSlot != nil {
		if rankSlot.Season >= e.S.SeasonMinValid && histSlot.Season >= e.S.SeasonMinValid &&
			rankSlot.Season != histSlot.Season {
			soft = append(soft, fmt.Sprintf("两槽赛季 %d/%d 不一致", rankSlot.Season, histSlot.Season))
			conf -= e.S.PenSeasonMis
		}
		if rankSlot.Kind == "badge-wall" && (histSlot.Kind == "career" || histSlot.Kind == "career-noseason") {
			soft = append(soft, "双槽可互换")
			conf -= e.S.PenSwap
		}
	}
	if rankSlot != nil && rankSlot.Season == 0 {
		soft = append(soft, "rank槽无赛季行")
		conf -= e.S.PenNoSeasonR
	}

	// ---- 硬规则 ----
	rules = e.hardRules(rankSlot, histSlot, res.DupKind != "")
	sugg = e.suggest(rankSlot, histSlot, res.DupKind != "", rules, soft)

	if conf < 10 {
		conf = 10
	}
	res.RankSlot, res.HistSlot = rankSlot, histSlot
	res.BoxesRank, res.BoxesHist = rankBoxes, histBoxes
	res.Rules, res.SoftSignals, res.Suggestions = rules, soft, sugg
	res.Confidence = conf
	// OCR 整体有没有出过东西。e.ocrVersion 是 sidecar 应答里带的版本号，
	// 只要有一次成功就非空；空 = 这一批从头到尾没拿到过文字信号。
	ocrDead := e.ocrVersion == ""
	if ocrDead && res.ErrorReason == "" {
		res.ErrorReason = "OCR sidecar 无响应——本条只有图没有文字结论"
	}
	res.Tier, res.TierLabel = e.Tier(conf, rankSlot, histSlot, res.DupKind != "", rules, ocrDead)
	return res, nil
}

func (e *Engine) oneSlot(slotName, u string) (*model.PreauditSlot, []model.PreauditBox, error) {
	// OCR 先跑。它自带宽高，所以就算 Go 侧解不出像素，槽判型也照跑得完 ——
	// 丢的只是 pHash / NCC 两个同图信号，不是整条结论。
	boxes, wh, ver, oerr := e.ocr.ocr(u)
	if ver != "" && e.ocrVersion == "" {
		e.ocrVersion = ver
	}
	ocrDead := oerr != nil
	if oerr != nil {
		// sidecar 挂了不整条判死：图还在，尺寸和同图照算，只是没有文字信号。
		boxes = nil
	}
	if wh[0] > 0 {
		e.dims[u] = wh
	}
	w, h := wh[0], wh[1]

	// 像素是可选的：解不出来就跳过 pHash / NCC / 饱和度。
	var g []float64
	var sat float64
	if img, iw, ih, _, derr := readImageFile(e.S.UploadDir, u); derr == nil {
		w, h = iw, ih
		g = resizeGray(img, 96, 96)
		e.gray[u] = g
		e.hash[u] = phash(img)
		sat = saturation(img)
	} else if w == 0 || h == 0 {
		return nil, nil, derr
	}
	e.satMap[u] = sat

	s, bs := AnalyzeSlot(slotName, u, w, h, boxes, e.hash[u], g, sat, e.S)
	// 「OCR 没回话」和「图里真没字」必须分成两个 kind。
	//
	// 混在一起的时候后果不是精度差一点，是**整个分档塌掉**：no-OCR 的槽走
	// tiebreak 兜底落到 empty，两个 empty 命中「两槽都判不出型」这条硬规则，
	// 于是 sidecar 一挂 652 人全部压进 manual 档、全 70%（fewLines 14 +
	// soloWeak 8 + penNoSeasonR 8）。生产上就是这么翻的——387 行 tier 全是
	// manual、rules 全是那一条。审核员看到的是「每个人都得细看」。
	if ocrDead && s != nil && s.NLines == 0 {
		s.Kind = "no-ocr"
	}
	return s, bs, nil
}

func (e *Engine) grayOf(u string) []float64 {
	if g, ok := e.gray[u]; ok {
		return g
	}
	return make([]float64, 96*96)
}

func (e *Engine) hashOf(u string) string {
	if h, ok := e.hash[u]; ok {
		return h
	}
	return strings.Repeat("0", 16)
}

// hardRules 是压 manual 档的规则。每一条都在 77 人判决上零误伤或低误伤。
//
//	① rank 槽读出了赛季但模式不在排位家族  3/3 驳（FL_Cat/Aurora/rapeterwu）
//	② 两槽都非排位模式                     4 命中
//	③ 单槽 + 行数少                        Yugui 2 行驳 vs cxk 26 行通过
//	④ 只有单槽
//	⑤ 第三方 app
//	⑥ 两槽同图                             bad 7 / ok 5，压档不压判
//
// 「两槽赛季不一致」刻意不在这里：76 个命中里精确率不够（勋章墙滚动
// 位置不同会读出不同赛季号），它是 ikun2542/271/GGbonddd 三个驳回的唯一
// 来源，所以留在软信号里扣 10 分落 look，不置顶 manual。
func (e *Engine) hardRules(r, h *model.PreauditSlot, dup bool) []string {
	out := []string{}
	if r != nil {
		// rank 槽有赛季、有判型，但模式不在排位家族里 —— 压 manual。
		//
		// 原来加了一条 `!isKnownNonRanked` 把已知非排位模式排除掉，理由是
		// 「破译天机 / 诸神烙印 是 S31/S30 的正当模式」。三轮反标推翻了这个
		// 理由：rank 槽是破译天机的 6 个人全驳，诸神烙印 2 驳 2 过。
		// 交「非排位模式的生涯页 + 勋章墙」= 缺的正是真正的排位数据页。
		// 认不出的模式一样压，只是文案分开，审核员看到「认不出来」知道该去
		// 翻词表而不是直接驳。
		if r.Kind == "career" && r.Season >= e.S.SeasonMinValid && r.Family == "" {
			if isKnownNonRanked(r.Mode, e.S.NonRankedModes) {
				out = append(out, fmt.Sprintf("rank槽模式「%s」非排位", r.Mode))
			} else {
				out = append(out, fmt.Sprintf("rank槽模式「%s」认不出来", r.Mode))
			}
		}
		if r.NLines < e.S.FewLines && h == nil {
			out = append(out, fmt.Sprintf("rank槽仅 %d 行", r.NLines))
		}
	}
	if r != nil && h == nil {
		out = append(out, "只有rank槽")
	}
	if h != nil && r == nil {
		out = append(out, fmt.Sprintf("只有hist槽%s",
			map[bool]string{true: fmt.Sprintf("且仅 %d 行", h.NLines), false: ""}[h.NLines < e.S.FewLines]))
	}
	if r != nil && h != nil {
		if r.Season >= e.S.SeasonMinValid && h.Season >= e.S.SeasonMinValid &&
			r.Family == "" && h.Family == "" {
			out = append(out, "两槽都非排位模式")
		}
		// 两槽都是生涯页 —— 勋章墙一张都没有。
		//
		// 24 人命中，已审 6 人 5 驳 1 过。唯一那个过的是 knox（两槽同图，
		// 人审照样放过）。
		//
		// 只认「两槽都是」不认「hist 是」：hist 是生涯页但 rank 是勋章墙的
		// 那批是**槽放反了**，可互换，39 人 5 驳 5 过，没有区分力。
		// 两张都是生涯页才是真的「只交了一种证据」。
		//
		// v2.7：career-noseason 也算——rank 槽有排位数据、hist 槽是连赛季行
		// 都没读出来的生涯页，勋章墙同样一张没有（review-lab 第四轮：
		// ikun2542/AsuK4 那 16 张驳回全是这个形态）。
		if r.Kind == "career" && (h.Kind == "career" || h.Kind == "career-noseason") {
			out = append(out, "两槽都是生涯页")
		}
		// rank 槽是生涯页（或裁切猜/判不出）、hist 槽判不出勋章墙——缺勋章
		// 墙的形态：hist 槽 OCR 瞎了（empty）、读不出型（other）或裁切猜
		// （crop-guess）。review-lab 第四轮的两个漏网：iwasneverthere
		// （hist empty，auto 92%）、Archi（crop-guess×2，fast 82%），都是
		// 你的驳回/复审。
		if (r.Kind == "career" || r.Kind == "crop-guess" || r.Kind == "empty" || r.Kind == "other") &&
			(h.Kind == "empty" || h.Kind == "other" || h.Kind == "crop-guess") {
			out = append(out, "hist槽缺勋章墙")
		}
		// 两槽判型器都认不出来。empty 不是「空图」，是 tiebreak 走到底都没
		// 命中的兜底 —— 86 行字读出来了但既无赛季行也无计数器也无硬词，
		// 这本身就是信号。13 人命中已审 8 人 2 驳 6 过，看着不划算，
		// 但压 manual 只把 withy 一个从 fast 拖进人工细看（look 和 manual
		// 都是人工档，无额外成本），mew 在里面。
		if r.Kind == "empty" && h.Kind == "empty" {
			out = append(out, "两槽都判不出型")
		}
	}
	for _, s := range []*model.PreauditSlot{r, h} {
		if s != nil && s.Kind == "third-party" {
			out = append(out, s.Slot+"槽第三方app")
		}
	}
	if dup {
		out = append(out, "两槽同一张图")
	}
	return out
}

func isKnownNonRanked(mode string, known []string) bool {
	for _, k := range known {
		if k != "" && strings.Contains(mode, k) {
			return true
		}
	}
	return false
}

// suggest 是给审核员的人话。审核员不该猜「rank槽模式非排位」是什么意思。
func (e *Engine) suggest(r, h *model.PreauditSlot, dup bool, rules, soft []string) []string {
	out := []string{}
	if dup {
		out = append(out, "两个槽是同一张图，只交了一份证据")
	}
	if r == nil {
		out = append(out, "缺上赛季排位数据页")
	} else if r.Kind == "career" && r.Family == "" {
		out = append(out, fmt.Sprintf("排位数据页模式是「%s」，不是排位", r.Mode))
	}
	if h == nil {
		out = append(out, "缺勋章墙，历史段位证据")
	} else if h.Kind == "career" || h.Kind == "career-noseason" {
		out = append(out, "历史段位槽是生涯页，缺勋章墙")
	}
	if r != nil && h != nil && r.Season > 0 && h.Season > 0 && r.Season != h.Season {
		out = append(out, fmt.Sprintf("两槽赛季不一致（%d / %d），可能不是同一次提交的配套截图", r.Season, h.Season))
	}
	if r != nil && h != nil && r.Kind == "career" && h.Kind == "career" {
		out = append(out, "两张都是生涯数据页，缺勋章墙")
	}
	if r != nil && h != nil && r.Kind == "empty" && h.Kind == "empty" {
		out = append(out, "两张图都判不出类型 —— 可能是裁切、长图拼接或者第三方截图")
	}
	if len(out) == 0 {
		out = append(out, "两槽证据齐全")
	}
	return out
}

// Tier 分档。同图硬拦截在第一行。
func (e *Engine) Tier(conf int, r, h *model.PreauditSlot, dup bool, rules []string, ocrDead bool) (model.PreauditTier, string) {
	if dup {
		return model.PreauditTierManual, "人工细看"
	}
	if len(rules) > 0 {
		return model.PreauditTierManual, "人工细看"
	}
	// OCR 全批没出东西 = 预审降级成「只有图、没有结论」。落 look 不落 manual：
	// manual 是「规则抓到了东西，逐条对」，这里规则一条都没抓到，是证据缺失。
	// 落 look 之后审核员的工作量等于没上预审（打开图自己看），而不是被
	// 「两槽都判不出型」推进细看档挨个查。同图硬拦截还在上面，那个优先级更高。
	if ocrDead {
		return model.PreauditTierLook, "看图判断"
	}
	split := false
	tiny := false
	few := false
	for _, s := range []*model.PreauditSlot{r, h} {
		if s == nil {
			continue
		}
		if s.Split {
			split = true
		}
		if minInt(s.Width, s.Height) < e.S.TinySide {
			tiny = true
		}
		if s.NLines < e.S.FewLines {
			few = true
		}
	}
	if split && (tiny || few) {
		return model.PreauditTierManual, "人工细看"
	}
	if split {
		return model.PreauditTierLook, "看图判断"
	}
	switch {
	case conf >= e.S.AutoMin:
		return model.PreauditTierAuto, "可直接通过"
	case conf >= e.S.FastMin:
		return model.PreauditTierFast, "略缩图扫一眼"
	default:
		return model.PreauditTierLook, "看图判断"
	}
}

// ================================================================ 小工具

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// saturation 返回平均饱和度（HSV 的 S 通道均值）。
//
// 几乎全灰的图（sat 接近 0）通常是两个面板拼在一起的长图或者纯文字截图，
// 这类图 pHash 很容易跟真截图撞车 —— 它是第五路投票的依据。
func saturation(img image.Image) float64 {
	b := img.Bounds()
	step := 1
	if b.Dx()*b.Dy() > 400*400 {
		step = 4
	}
	var sum float64
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			r32, g32, b32, _ := img.At(x, y).RGBA()
			rf, gf, bf := float64(r32>>8)/255, float64(g32>>8)/255, float64(b32>>8)/255
			mx, mn := rf, gf
			if gf < mn {
				mn = gf
			}
			if bf < mn {
				mn = bf
			}
			if gf > mx {
				mx = gf
			}
			if bf > mx {
				mx = bf
			}
			if mx > 0 {
				sum += (mx - mn) / mx
			}
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

// sortStrings 给 suggestions 稳定排序用。
func sortStrings(a []string) { sort.Strings(a) }

package model

import (
	"time"
)

// 波 P110 · 选手截图预审（pre-triage）
//
// 三张表，职责互不重叠：
//
//	PreauditResult  机器算出来的东西。一个 user 一行，重算就整行覆盖。
//	PreauditVerdict 人判出来的东西。审核员在队列里点通过 / 驳回 / 需复审时落一行。
//	PreauditKey     拉训练数据的密钥。
//
// 结果与判决刻意分表：结果是派生数据（随时可以整批重算、改阈值重跑），
// 判决是人的历史事实（重算不能抹掉「审核员当时判了什么」）。混在 users 上
// 加几列的话，每次调阈值都得担心覆盖掉判决。
//
// 训练对 = verdict JOIN result ON user_id。密钥接口一次导出。

// PreauditTier 是分流档位。四档从「不看图直接过」到「必须人工细看」，
// 越靠前越省人力。分档口径见 preaudit 包 Engine.Tier 的注释。
type PreauditTier string

const (
	PreauditTierAuto   PreauditTier = "auto"   // 可直接通过
	PreauditTierFast   PreauditTier = "fast"   // 略缩图扫一眼
	PreauditTierLook   PreauditTier = "look"   // 看图判断
	PreauditTierManual PreauditTier = "manual" // 人工细看
)

// PreauditResult 是一名选手的预审结果快照。
type PreauditResult struct {
	UserID string `gorm:"type:uuid;primaryKey" json:"userId"`

	// ---- 分流结论 ----
	Tier      PreauditTier `gorm:"size:16;not null;default:'manual';index" json:"tier"`
	TierLabel string       `gorm:"size:32" json:"tierLabel"`
	// Confidence 0-100。只用于同档内排序，不跨档比较——80 分和 90 分
	// 分属不同档时，90 分那个不一定更该先看。
	Confidence int `gorm:"not null;default:0" json:"confidence"`

	// ---- 证据摘要 ----
	Rules       []string `gorm:"serializer:json;type:jsonb" json:"rules"`       // 硬规则命中（压 manual）
	SoftSignals []string `gorm:"serializer:json;type:jsonb" json:"softSignals"` // 软信号（只扣分）
	Suggestions []string `gorm:"serializer:json;type:jsonb" json:"suggestions"` // 给审核员的动作建议

	// ---- 同图 ----
	// DupKind 空串表示两槽不是同一张图。铁同图 = NCC >= 0.99，
	// 近同图 = pHash 距离 <= 4 且 NCC >= 0.93（同页面微调、截了一半）。
	DupKind     string  `gorm:"size:16;default:''" json:"dupKind"`
	DupDistance int     `gorm:"not null;default:0" json:"dupDistance"`
	DupNCC      float64 `gorm:"not null;default:0" json:"dupNcc"`

	// ---- 双槽细节 ----
	RankSlot  *PreauditSlot `gorm:"serializer:json;type:jsonb" json:"rankSlot"`
	HistSlot  *PreauditSlot `gorm:"serializer:json;type:jsonb" json:"histSlot"`
	BoxesRank []PreauditBox `gorm:"serializer:json;type:jsonb" json:"boxesRank"`
	BoxesHist []PreauditBox `gorm:"serializer:json;type:jsonb" json:"boxesHist"`

	// ---- 版本与耗时 ----
	EngineVersion string    `gorm:"size:32;not null;default:''" json:"engineVersion"`
	OCRVersion    string    `gorm:"size:32;not null;default:''" json:"ocrVersion"`
	DurationMS    int64     `gorm:"not null;default:0" json:"durationMs"`
	ErrorReason   string    `gorm:"size:255;default:''" json:"errorReason"`
	ComputedAt    time.Time `json:"computedAt"`
}

func (PreauditResult) TableName() string { return "preaudit_results" }

// PreauditSlot 是一个槽（rank / hist）的判型结果。
type PreauditSlot struct {
	Slot     string         `json:"slot"` // rank | hist
	URL      string         `json:"url"`
	Width    int            `json:"width"`
	Height   int            `json:"height"`
	Kind     string         `json:"kind"` // career | badge-wall | mixed | career-noseason | empty | third-party | crop-guess
	KindVote map[string]int `json:"kindVote"`
	Season   int            `json:"season"`
	Mode     string         `json:"mode"`
	Family   string         `json:"family"` // 命中的排位家族词
	IsRanked bool           `json:"isRanked"`
	// Split 是五路投票有没有分歧。落库是为了 Analyze 里不用从 Votes 反推 ——
	// Votes 存的是权重分数，票（kind）推不回来。
	Split bool `json:"split"`
	// Ballots 是五路各投的判型（key=路名 value=kind）。跟 Votes 一起存：
	// 分数是权重，票是 kind，两套东西都要 —— 前端看分数，规则看票。
	Ballots map[string]string `json:"ballots,omitempty" gorm:"type:jsonb"`
	NLines   int            `json:"nLines"`
	Lines    []string       `json:"lines"`
	// 五路投票的原始票数，调阈值时要在后台看到「这票怎么投的」。
	Votes map[string]int `json:"votes"`
}

// PreauditBox 是一个高亮框。坐标归一化到 0-1，前端 SVG 按 viewBox 缩放，
// 不必关心原图多大、缩略图多大。
type PreauditBox struct {
	Kind string  `json:"kind"` // season | rank-header | counter | nav | career | tp-app
	Text string  `json:"text"`
	X0   float64 `json:"x0"`
	Y0   float64 `json:"y0"`
	X1   float64 `json:"x1"`
	Y1   float64 `json:"y1"`
}

// PreauditVerdict 是审核员的一次判决。同一用户可以有多行（要求补充后重新提交
// 再审），训练时取最新一行。
type PreauditVerdict struct {
	ID string `gorm:"type:uuid;primaryKey" json:"id"`

	UserID   string `gorm:"type:uuid;not null;index:idx_preaudit_verdict_user" json:"userId"`
	Reviewer string `gorm:"type:uuid;default:null" json:"reviewer"`

	// Decision：approved | rejected | need_review。
	// 只记「对截图的判断」，不等于 users.verify_status——后者还可能是要求补充。
	Decision string `gorm:"size:16;not null" json:"decision"`
	// Note 是审核员写的人话理由（「缺勋章墙，历史段位证据」这类）。
	// 训练时它是最有价值的字段：机器规则就是从这些句子里长出来的。
	Note string `gorm:"size:512;default:''" json:"note"`

	// OcrVerdict 是对机器结论的人评：ok = OCR 与档位判断跟图对得上，
	// wrong = 机器判错了。跟 Decision 正交——Decision 是人会怎么处置，
	// OcrVerdict 是机器准不准。训练页的反馈就落这两列。
	OcrVerdict string `gorm:"size:16;default:''" json:"ocrVerdict"`
	// Source 是从哪个页面点的：queue / train / ''（P122 前的老行）。
	Source string `gorm:"size:16;default:''" json:"source"`

	// 判决当时的机器结论快照 —— 用来回答「规则改了之后，同样的图还会不会判错」。
	ConfidenceAt int    `gorm:"not null;default:0" json:"confidenceAt"`
	TierAt       string `gorm:"size:16;default:''" json:"tierAt"`

	EngineVersion string    `gorm:"size:32;default:''" json:"engineVersion"`
	CreatedAt     time.Time `json:"createdAt"`
}

func (PreauditVerdict) TableName() string { return "preaudit_verdicts" }

// PreauditKey 是一个拉取训练数据的密钥。
type PreauditKey struct {
	ID string `gorm:"type:uuid;primaryKey" json:"id"`

	Name    string `gorm:"size:64;not null" json:"name"`
	KeyHash string `gorm:"size:64;not null;uniqueIndex" json:"-"`
	// Prefix 是明文前 8 位，只给后台列表显示「是哪一把」。
	Prefix string `gorm:"size:12;not null;default:''" json:"prefix"`

	Scopes []string `gorm:"serializer:json;type:jsonb" json:"scopes"`

	RevokedAt *time.Time `json:"revokedAt,omitempty"`
	LastUsed  *time.Time `json:"lastUsed,omitempty"`
	UseCount  int64      `gorm:"not null;default:0" json:"useCount"`

	CreatedBy string    `gorm:"type:uuid;default:null" json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
}

func (PreauditKey) TableName() string { return "preaudit_keys" }

// PreauditModels 给 AutoMigrate 用。
func PreauditModels() []any {
	return []any{&PreauditResult{}, &PreauditVerdict{}, &PreauditKey{}}
}

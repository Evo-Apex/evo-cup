package model

import "time"

// EloSetting 是 ELO 引擎（EVO-CUP-R4-STANDARD-W1）的参数表（波 P127），
// 永远只有 id=1 一行。引擎是「从头重算」的，改参数下次重算生效，
// 已落库的 EloHistory 流水不回溯。Shares 七项：击杀 / 伤害 / 击倒 / 助攻 /
// 复活 / 生存 / KP，百分数，合计 100。
type EloSetting struct {
	ID        int `gorm:"primaryKey;autoIncrement:false" json:"id"`
	Shares    []float64 `gorm:"serializer:json;type:jsonb;not null" json:"shares"`
	GlobalShare float64 `gorm:"not null" json:"globalShare"`
	IndShare    float64 `gorm:"not null" json:"indShare"`
	KpProtect   float64 `gorm:"not null" json:"kpProtect"`
	KNew        float64 `gorm:"not null" json:"kNew"`
	KMid        float64 `gorm:"not null" json:"kMid"`
	KTop        float64 `gorm:"not null" json:"kTop"`
	NewGames    int     `gorm:"not null" json:"newGames"`
	TopRating   float64 `gorm:"not null" json:"topRating"`
	StepCap     float64 `gorm:"not null" json:"stepCap"`
	Scale       float64 `gorm:"not null" json:"scale"`
	InitRating  float64 `gorm:"not null" json:"initRating"`
	// —— 波 P129.8 · EVO Elo v7.0 动态保底 ——
	// Engine 空串或 "v7" 都走动态保底版；"r4" 回旧网站标准版。
	Engine string `gorm:"size:8;not null;default:''" json:"engine"`
	// Shares8 八列权重（百分数，合计 100）：击杀 / KP / 净伤害 / 伤害 / 助攻 / 击倒 / 存活 / 救助。
	Shares8   []float64 `gorm:"serializer:json;type:jsonb" json:"shares8"`
	PRelative float64   `gorm:"not null;default:0.40" json:"pRelative"`
	Lam       float64   `gorm:"not null;default:0.42" json:"lam"`
	FloorTop   int      `gorm:"not null;default:5" json:"floorTop"`
	FloorSlack int      `gorm:"not null;default:4" json:"floorSlack"`
	UpdatedAt   time.Time `json:"updatedAt"`
	UpdatedBy   string    `gorm:"size:36;default:''" json:"updatedBy"`
}

func (EloSetting) TableName() string { return "elo_settings" }
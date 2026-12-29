package model

import "time"

// ApexClient 的地址只在签发时显示一次。游戏令牌、参赛码和原始事件都不落库。
type ApexClient struct {
	ID        string     `gorm:"type:uuid;primaryKey" json:"id"`
	OwnerID   string     `gorm:"type:uuid;not null;index" json:"-"`
	Label     string     `gorm:"size:48;not null" json:"label"`
	TokenHash string     `gorm:"size:64;uniqueIndex;not null" json:"-"`
	ExpiresAt time.Time  `gorm:"not null" json:"expiresAt"`
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

// ApexPlan 持久化已确认的队位、各图落点、局序与人工禁用。房间绑定仅在连接存续期间有效。
type ApexPlan struct {
	TournamentID string `gorm:"type:uuid;primaryKey"`
	Revision     int    `gorm:"not null"`
	Content      string `gorm:"type:jsonb;not null"`
	UpdatedBy    string `gorm:"type:uuid;not null"`
	UpdatedAt    time.Time
	Tournament   Tournament `gorm:"foreignKey:TournamentID;constraint:OnDelete:CASCADE" json:"-"`
}

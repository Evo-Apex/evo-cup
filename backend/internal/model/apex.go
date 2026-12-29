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

// ApexSetting 是 LiveAPI 运行配置的单例行（id=1，波 P126.9）：后台「连接设置」
// 保存后覆盖启动 env 基线，热生效不重建容器。PSK 是服务端出站凭据，index 只回
// 布尔位，设置界面按 liveapi.manage 权限回明文。
type ApexSetting struct {
	ID        int       `gorm:"primaryKey;autoIncrement:false" json:"id"`
	Mode      string    `gorm:"size:16;not null;default:'off'" json:"mode"`
	Origin    string    `gorm:"size:200;not null;default:''" json:"origin"`
	PSK       string    `gorm:"size:128;not null;default:''" json:"-"`
	Fast      bool      `json:"fast"`
	UpdatedAt time.Time `json:"updatedAt"`
	UpdatedBy string    `gorm:"size:36;default:''" json:"updatedBy"`
}

func (ApexSetting) TableName() string { return "apex_settings" }

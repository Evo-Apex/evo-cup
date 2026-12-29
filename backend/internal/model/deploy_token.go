package model

import "time"

// DeployToken 是「更新接口」的机器令牌（波 P129.6）：给 CI / 部署脚本这类
// 没有登录态的调用方一个 Bearer 凭据，只开 update 一个口子。
//
// 为什么单独一张表而不是复用账号密码：部署脚本要的是「泄露一枚令牌只赔上
// 更新接口」——scope 只有 update（check/status/apply/history/schedule 六条），
// 令牌不进 users 表、不拿 JWT、吊销一行搞定，owner 密码不用落明文文件。
//
// 只存 sha256（token_hash）：明文仅创建响应里出现一次。Verify 拿 Bearer 串
// 哈希后查唯一索引，revoked_at IS NULL 才放行，顺手记 last_used_at。
type DeployToken struct {
	ID         string     `gorm:"type:uuid;primaryKey" json:"id"`
	Name       string     `gorm:"size:64;not null" json:"name"`
	TokenHash  string     `gorm:"type:varchar(64);not null;uniqueIndex" json:"-"`
	Scope      string     `gorm:"size:32;not null;default:update" json:"scope"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	RevokedAt  *time.Time `json:"revokedAt"`
	CreatedBy  string     `gorm:"type:uuid" json:"createdBy"`
	CreatedAt  time.Time  `json:"createdAt"`
}
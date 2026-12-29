package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/YtMour/ApexNexus/backend/internal/model"
)

// DeployTokenPrefix 是部署令牌明文前缀——路由网关靠它把「机器令牌」与
// 「会话 JWT」在 Authorization 头里分开，两条形目互不抢。
const DeployTokenPrefix = "apnx_"

// DeployTokenRow 是列表回包行：明文不落库，掩码用前缀 + id 尾 4 位拼。
type DeployTokenRow struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Scope      string     `json:"scope"`
	Masked     string     `json:"masked"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	RevokedAt  *time.Time `json:"revokedAt"`
	CreatedAt  time.Time  `json:"createdAt"`
}

func hashDeployToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

// CreateDeployToken 建一枚令牌，返回行 + 明文（明文只此一次）。
func (s *Service) CreateDeployToken(name, createdBy string) (*model.DeployToken, string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, "", err
	}
	plain := DeployTokenPrefix + base64.RawURLEncoding.EncodeToString(buf)
	row := &model.DeployToken{
		ID:        uuid.NewString(),
		Name:      strings.TrimSpace(name),
		TokenHash: hashDeployToken(plain),
		Scope:     "update",
		CreatedBy: createdBy,
		CreatedAt: time.Now(),
	}
	if row.Name == "" {
		row.Name = "未命名"
	}
	if err := s.DB.Create(row).Error; err != nil {
		return nil, "", err
	}
	return row, plain, nil
}

// VerifyDeployToken 校验明文令牌：前缀 + 长度粗筛 → sha256 查唯一索引 →
// 未吊销放行并记 last_used_at。任何失败都只回 false，错误形态不给探测面。
func (s *Service) VerifyDeployToken(plain string) bool {
	plain = strings.TrimSpace(plain)
	if !strings.HasPrefix(plain, DeployTokenPrefix) || len(plain) < len(DeployTokenPrefix)+16 {
		return false
	}
	var row model.DeployToken
	err := s.DB.Where("token_hash = ? AND revoked_at IS NULL", hashDeployToken(plain)).First(&row).Error
	if err != nil {
		return false
	}
	now := time.Now()
	s.DB.Model(&model.DeployToken{}).Where("id = ?", row.ID).UpdateColumn("last_used_at", now)
	return true
}

// ListDeployTokens 倒序列出全部令牌（含已吊销，行上带 revoked_at）。
func (s *Service) ListDeployTokens() []DeployTokenRow {
	var rows []model.DeployToken
	s.DB.Order("created_at DESC").Find(&rows)
	out := make([]DeployTokenRow, 0, len(rows))
	for _, r := range rows {
		tail := r.ID
		if len(tail) > 4 {
			tail = tail[len(tail)-4:]
		}
		out = append(out, DeployTokenRow{
			ID:         r.ID,
			Name:       r.Name,
			Scope:      r.Scope,
			Masked:     DeployTokenPrefix + "••••••••" + tail,
			LastUsedAt: r.LastUsedAt,
			RevokedAt:  r.RevokedAt,
			CreatedAt:  r.CreatedAt,
		})
	}
	return out
}

// RevokeDeployToken 吊销：revoked_at 落时间戳，不删行（审计留痕）。
func (s *Service) RevokeDeployToken(id string) error {
	res := s.DB.Model(&model.DeployToken{}).
		Where("id = ? AND revoked_at IS NULL", strings.TrimSpace(id)).
		UpdateColumn("revoked_at", time.Now())
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return E(http.StatusNotFound, "not_found", "令牌不存在或已吊销")
	}
	return nil
}
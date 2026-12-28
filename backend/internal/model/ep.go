package model

import (
	"time"

	"gorm.io/gorm"
)

// EPAccount 是余额快照。账本只保留账号 ID，不随账号或赛事的删除级联删除。
type EPAccount struct {
	UserID    string    `gorm:"type:uuid;primaryKey" json:"userId"`
	Available int64     `gorm:"not null;check:ep_available_nonnegative,available >= 0" json:"available"`
	Frozen    int64     `gorm:"not null;check:ep_frozen_nonnegative,frozen >= 0" json:"frozen"`
	UpdatedAt time.Time `gorm:"not null" json:"-"`
}

// EPEntry 每次只追加。业务类型和 reference 指明对应的订单、赛事或人工调整请求。
// 同一个 key 只能入账一次，手动纠错也不能覆盖原始凭证。
type EPEntry struct {
	ID              string    `gorm:"type:uuid;primaryKey" json:"id"`
	UserID          string    `gorm:"type:uuid;not null;index:idx_ep_history,priority:1" json:"userId"`
	Key             string    `gorm:"size:192;not null;uniqueIndex" json:"-"`
	Kind            string    `gorm:"size:40;not null" json:"kind"`
	Reference       string    `gorm:"size:128;not null" json:"reference"`
	ActorID         string    `gorm:"type:uuid;default:null" json:"actorId"`
	Reason          string    `gorm:"size:500;not null" json:"reason"`
	AvailableDelta  int64     `gorm:"not null" json:"availableDelta"`
	FrozenDelta     int64     `gorm:"not null" json:"frozenDelta"`
	AvailableBefore int64     `gorm:"not null" json:"availableBefore"`
	FrozenBefore    int64     `gorm:"not null" json:"frozenBefore"`
	AvailableAfter  int64     `gorm:"not null;check:ep_entry_available,available_before >= 0 AND available_after >= 0 AND available_before + available_delta = available_after" json:"availableAfter"`
	FrozenAfter     int64     `gorm:"not null;check:ep_entry_frozen,frozen_before >= 0 AND frozen_after >= 0 AND frozen_before + frozen_delta = frozen_after" json:"frozenAfter"`
	CreatedAt       time.Time `gorm:"not null;index:idx_ep_history,priority:2,sort:desc" json:"createdAt"`
}

// EPResult 记录结算依据。站内已经确认的赛果决定名次，逐局出场决定发放比例。
type EPResult struct {
	UserID   string `json:"userId"`
	Name     string `json:"name"`
	TeamID   string `json:"teamId"`
	TeamName string `json:"teamName"`
	Rank     int    `json:"rank"`
	Games    int    `json:"games"`
	Base     int64  `json:"base"`
	Bonus    int64  `json:"bonus"`
	Points   int64  `json:"points"`
	Previous int64  `json:"previous"`
	Delta    int64  `json:"delta"`
}

// EPSettlement 只在管理员确认后存档。第 N 次确认按第 N-1 次的结果补差额。
type EPSettlement struct {
	TournamentID string     `gorm:"type:uuid;primaryKey" json:"tournamentId"`
	Revision     int        `gorm:"primaryKey;autoIncrement:false" json:"revision"`
	Title        string     `gorm:"size:120;not null" json:"title"`
	Multiplier   float64    `gorm:"type:numeric(5,2);not null" json:"multiplier"`
	Played       int        `gorm:"not null" json:"played"`
	Rows         []EPResult `gorm:"serializer:json;type:jsonb;not null" json:"rows"`
	Token        string     `gorm:"size:64;not null" json:"token"`
	ActorID      string     `gorm:"type:uuid;not null" json:"-"`
	Reason       string     `gorm:"size:200;not null" json:"-"`
	// Waived 是本次确认被跳过的出场问题（波 P128）：没绑定、不在报名阵容、
	// 出场对不上、队伍没匹配到最终排名这几类，管理员勾了就不发也不拦。
	Waived []string `gorm:"serializer:json;type:jsonb" json:"waived,omitempty"`
	// RankOverrides 是手工补的最终排名（队伍 ID → 名次），给没匹配上排名的队伍发 EP 用。
	RankOverrides map[string]int `gorm:"serializer:json;type:jsonb" json:"rankOverrides,omitempty"`
	CreatedAt     time.Time      `gorm:"not null" json:"-"`
}

// EPSource 保留每一份已结算赛果的归属。重导会覆盖 Overstat 的旧记录，但不会释放其指纹。
type EPSource struct {
	Fingerprint  string `gorm:"size:64;primaryKey"`
	TournamentID string `gorm:"type:uuid;not null;index"`
}

// EPSetting 是 EP 结算的参数表（波 P126），永远只有 id=1 一行：
// 名次段基础分 + 四个倍率 profile。结算确认时把当时的值快照进
// EPSettlement 明细，改参数不回溯已结算的账。
type EPSetting struct {
	ID int `gorm:"primaryKey;autoIncrement:false" json:"id"`
	// Bases 是九个名次段的基础分（第 1 / 2 / 3 / 4 / 5 / 6-7 / 8-10 / 11-15 / 16-20+），
	// 常规赛口径；金属杯与赛点制靠倍率 profile 拉开，不再各存一张表。
	Bases []int `gorm:"serializer:json;type:jsonb;not null" json:"bases"`
	// FamilyBases 是四个 profile 各自的一张基础分表（波 P128，设计稿三行 × 九段，
	// 右列口径）：命中哪个 profile 就查哪张表，查不到或残缺回 Bases。
	FamilyBases map[string][]int `gorm:"serializer:json;type:jsonb" json:"familyBases,omitempty"`
	// Multipliers 四个 profile：regular / match_point / metal / metal_match_point。
	// 波 P128 起家族差异进 FamilyBases，这里默认全 1，只留作单场之外的兜底倍率。
	Multipliers map[string]float64 `gorm:"serializer:json;type:jsonb;not null" json:"multipliers"`
	UpdatedAt   time.Time          `json:"updatedAt"`
	UpdatedBy   string             `gorm:"size:36;default:''" json:"updatedBy"`
}

func (EPSetting) TableName() string { return "ep_settings" }

func EPModels() []any {
	return []any{&EPAccount{}, &EPEntry{}, &EPSettlement{}, &EPSource{}, &EPSetting{}}
}

// ProtectEPLedger 和 0039_ep.sql 使用相同的数据库保护。后台、普通 CRUD 和原生 SQL
// 都不能修改已有账目。余额快照可变，流水和结算明细只能新增。
func ProtectEPLedger(db *gorm.DB) error {
	return db.Exec(`
		CREATE OR REPLACE FUNCTION ep_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			RAISE EXCEPTION 'EP records are append-only';
		END $$;
		CREATE OR REPLACE TRIGGER ep_entries_append_only
			BEFORE UPDATE OR DELETE OR TRUNCATE ON ep_entries
			FOR EACH STATEMENT EXECUTE FUNCTION ep_append_only();
		CREATE OR REPLACE TRIGGER ep_settlements_append_only
			BEFORE UPDATE OR DELETE OR TRUNCATE ON ep_settlements
			FOR EACH STATEMENT EXECUTE FUNCTION ep_append_only();
		CREATE OR REPLACE TRIGGER ep_sources_append_only
			BEFORE UPDATE OR DELETE OR TRUNCATE ON ep_sources
			FOR EACH STATEMENT EXECUTE FUNCTION ep_append_only();
		DO $$ BEGIN
			IF to_regclass('overstat_imports') IS NOT NULL THEN
				INSERT INTO ep_sources(fingerprint, tournament_id)
				SELECT i.fingerprint, i.tournament_id FROM overstat_imports i
				WHERE i.fingerprint <> '' AND i.final
					AND EXISTS (SELECT 1 FROM ep_settlements WHERE tournament_id = i.tournament_id)
					AND NOT EXISTS (SELECT 1 FROM ep_sources WHERE tournament_id = i.tournament_id)
				ON CONFLICT DO NOTHING;
			END IF;
		END $$;
	`).Error
}

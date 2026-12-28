package service

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"gorm.io/gorm"
)

// EP 结算参数（波 P126）。
//
// 旧公式是「40 底分 + 名次奖励分」再乘倍率，名次段只有 1/2/3/≤5/≤8/≤10/≤15
// 七档，奖励分还是硬编码。新公式直接按名次段查基础分表，倍率按四个 profile
// 取：赛制（常规 / 赛点制）× 家族（常规赛 / 金属杯）两轴。金属杯的识别用赛事
// 上的「金属杯免审」开关——金属杯免审本来就只开在金属杯赛事上。
//
// 参数存 ep_settings 单行表（id=1），后台「结算设置」子页改；确认结算时
// 倍率快照进 EPSettlement，基础分快照进每行 EPResult.Base，改参数不回旧账。
var epBands = []int{1, 2, 3, 4, 5, 7, 10, 15, 20} // 每段名次上界

// EPBandLabels 是九个名次段的人话标签，后台设置页与结算预览共用。
var EPBandLabels = []string{"第 1", "第 2", "第 3", "第 4", "第 5", "第 6–7", "第 8–10", "第 11–15", "第 16–20+"}

// EPMultiplierProfiles 是四个 profile 的键与人话名，顺序即后台展示顺序。
var EPMultiplierProfiles = []struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}{
	{"regular", "常规赛"},
	{"match_point", "常规赛赛点制"},
	{"metal", "金属杯"},
	{"metal_match_point", "金属杯赛点制"},
}

func epBand(rank int) int {
	for i, b := range epBands {
		if rank <= b {
			return i
		}
	}
	return len(epBands) - 1
}

// epProfile 倍率 profile：赛制 × 家族两轴拼出来的键。
func epProfile(format model.Format, metal bool) string {
	switch {
	case metal && format == model.FormatMatchPoint:
		return "metal_match_point"
	case metal:
		return "metal"
	case format == model.FormatMatchPoint:
		return "match_point"
	default:
		return "regular"
	}
}

// DefaultEPSetting 是 2026-12-28 那版数据：常规赛基础分 + 四档倍率
// （常规赛 1 / 常规赛赛点制 1.5 / 金属杯 0.8 / 金属杯赛点制 1.2）。
func DefaultEPSetting() model.EPSetting {
	return model.EPSetting{
		ID: 1,
		Bases: []int{120, 100, 87, 73, 67, 60, 53, 47, 40},
		Multipliers: map[string]float64{
			"regular":           1,
			"match_point":       1.5,
			"metal":             0.8,
			"metal_match_point": 1.2,
		},
	}
}

// loadEPSetting 读单行表；没行或行残缺就回默认值。
func loadEPSetting(tx *gorm.DB) model.EPSetting {
	var s model.EPSetting
	if err := tx.Where("id = 1").First(&s).Error; err != nil || len(s.Bases) != 9 || len(s.Multipliers) < 4 {
		return DefaultEPSetting()
	}
	return s
}

// EPSettings 后台设置页读当前参数。
func (s *Service) EPSettings() model.EPSetting {
	return loadEPSetting(s.DB)
}

// EPSettingsInput 是设置页保存的载荷。
type EPSettingsInput struct {
	Bases       []int            `json:"bases"`
	Multipliers map[string]float64 `json:"multipliers"`
}

// SaveEPSettings 校验后 upsert 单行表。倍率规则与结算页的单场覆盖一致：
// 0.01 到 100、最多两位小数；基础分 1 到 100000 的整数。
func (s *Service) SaveEPSettings(actor *model.User, in EPSettingsInput) (model.EPSetting, error) {
	if !s.CanManageEP(actor) {
		return model.EPSetting{}, Forbidden("无权修改 EP 结算设置")
	}
	if len(in.Bases) != 9 {
		return model.EPSetting{}, BadRequest("名次段基础分要正好九个")
	}
	for _, b := range in.Bases {
		if b < 1 || b > 100000 {
			return model.EPSetting{}, BadRequest("名次段基础分需为 1 到 100000 的整数")
		}
	}
	mults := make(map[string]float64, 4)
	for _, p := range EPMultiplierProfiles {
		v, ok := in.Multipliers[p.Key]
		if !ok {
			return model.EPSetting{}, BadRequest("倍率缺了「%s」一档", p.Label)
		}
		if math.IsNaN(v) || v < 0.01 || v > 100 || math.Round(v*100)/100 != v {
			return model.EPSetting{}, BadRequest("倍率需为 0.01 到 100，最多两位小数")
		}
		mults[p.Key] = v
	}
	now := time.Now().UTC()
	row := model.EPSetting{ID: 1, Bases: in.Bases, Multipliers: mults, UpdatedAt: now, UpdatedBy: idOf(actor)}
	if err := s.DB.Save(&row).Error; err != nil {
		return model.EPSetting{}, ErrFromDB(err, "保存 EP 结算设置失败")
	}
	s.RecordAudit(actor, "ep.settings", "ep", "", "EP 结算参数：基础分 "+intList(in.Bases)+"，倍率 regular="+ftoa(mults["regular"])+
		" match_point="+ftoa(mults["match_point"])+" metal="+ftoa(mults["metal"])+" metal_match_point="+ftoa(mults["metal_match_point"]))
	return row, nil
}

func intList(v []int) string {
	parts := make([]string, 0, len(v))
	for _, n := range v {
		parts = append(parts, strconv.Itoa(n))
	}
	return strings.Join(parts, "/")
}

func ftoa(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
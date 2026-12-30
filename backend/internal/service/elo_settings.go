package service

import (
	"math"
	"strings"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/YtMour/ApexNexus/backend/internal/scoring"
	"gorm.io/gorm"
)

// ELO 结算参数（波 P127）。R4 标准 W1 的全部系数进 elo_settings 单行表，
// 后台 ELO 页「参数」子页改；rebuildElo 每次重算前读一次，改参数只影响
// 之后的重算，已落库的流水不回溯。
func eloParamsFrom(row model.EloSetting) scoring.EloParams {
	p := scoring.DefaultEloParams()
	if len(row.Shares) == 7 {
		for i, v := range row.Shares {
			p.Shares[i] = v
		}
	}
	apply := func(dst *float64, v float64) {
		if v > 0 {
			*dst = v
		}
	}
	apply(&p.GlobalShare, row.GlobalShare)
	apply(&p.IndShare, row.IndShare)
	apply(&p.KpProtect, row.KpProtect)
	apply(&p.KNew, row.KNew)
	apply(&p.KMid, row.KMid)
	apply(&p.KTop, row.KTop)
	apply(&p.TopRating, row.TopRating)
	apply(&p.StepCap, row.StepCap)
	apply(&p.Scale, row.Scale)
	apply(&p.InitRating, row.InitRating)
	if row.NewGames > 0 {
		p.NewGames = row.NewGames
	}
	// v7.0 段：Shares8 / PRelative / Lam / FloorTop / FloorSlack / Engine。
	if len(row.Shares8) == 8 {
		for i, v := range row.Shares8 {
			p.Shares8[i] = v
		}
	}
	apply(&p.PRelative, row.PRelative)
	apply(&p.Lam, row.Lam)
	if row.FloorTop > 0 {
		p.FloorTop = row.FloorTop
	}
	if row.FloorSlack > 0 {
		p.FloorSlack = row.FloorSlack
	}
	p.Engine = row.Engine
	return p
}

// loadEloParams 读单行表转引擎参数；没行就用 R4 默认值。
func loadEloParams(tx *gorm.DB) scoring.EloParams {
	var row model.EloSetting
	if err := tx.Where("id = 1").First(&row).Error; err != nil {
		return scoring.DefaultEloParams()
	}
	return eloParamsFrom(row)
}

// EloSettings 后台参数页读当前行。
func (s *Service) EloSettings() model.EloSetting {
	var row model.EloSetting
	if err := s.DB.Where("id = 1").First(&row).Error; err != nil {
		def := scoring.DefaultEloParams()
		shares := make([]float64, 7)
		for i, v := range def.Shares {
			shares[i] = v
		}
		shares8 := make([]float64, 8)
		for i, v := range def.Shares8 {
			shares8[i] = v
		}
		return model.EloSetting{ID: 1, Shares: shares, GlobalShare: def.GlobalShare, IndShare: def.IndShare,
			KpProtect: def.KpProtect, KNew: def.KNew, KMid: def.KMid, KTop: def.KTop, NewGames: def.NewGames,
			TopRating: def.TopRating, StepCap: def.StepCap, Scale: def.Scale, InitRating: def.InitRating,
			Engine: def.Engine, Shares8: shares8, PRelative: def.PRelative, Lam: def.Lam,
			FloorTop: def.FloorTop, FloorSlack: def.FloorSlack}
	}
	return row
}

// EloParams 重算链路用：读参数表转引擎系数。
func (s *Service) EloParams() scoring.EloParams {
	return loadEloParams(s.DB)
}

// EloSettingsInput 是参数页保存的载荷。
type EloSettingsInput struct {
	Shares      []float64 `json:"shares"`
	GlobalShare float64   `json:"globalShare"`
	IndShare    float64   `json:"indShare"`
	KpProtect   float64   `json:"kpProtect"`
	KNew        float64   `json:"kNew"`
	KMid        float64   `json:"kMid"`
	KTop        float64   `json:"kTop"`
	NewGames    int       `json:"newGames"`
	TopRating   float64   `json:"topRating"`
	StepCap     float64   `json:"stepCap"`
	Scale       float64   `json:"scale"`
	InitRating  float64   `json:"initRating"`
	// v7.0 段。
	Engine     string    `json:"engine"`
	Shares8    []float64 `json:"shares8"`
	PRelative  float64   `json:"pRelative"`
	Lam        float64   `json:"lam"`
	FloorTop   int       `json:"floorTop"`
	FloorSlack int       `json:"floorSlack"`
}

// SaveEloSettings 校验后 upsert 单行表。权重合计必须 100（允许 0.01 浮点误差），
// 比例 0 到 1，其余正数上限见各条报错。
func (s *Service) SaveEloSettings(actor *model.User, in EloSettingsInput) (model.EloSetting, error) {
	if err := s.RequirePermissionForUser(actor, PermEloManage); err != nil {
		return model.EloSetting{}, err
	}
	if len(in.Shares) != 7 {
		return model.EloSetting{}, BadRequest("数据权重要正好七项：击杀 / 伤害 / 击倒 / 助攻 / 复活 / 生存 / KP")
	}
	sum := 0.0
	for _, v := range in.Shares {
		if math.IsNaN(v) || v < 0 || v > 100 {
			return model.EloSetting{}, BadRequest("数据权重需为 0 到 100 的百分数")
		}
		sum += v
	}
	if math.Abs(sum-100) > 0.01 {
		return model.EloSetting{}, BadRequest("七项数据权重合计须为 100，当前 %s", ftoa(sum))
	}
	ratio := func(v float64, what string) error {
		if math.IsNaN(v) || v <= 0 || v > 1 {
			return BadRequest("%s 需为 0 到 1 之间的比例", what)
		}
		return nil
	}
	if err := ratio(in.GlobalShare, "全场分位权重"); err != nil {
		return model.EloSetting{}, err
	}
	if err := ratio(in.IndShare, "个人项权重"); err != nil {
		return model.EloSetting{}, err
	}
	positive := func(v float64, cap float64, what string) error {
		if math.IsNaN(v) || v <= 0 || v > cap {
			return BadRequest("%s 需为 0 到 %g 之间的正数", what, cap)
		}
		return nil
	}
	for _, c := range []struct {
		v   float64
		cap float64
		w   string
	}{{in.KpProtect, 1000, "KP 保护分母"}, {in.KNew, 500, "新选手 K"}, {in.KMid, 500, "中段 K"}, {in.KTop, 500, "顶段 K"},
		{in.TopRating, 10000, "顶段分数线"}, {in.StepCap, 10000, "步长上限"}, {in.Scale, 10000, "量表尺度"}, {in.InitRating, 10000, "起始分"}} {
		if err := positive(c.v, c.cap, c.w); err != nil {
			return model.EloSetting{}, err
		}
	}
	if in.NewGames <= 0 || in.NewGames > 10000 {
		return model.EloSetting{}, BadRequest("新选手局数阈值需为 1 到 10000 的整数")
	}
	// v7.0 段校验。
	if in.Engine != "" && in.Engine != "r4" && in.Engine != "v7" {
		return model.EloSetting{}, BadRequest("结算引擎需为 r4 或 v7")
	}
	if len(in.Shares8) != 8 {
		return model.EloSetting{}, BadRequest("八列数据权重要正好八项：击杀 / KP / 净伤害 / 伤害 / 助攻 / 击倒 / 存活 / 救助")
	}
	sum8 := 0.0
	for _, v := range in.Shares8 {
		if math.IsNaN(v) || v < 0 || v > 100 {
			return model.EloSetting{}, BadRequest("八列数据权重需为 0 到 100 的百分数")
		}
		sum8 += v
	}
	if math.Abs(sum8-100) > 0.01 {
		return model.EloSetting{}, BadRequest("八列数据权重合计须为 100，当前 %s", ftoa(sum8))
	}
	if err := ratio(in.PRelative, "队内对比占比"); err != nil {
		return model.EloSetting{}, err
	}
	if err := ratio(in.Lam, "表现部分权重"); err != nil {
		return model.EloSetting{}, err
	}
	if in.FloorTop < 1 || in.FloorTop > 20 {
		return model.EloSetting{}, BadRequest("保底队伍数需为 1 到 20 的整数")
	}
	if in.FloorSlack < 0 || in.FloorSlack > 19 {
		return model.EloSetting{}, BadRequest("最终序位放宽量需为 0 到 19 的整数")
	}
	row := model.EloSetting{ID: 1, Shares: in.Shares, GlobalShare: in.GlobalShare, IndShare: in.IndShare,
		KpProtect: in.KpProtect, KNew: in.KNew, KMid: in.KMid, KTop: in.KTop, NewGames: in.NewGames,
		TopRating: in.TopRating, StepCap: in.StepCap, Scale: in.Scale, InitRating: in.InitRating,
		Engine: in.Engine, Shares8: in.Shares8, PRelative: in.PRelative, Lam: in.Lam,
		FloorTop: in.FloorTop, FloorSlack: in.FloorSlack,
		UpdatedAt: time.Now().UTC(), UpdatedBy: idOf(actor)}
	if err := s.DB.Save(&row).Error; err != nil {
		return model.EloSetting{}, ErrFromDB(err, "保存 ELO 参数失败")
	}
	s.RecordAudit(actor, "elo.settings", "elo", "", "ELO 参数：引擎 "+in.Engine+"，权重 "+floatList(in.Shares)+
		"，八列 "+floatList(in.Shares8)+"，全场分位 "+ftoa(in.GlobalShare)+
		"，个人项 "+ftoa(in.IndShare)+"，K "+ftoa(in.KNew)+"/"+ftoa(in.KMid)+"/"+ftoa(in.KTop)+
		"，步长上限 "+ftoa(in.StepCap)+"，量表 "+ftoa(in.Scale))
	return row, nil
}

// EloRebuild 把全部 ELO 从头重算一遍：切引擎、改参数、怀疑分数不对的时候用。
// 引擎是「从头算到尾」的，重算一次就是全量换血，已落库的流水跟着重建。
func (s *Service) EloRebuild(actor *model.User) error {
	if err := s.RequirePermissionForUser(actor, PermEloManage); err != nil {
		return err
	}
	if err := s.DB.Transaction(rebuildElo); err != nil {
		return ErrFromDB(err, "重算 ELO 失败")
	}
	s.InvalidatePoints()
	s.RecordAudit(actor, "elo.rebuild", "elo", "", "重算全部 ELO（引擎 "+s.EloParams().Engine+"）")
	return nil
}

func floatList(v []float64) string {
	parts := make([]string, 0, len(v))
	for _, n := range v {
		parts = append(parts, ftoa(n))
	}
	return strings.Join(parts, "/")
}
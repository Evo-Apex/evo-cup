package service

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/model"
)

const (
	maxRewardItems    = 20
	maxRewardNameLen  = 40
	maxRewardQuantity = 9999
	maxRewardAmount   = 1_000_000
)

// rewardTypeOrDefault 老赛事没有这一列，空值按「没有奖励」算。
func rewardTypeOrDefault(t model.RewardType) model.RewardType {
	if t == "" {
		return model.RewardTypeNone
	}
	return t
}

// defaultRewardType 波 P130.1：EP 默认开启——新建大逃杀赛事没填奖励方式时默认
// evo_points（结算仍然人工确认，只是建场不用再勾一次）。娱乐 / 竞技场不支持 EP，
// 保持老默认。只管创建路径；老赛事的展示兜底走 rewardTypeOrDefault，互不影响。
func defaultRewardType(rawType string, mode model.TournamentMode) string {
	if strings.TrimSpace(rawType) == "" && mode == model.ModeBattleRoyale {
		return string(model.RewardTypeEvoPoints)
	}
	return rawType
}

// 只有大逃杀能使用逐局 Overstat 赛果结算 EP，不能先承诺无法发放的奖励。
func validateRewardMode(mode model.TournamentMode, reward model.RewardType) error {
	if reward == model.RewardTypeEvoPoints && mode != model.ModeBattleRoyale {
		return BadRequest("EP 奖励仅支持大逃杀，请更换比赛模式或选择其他奖励")
	}
	return nil
}

// rewardsOrEmpty 保证接口永远返回数组，不返回 null。
func rewardsOrEmpty(list model.RewardList) []model.RewardItem {
	if list == nil {
		return []model.RewardItem{}
	}
	return list
}

// normalizeRewards 校验并整理一场赛事的奖励：去掉用不到的字段，按名次排好，MVP 放最后。
// 「无」和「EP」不写自定义奖品明细，带了也丢掉。
func normalizeRewards(rawType string, items []model.RewardItem, maxTeams int) (model.RewardType, model.RewardList, error) {
	rewardType := rewardTypeOrDefault(model.RewardType(strings.TrimSpace(rawType)))
	switch rewardType {
	case model.RewardTypeNone, model.RewardTypeEvoPoints:
		return rewardType, model.RewardList{}, nil
	case model.RewardTypeCustom:
	default:
		return "", nil, BadRequest("未知奖励方式（可选 none / evo_points / custom）")
	}
	if len(items) == 0 {
		return "", nil, BadRequest("请至少填写一行奖励")
	}
	if len(items) > maxRewardItems {
		return "", nil, BadRequest("奖励最多写 %d 行", maxRewardItems)
	}
	list := make(model.RewardList, 0, len(items))
	for i, item := range items {
		clean, err := normalizeRewardItem(item, maxTeams)
		if err != nil {
			return "", nil, BadRequest("奖励第 %d 行：%s", i+1, err.Error())
		}
		list = append(list, clean)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if (a.Target == model.RewardTargetMVP) != (b.Target == model.RewardTargetMVP) {
			return b.Target == model.RewardTargetMVP
		}
		if a.RankFrom != b.RankFrom {
			return a.RankFrom < b.RankFrom
		}
		return a.RankTo < b.RankTo
	})
	return rewardType, list, nil
}

func normalizeRewardItem(item model.RewardItem, maxTeams int) (model.RewardItem, error) {
	out := model.RewardItem{Target: item.Target, Kind: item.Kind}
	switch item.Target {
	case model.RewardTargetRank:
		out.RankFrom, out.RankTo = item.RankFrom, item.RankTo
		if out.RankTo == 0 {
			out.RankTo = out.RankFrom
		}
		if out.RankFrom < 1 || out.RankTo < out.RankFrom {
			return out, BadRequest("名次填得不对")
		}
		if out.RankTo > maxTeams {
			return out, BadRequest("名次不能超过队伍上限 %d", maxTeams)
		}
	case model.RewardTargetMVP:
	default:
		return out, BadRequest("请选择发给哪个名次或 MVP")
	}
	switch item.Kind {
	case model.RewardKindItem:
		out.Name = strings.TrimSpace(item.Name)
		if out.Name == "" {
			return out, BadRequest("请填写奖品名称")
		}
		if len([]rune(out.Name)) > maxRewardNameLen {
			return out, BadRequest("奖品名称最多 %d 个字", maxRewardNameLen)
		}
		out.Quantity = item.Quantity
		if out.Quantity < 1 || out.Quantity > maxRewardQuantity {
			return out, BadRequest("奖品数量需在 1-%d 之间", maxRewardQuantity)
		}
	case model.RewardKindCash:
		out.Amount = item.Amount
		if out.Amount < 1 || out.Amount > maxRewardAmount {
			return out, BadRequest("现金金额需在 1-%d 元之间", maxRewardAmount)
		}
	default:
		return out, BadRequest("请选择奖品或现金")
	}
	return out, nil
}

// rewardUpdates 算出修改赛事时奖励两列要写什么；nextMaxTeams 是这次修改之后的队伍上限。
// 没有实际变化就不写。
// 波 P137：开赛后管理字段不再硬锁——2026-12-16 那把「开赛后不能再改」的锁拆了
// （EP 结算在赛后发放，锁堵过结算页「设为 EP 奖励」的路；P130.3 开过类型豁免，
// 维护者最终裁定：都应该能改）。校验照旧：奖励名次不超队伍上限、normalizeRewards
// 管名次段 / 数量 / 金额；没有实际变化照样不写。
func rewardUpdates(t *model.Tournament, patch TournamentPatch, nextMaxTeams int, now time.Time) (map[string]any, error) {
	if patch.RewardType == nil && patch.Rewards == nil {
		// 只调小了队伍上限：奖励里写到的名次不能落到上限外面。
		if nextMaxTeams < t.MaxTeams {
			for _, item := range t.Rewards {
				if item.RankTo > nextMaxTeams {
					return nil, BadRequest("奖励写到了第 %d 名，请先改奖励，再把队伍上限改成 %d", item.RankTo, nextMaxTeams)
				}
			}
		}
		return nil, nil
	}
	rawType, items := string(t.RewardType), []model.RewardItem(t.Rewards)
	if patch.RewardType != nil {
		rawType = *patch.RewardType
	}
	if patch.Rewards != nil {
		items = *patch.Rewards
	}
	rewardType, rewards, err := normalizeRewards(rawType, items, nextMaxTeams)
	if err != nil {
		return nil, err
	}
	if rewardType == rewardTypeOrDefault(t.RewardType) && slices.Equal(rewards, t.Rewards) {
		return nil, nil
	}
	return map[string]any{"reward_type": rewardType, "rewards": rewards}, nil
}

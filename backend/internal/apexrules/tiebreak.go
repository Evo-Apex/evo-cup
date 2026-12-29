package apexrules

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
)

// 每一级只比较上一级仍并列的候选。只有最后一级仍并列才允许使用抽签记录。
func decide(eligible []string, counts, series map[string]int, teams []Team) ([]string, string, error) {
	tied := most(eligible, counts)
	if len(tied) == 1 {
		return tied, "本局选用队数最多", nil
	}
	tied = most(tied, series)
	if len(tied) == 1 {
		return tied, "系列累计选用队数", nil
	}
	tied, err := byTeam(tied, teams)
	if err != nil {
		return nil, "", err
	}
	if len(tied) == 1 {
		return tied, "本局高分队选择", nil
	}
	tied, err = byStat(tied, teams, "击杀", func(p Player) *int { return p.Kills })
	if err != nil {
		return nil, "", err
	}
	if len(tied) == 1 {
		return tied, "本局英雄击杀", nil
	}
	tied, err = byStat(tied, teams, "伤害", func(p Player) *int { return p.Damage })
	if err != nil {
		return nil, "", err
	}
	return tied, "本局英雄伤害", nil
}

func most(keys []string, counts map[string]int) []string {
	high := -1
	var tied []string
	for _, k := range keys {
		if counts[k] > high {
			high = counts[k]
			tied = tied[:0]
		}
		if counts[k] == high {
			tied = append(tied, k)
		}
	}
	return tied
}

func byStat(keys []string, teams []Team, label string, value func(Player) *int) ([]string, error) {
	totals := make(map[string]int)
	for _, team := range teams {
		for _, p := range team.Players {
			if !slices.Contains(keys, p.Key) {
				continue
			}
			n := value(p)
			if n == nil {
				return nil, fmt.Errorf("破同分需要补齐 %s 的本局英雄%s", p.Key, label)
			}
			totals[p.Key] += *n
		}
	}
	return most(keys, totals), nil
}

func picked(keys []string, t Team) []string {
	var out []string
	for _, k := range keys {
		if slices.ContainsFunc(t.Players, func(p Player) bool { return p.Key == k }) {
			out = append(out, k)
		}
	}
	return out
}

// 从高分队向下，跳过没选或选齐了当前候选的队。不能拿输入顺序代替真实名次。
func byTeam(keys []string, teams []Team) ([]string, error) {
	sorted := slices.Clone(teams)
	slices.SortFunc(sorted, func(a, b Team) int {
		if a.Score != b.Score {
			return cmp.Compare(b.Score, a.Score)
		}
		return cmp.Compare(a.Place, b.Place)
	})
	for len(sorted) > 0 && len(keys) > 1 {
		n := 1
		for n < len(sorted) && sorted[n].Score == sorted[0].Score {
			n++
		}
		group := sorted[:n]
		sorted = sorted[n:]

		// 同分队有共同候选时，先看哪队都会收窄到同一集合，不必要求名次。
		common := keys
		missingPlace := false
		for _, t := range group {
			subset := picked(keys, t)
			if len(subset) > 0 && len(subset) < len(keys) {
				common = picked(common, t)
				missingPlace = missingPlace || t.Place == 0
			}
		}
		if len(common) > 0 {
			keys = common
			continue
		}
		if missingPlace {
			return nil, errors.New("破同分需要并列队伍的真实局内名次，请补齐名次或交裁判核对")
		}
		for _, t := range group {
			if subset := picked(keys, t); len(subset) > 0 {
				keys = subset
			}
		}
	}
	return keys, nil
}

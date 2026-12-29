package apexrules

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/YtMour/ApexNexus/backend/internal/model"
)

// Game 只包含有效局。Draws 以当局第几次禁用为键（从 1 起），只填裁判已记录的抽签结果。
type Game struct {
	Number int            `json:"number"`
	Teams  []Team         `json:"teams"`
	Draws  map[int]string `json:"draws,omitempty"`
}

type Team struct {
	Score   int      `json:"score"`
	Place   int      `json:"place"` // 0 表示名次缺失。
	Players []Player `json:"players"`
}

type Player struct {
	Key    string `json:"key"`
	Kills  *int   `json:"kills"` // nil 表示没有记录，不能当成零。
	Damage *int   `json:"damage"`
}

type Report struct {
	Bans     []string `json:"bans"`
	Steps    []Step   `json:"steps"`
	Warnings []string `json:"warnings"`
	CanApply bool     `json:"canApply"`
}

type Step struct {
	Game   int    `json:"game"`
	Key    string `json:"key"`
	Count  int    `json:"count"`
	Reason string `json:"reason"`
	Freed  string `json:"freed"`
}

// Calculate 按 ALGS Year 6 附录 G 从第 1 局重算下一局的禁用名单。
// https://algs.ea.com/year-6-rules.pdf#page=52
// 已禁传奇出场时保留推演结果供核对。无法判定时返回错误，禁止采用未算完的名单。
func Calculate(games []Game) (Report, error) {
	classes := make(map[string]bool)
	for _, l := range roster {
		classes[l.class] = true
	}
	if len(games) > len(roster)-len(classes) {
		return Report{}, errors.New("有效局数超出当前传奇名单能支持的范围")
	}
	report := Report{Bans: []string{}, Steps: []Step{}, Warnings: []string{}}
	series := make(map[string]int)
	for i, game := range games {
		if game.Number != i+1 {
			return Report{}, fmt.Errorf("需要从第 1 局开始按有效局连续排列，第 %d 局编号不符", i+1)
		}
		if err := report.addGame(game, series); err != nil {
			return Report{}, fmt.Errorf("第 %d 局 · %w", game.Number, err)
		}
	}
	report.CanApply = len(report.Warnings) == 0
	return report, nil
}

func (r *Report) addGame(game Game, series map[string]int) error {
	counts, err := tally(game.Teams)
	if err != nil {
		return err
	}
	for key, n := range counts {
		series[key] += n
	}
	for _, key := range r.Bans {
		if n := counts[key]; n > 0 {
			l, _ := model.LegendByKey(key)
			r.Warnings = append(r.Warnings, fmt.Sprintf("第 %d 局有 %d 队用了按前局应禁的%s。", game.Number, n, l.Name))
		}
	}
	// 只从开局时可选且本局实际使用的传奇中选择，刚解禁的传奇不能立刻被补禁。
	eligible := make([]string, 0, len(counts))
	for key := range counts {
		if !slices.Contains(r.Bans, key) {
			eligible = append(eligible, key)
		}
	}
	slices.Sort(eligible)
	drawsUsed := 0
	for index := 1; ; index++ {
		if len(eligible) == 0 {
			if index == 1 {
				return errors.New("所有出场英雄均已被前局禁用，请交裁判核对")
			}
			return errors.New("缺少可用于补禁的有效选择，请交裁判核对")
		}
		tied, reason, err := decide(eligible, counts, series, game.Teams)
		if err != nil {
			return err
		}
		key := tied[0]
		if len(tied) > 1 {
			key = game.Draws[index]
			if !slices.Contains(tied, key) {
				return fmt.Errorf("第 %d 次禁用仍然并列，请核对裁判抽签记录，候选为 %s", index, strings.Join(tied, "、"))
			}
			drawsUsed++
			reason = "同分抽签"
		}
		r.Bans = append(r.Bans, key)
		freed := r.freeOldest(roster[key].class)
		r.Steps = append(r.Steps, Step{Game: game.Number, Key: key, Count: counts[key], Reason: reason, Freed: freed})
		if freed == "" {
			break
		}
		i := slices.Index(eligible, key)
		eligible = slices.Delete(eligible, i, i+1)
	}
	if drawsUsed != len(game.Draws) {
		return errors.New("抽签记录与本局需要抽签的禁用次序不符，请交裁判核对")
	}
	return nil
}

// 该职业还有可选传奇时不解禁。否则释放最早被禁的同职业传奇，保留其余禁用的时间顺序。
func (r *Report) freeOldest(class string) string {
	for key, l := range roster {
		if l.class == class && !slices.Contains(r.Bans, key) {
			return ""
		}
	}
	i := slices.IndexFunc(r.Bans, func(key string) bool { return roster[key].class == class })
	key := r.Bans[i]
	r.Bans = slices.Delete(r.Bans, i, i+1)
	return key
}

func validCount(n int) bool { return n >= 0 && n <= 1_000_000 }

func tally(teams []Team) (map[string]int, error) {
	if len(teams) == 0 || len(teams) > 20 {
		return nil, errors.New("参赛队数量应为 1 至 20")
	}
	counts := make(map[string]int)
	places := make(map[int]bool)
	for i, t := range teams {
		if !validCount(t.Score) {
			return nil, fmt.Errorf("第 %d 队的单局分数无效", i+1)
		}
		if t.Place != 0 {
			if t.Place < 1 || t.Place > 20 || places[t.Place] {
				return nil, fmt.Errorf("第 %d 队的局内名次重复或超出范围", i+1)
			}
			places[t.Place] = true
		}
		if len(t.Players) == 0 || len(t.Players) > 3 {
			return nil, fmt.Errorf("第 %d 队需要 1 至 3 条选手记录", i+1)
		}
		used := make(map[string]bool)
		for _, p := range t.Players {
			if _, ok := roster[p.Key]; !ok {
				return nil, fmt.Errorf("第 %d 队存在未识别的英雄，请核对当季名单", i+1)
			}
			if used[p.Key] {
				return nil, fmt.Errorf("第 %d 队同局重复选择相同英雄，请检查重复记录", i+1)
			}
			if p.Kills != nil && !validCount(*p.Kills) || p.Damage != nil && !validCount(*p.Damage) {
				return nil, fmt.Errorf("第 %d 队的英雄击杀或伤害超出范围", i+1)
			}
			used[p.Key] = true
			counts[p.Key]++
		}
	}
	return counts, nil
}

package service

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"sort"
	"strings"
)

//go:embed all:assets/pro-match
var proMatchAssets embed.FS

// ProCardFS 暴露内嵌的 pro-match 素材根：profiles.json、城市背景与 portraits/。
// 波 P137：素材随仓库走、编进二进制——不挂宿主目录、不要 PRO_MATCH_DIR。
// 素材没内嵌时返回 nil，选手档案照常显示。
func ProCardFS() fs.FS {
	sub, err := fs.Sub(proMatchAssets, "assets/pro-match")
	if err != nil {
		return nil
	}
	return sub
}

// 五项的顺序固定：局均伤害、前五率、局均击杀、局均助攻、击杀参与率。
// 原始百分数用 0–100，各站独立计算的分位用 0–1。
type proMetrics [5]float64

// 不能让 JSON 解码器把短数组或 null 自动补成 0，真实的 0 要保留。
func (m *proMetrics) UnmarshalJSON(data []byte) error {
	var values []*float64
	if err := json.Unmarshal(data, &values); err != nil || len(values) != len(m) {
		return errors.New("职业模板需要五项指标")
	}
	for i, v := range values {
		if v == nil || *v < 0 || ((i == 1 || i == 4) && *v > 100) {
			return errors.New("职业模板指标超出范围")
		}
		m[i] = *v
	}
	return nil
}

type ProMatch struct {
	Games      int            `json:"games"`
	Values     proMetrics     `json:"values"`
	Candidates []proCandidate `json:"candidates"`
}

type proCandidate struct {
	Athlete     int         `json:"athlete"`
	Name        string      `json:"name"`
	Tag         string      `json:"tag"`
	City        string      `json:"city"`
	Games       int         `json:"games"`
	HasPortrait bool        `json:"hasPortrait"`
	Values      *proMetrics `json:"values"`
	Yours       proMetrics  `json:"yours"`
	Percentiles proMetrics  `json:"percentiles"`
	Score       float64     `json:"score"`
}

type proEvent struct {
	City    string         `json:"city"`
	Players []proCandidate `json:"players"`
	ordered [5][]float64
}

func loadProEvents(root fs.FS) []proEvent {
	if root == nil {
		return nil
	}
	events, err := readProEvents(root)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("职业模板不可用，保留常规选手档案：%v", err)
		}
		return nil
	}
	return events
}

func readProEvents(root fs.FS) ([]proEvent, error) {
	file, err := root.Open("profiles.json")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	var events []proEvent
	if len(data) > limit || json.Unmarshal(data, &events) != nil || len(events) == 0 {
		return nil, errors.New("profiles.json 超出大小限制或格式不正确")
	}
	cities := map[string]bool{"SAPPORO": true, "PARIS": true, "LAS VEGAS": true}
	for i := range events {
		event := &events[i]
		if !cities[event.City] || len(event.Players) < 2 {
			return nil, errors.New("赛事城市未知、重复或缺少选手")
		}
		delete(cities, event.City)
		seen := make(map[int]bool)
		for j := range event.Players {
			p := &event.Players[j]
			if p.Athlete <= 0 || p.Athlete > 999999999 || seen[p.Athlete] || p.Games <= 0 ||
				p.Values == nil || strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Tag) == "" {
				return nil, errors.New("选手资料不完整或同一站重复出场")
			}
			seen[p.Athlete] = true
			p.City = event.City
			info, err := fs.Stat(root, fmt.Sprintf("portraits/%d.webp", p.Athlete))
			p.HasPortrait = err == nil && info.Mode().IsRegular() && info.Size() > 0
			for k, value := range p.Values {
				event.ordered[k] = append(event.ordered[k], value)
			}
		}
		for _, column := range event.ordered {
			sort.Float64s(column)
		}
		for j := range event.Players {
			p := &event.Players[j]
			p.Percentiles = event.ranks(*p.Values)
		}
	}
	return events, nil
}

// 同值取平均名次，落在两个样本之间时取中点。每站至少两人。
func (event *proEvent) ranks(values proMetrics) (result proMetrics) {
	for i, value := range values {
		column := event.ordered[i]
		left := sort.SearchFloat64s(column, value)
		right := sort.Search(len(column), func(j int) bool { return column[j] > value })
		rank := float64(left+right-1) / float64(2*len(column)-2)
		result[i] = max(0, min(1, rank))
	}
	return result
}

func matchPros(events []proEvent, games int, values proMetrics) *ProMatch {
	var ranked []proCandidate
	for i := range events {
		yours := events[i].ranks(values)
		for _, p := range events[i].Players {
			p.Yours = yours
			var distance float64
			for j, rank := range yours {
				delta := rank - p.Percentiles[j]
				distance += delta * delta * 0.2
			}
			p.Score = 100 * (1 - math.Sqrt(distance))
			ranked = append(ranked, p)
		}
	}
	// 同一人转队、改名仍只保留最接近的一站。严格同分时沿用模板顺序。
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].Score > ranked[j].Score })
	result := &ProMatch{Games: games, Values: values}
	seen := make(map[int]bool)
	for _, p := range ranked {
		if !seen[p.Athlete] {
			seen[p.Athlete] = true
			result.Candidates = append(result.Candidates, p)
			if len(result.Candidates) == 5 {
				break
			}
		}
	}
	return result
}

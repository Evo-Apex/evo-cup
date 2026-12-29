// Package apexrules 提供 Apex 自定义房间的地图、落点及 ALGS 传奇禁用规则。
package apexrules

import (
	"cmp"
	"slices"

	"github.com/YtMour/ApexNexus/backend/internal/model"
)

// Map 的 ID 用于站内底图，Playlist 用于房间设置。电力区昼夜共用底图，配置按 Playlist 分开。
type Map struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Playlist string `json:"playlist"`
	Spots    []Spot `json:"spots"`
}

type Spot struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	EN     string  `json:"en"`
	Number int     `json:"number"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
}

var playlists = []Map{
	{ID: "worlds-edge", Name: "世界尽头", Playlist: "des_new_spawn_pm"},
	{ID: "storm-point", Name: "风暴点", Playlist: "tropic_new_spawn_pm"},
	{ID: "olympus", Name: "奥林匹斯", Playlist: "oly_new_spawn_pm"},
	{ID: "edistrict", Name: "电力区 · 白天", Playlist: "district_new_spawn_pm"},
	{ID: "edistrict", Name: "电力区 · 黑夜", Playlist: "district_night_new_spawn_pm"},
}

// 参考编号来自四张 Overstat 选点图。游戏回读只含编号，不能据此确认实际降落位置。
// 每张图按站内落点 ID 查号，站内名单变动时不能依赖数组位置。
var spawnRefs = map[string]map[string]struct {
	number int
	en     string
}{
	"worlds-edge": {
		"skyhook-east": {1, "East Skyhook"},
		"skyhook-west": {2, "West Skyhook"},
		"countdown":    {3, "Countdown"},
		"fissure":      {4, "Fissure"},
		"big-maude":    {5, "Big Maude"},
		"mirage":       {6, "Mirage"},
		"staging":      {7, "Staging"},
		"thermal":      {8, "Thermal"},
		"harvester":    {9, "Harvester"},
		"tree":         {10, "Tree Settlement"},
		"sorting":      {11, "Sorting Factory"},
		"launch-site":  {12, "Launch Site"},
		"dome":         {13, "Dome"},
		"stacks":       {14, "Stacks"},
		"geyser":       {15, "Geyser"},
		"fragment":     {16, "Frag East"},
		"monument":     {17, "Monument"},
		"war-camp":     {18, "War Camp"},
		"epicenter":    {19, "Epicenter"},
		"east-village": {20, "East Village"},
		"overlook":     {21, "Overlook"},
	},
	"storm-point": {
		"checkpoint":       {1, "Checkpoint"},
		"ferrari":          {2, "Ferrari"},
		"north-pad":        {3, "North Pad"},
		"downed-beast":     {4, "Downed Beast"},
		"mill":             {5, "Mills"},
		"bean":             {6, "Bean"},
		"cenote":           {7, "Cenote"},
		"barometer":        {8, "Barometer"},
		"ceto":             {9, "Ceto Station"},
		"cascades":         {10, "Cascades"},
		"command":          {11, "Command Center"},
		"wall":             {12, "Wall"},
		"zeus":             {13, "Zeus Station"},
		"lightning-rod":    {14, "Lightning Rod"},
		"cliffside":        {15, "Cliffside"},
		"storm-catcher":    {16, "Storm Catcher"},
		"launch-pad":       {17, "Launch Pad"},
		"devastated-coast": {18, "Devastated Coast"},
		"echo-hq":          {19, "Echo HQ"},
		"coastal-camp":     {20, "Coastal Camp"},
		"pylon":            {21, "Pylon"},
		"jurassic":         {22, "Jurassic"},
		"mountain-lift":    {23, "Mountain Lift"},
	},
	"olympus": {
		"carrier":        {1, "Carrier"},
		"stabilizer":     {2, "Stabilizer"},
		"rift":           {3, "Rift"},
		"oasis":          {4, "Oasis"},
		"fight-night":    {5, "Fight Night"},
		"power-grid":     {6, "Power Grid"},
		"turbine":        {7, "Turbine"},
		"gravity-engine": {8, "Gravity Engine"},
		"gardens":        {9, "Gardens"},
		"clinic":         {10, "Clinic"},
		"estates":        {11, "Estates"},
		"hammond":        {12, "Hammond Labs"},
		"grow-towers":    {13, "Grow Towers"},
		"dockyard":       {14, "Dockyard"},
		"terminal":       {15, "Terminal"},
		"hydroponics":    {16, "Hydroponics"},
		"phase-driver":   {17, "Phase Driver"},
		"solar-array":    {18, "Solar Array"},
		"somers":         {19, "Somers University"},
		"bonsai":         {20, "Bonsai Plaza"},
		"icarus":         {21, "Icarus"},
		"elysium":        {22, "Elysium"},
	},
	"edistrict": {
		"resort":        {1, "Resort"},
		"lotus":         {2, "Lotus"},
		"dam":           {3, "Dam"},
		"boardwalk":     {4, "Boardwalk"},
		"city-hall":     {5, "City Hall"},
		"riverside":     {6, "Riverside"},
		"galleria":      {7, "Galleria"},
		"angels-atrium": {8, "Angels Atrium"},
		"heights":       {9, "Heights"},
		"blossom":       {10, "Blossom"},
		"neon-square":   {11, "Neon Square"},
		"energy-bank":   {12, "E-Bank"},
		"slums":         {13, "Slums"},
		"stadium":       {14, "Stadium"},
		"street-market": {15, "Street Market"},
		"viaduct":       {16, "Viaduct"},
		"draft-point":   {17, "Draft Point"},
		"shipyard":      {18, "Shipyard"},
		"old-town":      {19, "Old Town"},
		"humbert":       {20, "Humbert Labs"},
	},
}

func mapSpots(site model.LandingMap) []Spot {
	refs := spawnRefs[site.ID]
	if len(refs) != len(site.Spots) {
		return nil
	}
	spots := make([]Spot, 0, len(refs))
	seen := make([]bool, len(refs)+1)
	for _, point := range site.Spots {
		ref := refs[point.ID]
		if ref.number < 1 || ref.number > len(refs) || seen[ref.number] {
			return nil
		}
		seen[ref.number] = true
		spots = append(spots, Spot{
			ID: point.ID, Name: point.Name, EN: ref.en, Number: ref.number, X: point.X, Y: point.Y,
		})
	}
	slices.SortFunc(spots, func(a, b Spot) int { return cmp.Compare(a.Number, b.Number) })
	return spots
}

// FindMap 只接受已核对的实机代号。站内名单和编号表不匹配时整张图不可用。
func FindMap(playlist string) (Map, bool) {
	for _, m := range playlists {
		if m.Playlist != playlist {
			continue
		}
		if site := model.LandingMapByID(m.ID); site != nil {
			m.Spots = mapSpots(*site)
			if len(m.Spots) > 0 {
				return m, true
			}
		}
		break
	}
	return Map{}, false
}

// Maps 返回可配置的实机模式，每个模式有独立的落点副本。
func Maps() []Map {
	out := make([]Map, 0, len(playlists))
	for _, m := range playlists {
		if item, ok := FindMap(m.Playlist); ok {
			out = append(out, item)
		}
	}
	return out
}

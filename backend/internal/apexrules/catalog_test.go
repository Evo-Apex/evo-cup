package apexrules

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/YtMour/ApexNexus/backend/internal/model"
)

func TestMapsMatchSiteAndReference(t *testing.T) {
	want := map[string]string{
		"worlds-edge": "1:skyhook-east 2:skyhook-west 3:countdown 4:fissure 5:big-maude 6:mirage 7:staging 8:thermal 9:harvester 10:tree 11:sorting 12:launch-site 13:dome 14:stacks 15:geyser 16:fragment 17:monument 18:war-camp 19:epicenter 20:east-village 21:overlook",
		"storm-point": "1:checkpoint 2:ferrari 3:north-pad 4:downed-beast 5:mill 6:bean 7:cenote 8:barometer 9:ceto 10:cascades 11:command 12:wall 13:zeus 14:lightning-rod 15:cliffside 16:storm-catcher 17:launch-pad 18:devastated-coast 19:echo-hq 20:coastal-camp 21:pylon 22:jurassic 23:mountain-lift",
		"olympus":     "1:carrier 2:stabilizer 3:rift 4:oasis 5:fight-night 6:power-grid 7:turbine 8:gravity-engine 9:gardens 10:clinic 11:estates 12:hammond 13:grow-towers 14:dockyard 15:terminal 16:hydroponics 17:phase-driver 18:solar-array 19:somers 20:bonsai 21:icarus 22:elysium",
		"edistrict":   "1:resort 2:lotus 3:dam 4:boardwalk 5:city-hall 6:riverside 7:galleria 8:angels-atrium 9:heights 10:blossom 11:neon-square 12:energy-bank 13:slums 14:stadium 15:street-market 16:viaduct 17:draft-point 18:shipyard 19:old-town 20:humbert",
	}
	modes := map[string]string{
		"des_new_spawn_pm":            "worlds-edge",
		"tropic_new_spawn_pm":         "storm-point",
		"oly_new_spawn_pm":            "olympus",
		"district_new_spawn_pm":       "edistrict",
		"district_night_new_spawn_pm": "edistrict",
	}
	all := Maps()
	if len(all) != len(modes) || len(spawnRefs) != len(want) {
		t.Fatalf("地图或模式数不符，%d / %d", len(spawnRefs), len(all))
	}
	for _, m := range all {
		if m.ID != modes[m.Playlist] || m.Name == "" {
			t.Fatalf("模式与地图不匹配 %q / %q", m.Playlist, m.ID)
		}
		delete(modes, m.Playlist)
		site := model.LandingMapByID(m.ID)
		if site == nil || len(site.Spots) != len(m.Spots) {
			t.Fatalf("%s 与网站落点表不符", m.ID)
		}
		var refs []string
		for _, p := range m.Spots {
			i := slices.IndexFunc(site.Spots, func(s model.LandingSpot) bool { return s.ID == p.ID })
			if i < 0 || p.Name != site.Spots[i].Name || p.X != site.Spots[i].X || p.Y != site.Spots[i].Y || p.EN == "" {
				t.Fatalf("%s 的落点与网站不一致 %+v", m.ID, p)
			}
			refs = append(refs, fmt.Sprintf("%d:%s", p.Number, p.ID))
		}
		if strings.Join(refs, " ") != want[m.ID] {
			t.Fatalf("%s 编号与参考图不符 %v", m.ID, refs)
		}
		// 模拟网站按名称重新排序，不改变任何落点编号。
		reordered := model.LandingMap{ID: m.ID, Spots: slices.Clone(site.Spots)}
		slices.Reverse(reordered.Spots)
		if !slices.Equal(mapSpots(reordered), m.Spots) {
			t.Fatalf("%s 编号依赖网站顺序", m.ID)
		}
		reordered.Spots[0] = reordered.Spots[1]
		if mapSpots(reordered) != nil {
			t.Fatal("重复落点应停用该地图")
		}
		reordered.Spots[0].ID = "unknown"
		if mapSpots(reordered) != nil || mapSpots(model.LandingMap{ID: m.ID}) != nil {
			t.Fatal("落点表不完整应停用该地图")
		}
	}
}

func TestMapModesIndependent(t *testing.T) {
	for _, raw := range []string{"", "SIM_STORM", "edistrict", "unknown", "TROPIC_NEW_SPAWN_PM"} {
		if _, ok := FindMap(raw); ok {
			t.Fatalf("不应接受模式 %q", raw)
		}
	}
	day, ok := FindMap("district_new_spawn_pm")
	night, okNight := FindMap("district_night_new_spawn_pm")
	if !ok || !okNight || !strings.Contains(day.Name, "白天") || !strings.Contains(night.Name, "黑夜") || !slices.Equal(day.Spots, night.Spots) {
		t.Fatal("电力区昼夜模式应共享参考编号并可区分")
	}
	day.Spots[0].Number = -1
	again, _ := FindMap(day.Playlist)
	if !slices.Equal(night.Spots, again.Spots) || night.Spots[0].Number != 1 {
		t.Fatal("电力区昼夜模式不应互相影响")
	}
}

func TestLegendCatalog(t *testing.T) {
	legends, site := Legends(), model.Legends()
	if len(legends) != 28 || len(site) != len(legends) || len(roster) != len(site) {
		t.Fatalf("请核对当季名单，规则 %d / 网站 %d", len(legends), len(site))
	}
	classes := map[string]int{"突击": 5, "游击": 7, "侦察": 6, "支援": 6, "控制": 4}
	for i, l := range legends {
		if l.Key != site[i].Key || l.Name != site[i].Name || l.EN == "" {
			t.Fatalf("传奇与网站不符 %+v", l)
		}
		classes[l.Class]--
		for _, raw := range []string{l.Key, l.Name, l.EN, strings.ToUpper(l.Key), " " + strings.ReplaceAll(l.Key, "_", "") + " "} {
			if got := LegendKey(raw); got != l.Key {
				t.Fatalf("%q 得到 %q，预期 %q", raw, got, l.Key)
			}
		}
	}
	for c, n := range classes {
		if n != 0 {
			t.Fatalf("职业 %s 数量不符", c)
		}
	}
	for raw, want := range map[string]string{
		"MadMaggie": "mad_maggie", "Mad-Maggie": "mad_maggie", "mad_maggie": "mad_maggie", "Mad Maggie": "mad_maggie",
		"疯玛吉": "mad_maggie", "Pathfinder": "pathfinder", "Random": "", "dummie": "", "Ash2": "", "alternative": "", "": "",
	} {
		if got := LegendKey(raw); got != want {
			t.Fatalf("%q 得到 %q，预期 %q", raw, got, want)
		}
	}
	legends[0].Name = "替换"
	if Legends()[0].Name != site[0].Name {
		t.Fatal("不应污染传奇目录")
	}
}

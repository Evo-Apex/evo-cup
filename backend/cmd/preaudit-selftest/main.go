// preaudit-selftest 拿 review-lab 的 951 张图验 Go 引擎。
//
//不碰数据库：读 phash_report.json 建 user → 双槽 URL，逐个跑 Analyze，
//跟 review-lab 三轮反标出来的结论对。图从 UPLOAD_DIR 读（sidecar 同样
// 只认 URL，两边共用扁平回退）。
//
//	$env:PREAUDIT_UPLOAD_DIR="D:\ApexNexus\.tmp\review-lab\corpus"
//	$env:REPORT="D:\ApexNexus\.tmp\review-lab\phash_report.json"
//	go run ./cmd/preaudit-selftest KNOX ikun2542 beokayyy rapeterwu
//	go run ./cmd/preaudit-selftest -all      全 650 人
//
//为什么值得单独一个二进制：引擎改一次就要跑一遍 77 人回归。走 DB 的话
//得先有 650 个用户行、图还得在容器卷里；走文件的话一台笔记本 8 分钟跑完，
//改阈值前后各跑一次就能 diff。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"github.com/YtMour/ApexNexus/backend/internal/model"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/preaudit"
)

type shot struct {
	W        int    `json:"w"`
	H        int    `json:"h"`
	Fmt      string `json:"fmt"`
	Bytes    int    `json:"bytes"`
	User     string `json:"user"`
	UID      string `json:"uid"`
	Status   string `json:"status"`
	EaID     string `json:"eaId"`
	RankTier string `json:"rankTier"`
	Slot     string `json:"slot"`
	Hash     string `json:"hash"`
}

// verdicts.json 的值是数组：第 0 位是判决（ok / bad / need），第 1 位是备注。
// 也吃 {"decision": "..."} 的对象形态，方便以后换格式。
type verdict struct {
	Decision string   `json:"decision"`
	Arr      []string `json:"-"`
}

func main() {
	var (
		all     = flag.Bool("all", false, "跑全部用户")
		limit   = flag.Int("limit", 0, "只跑前 N 个")
		jsonO   = flag.String("json", "", "把结果写成 JSON 便于 diff")
		verbose = flag.Bool("v", false, "打印 OCR 行")
	)
	flag.Parse()
	names := flag.Args()

	report := envOr("REPORT", `D:\ApexNexus\.tmp\review-lab\phash_report.json`)
	vpath := envOr("VERDICTS", `D:\ApexNexus\.tmp\review-lab\verdicts.json`)

	raw, err := os.ReadFile(report)
	if err != nil {
		log.Fatalf("读 %s: %v", report, err)
	}
	var shots map[string]shot
	if err := json.Unmarshal(raw, &shots); err != nil {
		log.Fatalf("解析: %v", err)
	}

	// 人工判决
	verdicts := map[string]string{}
	if vb, err := os.ReadFile(vpath); err == nil {
		var raw2 map[string]json.RawMessage
		if json.Unmarshal(vb, &raw2) == nil {
			for k, rv := range raw2 {
				dec := ""
				var arr []string
				if json.Unmarshal(rv, &arr) == nil {
					if len(arr) > 0 {
						dec = arr[0]
					}
				} else {
					var obj struct {
						Decision string `json:"decision"`
					}
					if json.Unmarshal(rv, &obj) == nil {
						dec = obj.Decision
					}
				}
				verdicts[strings.ToLower(k)] = dec
			}
		}
	}

	// user -> {rank, hist}
	type pair struct{ rank, hist string }
	byUser := map[string]*pair{}
	// 同时按 uid 兜一份：verdicts.json 里有的键是 uid 不是用户名
	byUID := map[string]*pair{}
	for url, s := range shots {
		u := strings.ToLower(s.User)
		if byUser[u] == nil {
			byUser[u] = &pair{}
			byUID[s.UID] = byUser[u]
		}
		if s.Slot == "rank" {
			byUser[u].rank = url
		} else {
			byUser[u].hist = url
		}
	}

	var users []string
	if *all || len(names) == 0 {
		for u := range byUser {
			users = append(users, u)
		}
		sort.Strings(users)
		if *limit > 0 && len(users) > *limit {
			users = users[:*limit]
		}
	} else {
		for _, n := range names {
			users = append(users, strings.ToLower(n))
		}
	}

	s := preaudit.LoadSettings(func(string) (string, bool) { return "", false })
	eng := preaudit.NewEngine(s)
	log.Printf("引擎 %s · OCR %s · uploads %s · %d 人", preaudit.Version, s.OCRBase, s.UploadDir, len(users))

	type out struct {
		User       string   `json:"user"`
		UID        string   `json:"uid"`
		Decision   string   `json:"verdict"`
		Tier       string   `json:"tier"`
		Conf       int      `json:"conf"`
		Dup        string   `json:"dup"`
		DupNCC     float64  `json:"dupNcc"`
		Rules      []string `json:"rules"`
		Soft       []string `json:"soft"`
		Sugg       []string `json:"sugg"`
		RankLines  int      `json:"rankLines"`
		HistLines  int      `json:"histLines"`
		RankKind   string   `json:"rankKind"`
		HistKind   string   `json:"histKind"`
		RankSeason int      `json:"rankSeason"`
		HistSeason int      `json:"histSeason"`
		Err        string   `json:"err"`
	}
	var results []out
	t0 := time.Now()
	tiers := map[string]int{}
	agree := map[string][2]int{} // tier -> [对, 总]

	for i, u := range users {
		p := byUser[u]
		if p == nil {
			continue
		}
		res, aerr := eng.Analyze(u, p.rank, p.hist)
		if aerr != nil && res == nil {
			log.Printf("  %s 失败: %v", u, aerr)
			continue
		}
		dec := verdicts[strings.ToLower(u)]
		switch dec {
		case "ok":
			dec = "approved"
		case "bad":
			dec = "rejected"
		}
		tiers[string(res.Tier)]++

		o := out{
			User: u, UID: p.rank, Decision: dec,
			Tier: string(res.Tier), Conf: res.Confidence,
			Dup: res.DupKind, DupNCC: res.DupNCC,
			Rules: res.Rules, Soft: res.SoftSignals, Sugg: res.Suggestions,
		}
		if res.RankSlot != nil {
			o.RankLines = res.RankSlot.NLines
			o.RankKind = res.RankSlot.Kind
			o.RankSeason = res.RankSlot.Season
		}
		if res.HistSlot != nil {
			o.HistLines = res.HistSlot.NLines
			o.HistKind = res.HistSlot.Kind
			o.HistSeason = res.HistSlot.Season
		}
		if aerr != nil {
			o.Err = aerr.Error()
		}
		results = append(results, o)

		// 一致率：auto/fast 应该通过，manual/look 允许驳回
		if dec != "" {
			good := (res.Tier == "auto" || res.Tier == "fast") && dec == "approved" ||
				(res.Tier == "look" || res.Tier == "manual")
			a := agree[string(res.Tier)]
			a[1]++
			if good {
				a[0]++
			}
			agree[string(res.Tier)] = a
		}
		if res.ErrorReason != "" {
			fmt.Printf("    !! %s\n", res.ErrorReason)
		}
		if *verbose {
			for _, sl := range []struct {
				name string
				s    *model.PreauditSlot
			}{{"rank", res.RankSlot}, {"hist", res.HistSlot}} {
				if sl.s == nil {
					fmt.Printf("    %s: nil\n", sl.name)
					continue
				}
				fmt.Printf("    %s: %s %dx%d 赛季=%d 模式=%q 家族=%q 排位=%v\n",
					sl.name, sl.s.Kind, sl.s.Width, sl.s.Height, sl.s.Season, sl.s.Mode, sl.s.Family, sl.s.IsRanked)
				fmt.Printf("      votes=%v\n", sl.s.Votes)
				for _, l := range sl.s.Lines {
					fmt.Printf("      | %s\n", l)
				}
			}
			fmt.Printf("    soft=%v\n", res.SoftSignals)
		}
		if (i+1)%25 == 0 || len(users) <= 40 {
			log.Printf("  [%d/%d] %-18s %-6s %3d%% %s%s", i+1, len(users), u, res.Tier, res.Confidence,
				res.DupKind, map[bool]string{true: " ✓" + dec, false: ""}[dec != ""])
		}
	}

	fmt.Println()
	fmt.Printf("用时 %s · %d 人\n\n", time.Since(t0).Round(time.Millisecond), len(results))
	fmt.Println("档位分布")
	order := []string{"auto", "fast", "look", "manual"}
	for _, t := range order {
		a := agree[t]
		pct := "—"
		if a[1] > 0 {
			pct = fmt.Sprintf("%.0f%%", float64(a[0])/float64(a[1])*100)
		}
		fmt.Printf("  %-7s %4d 人   已审 %3d   一致 %s\n", t, tiers[t], a[1], pct)
	}

	fmt.Println("\n已审用户逐条")
	for _, r := range results {
		if r.Decision == "" {
			continue
		}
		fmt.Printf("  %-18s %-6s %3d%%  人审=%-9s %s%s\n", r.User, r.Tier, r.Conf, r.Decision,
			strings.Join(r.Rules, " / "),
			map[bool]string{true: "  ← " + r.Dup, false: ""}[r.Dup != ""])
	}

	if *jsonO != "" {
		b, _ := json.MarshalIndent(results, "", "  ")
		_ = os.WriteFile(*jsonO, b, 0o644)
		fmt.Printf("\n写出 %s\n", *jsonO)
	}
	_ = filepath.Base(report)
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

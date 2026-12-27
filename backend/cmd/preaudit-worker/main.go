// preaudit-worker 是截图预审的批处理入口。
//
//	./preaudit-worker                    跑全量没算过的
//	./preaudit-worker -force             全部重算
//	./preaudit-worker -limit 30          只跑 30 个
//	./preaudit-worker -user a,b,c        指定用户
//	./preaudit-worker -loop 3600         每小时跑一轮，常驻
//	./preaudit-worker -key pa_xxx        顺手把后台用的密钥建一把
//
// 图从 UPLOAD_DIR 读（容器里挂 uploads 卷），文字走 PREAUDIT_OCR 指向的
// Python RapidOCR sidecar。sidecar 挂了不整条判死：图还在，尺寸、pHash、
// NCC 照算，只是没有文字信号，置信度低一截。
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/database"
	"github.com/YtMour/ApexNexus/backend/internal/model"
	"github.com/YtMour/ApexNexus/backend/internal/preaudit"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func main() {
	var (
		force = flag.Bool("force", false, "重算已有结果")
		limit = flag.Int("limit", 0, "只跑 N 个（0 = 不限）")
		loopy = flag.Int("loop", 0, "每 N 秒跑一轮（0 = 跑一次退出）")
		key   = flag.String("key", envOr("PREAUDIT_KEY", ""), "建一把拉取密钥")
	)
	users := flag.String("user", "", "逗号分隔的用户 id")
	flag.Parse()

	db, err := database.Open(envOr("DATABASE_URL",
		"postgres://apex:apex@localhost:48532/apexnexus?sslmode=disable"))
	if err != nil {
		log.Fatalf("连库失败: %v", err)
	}
	if err := db.AutoMigrate(model.PreauditModels()...); err != nil {
		log.Fatalf("建表失败: %v", err)
	}

	set := loadSettings(db)
	log.Printf("引擎 %s · OCR %s · uploads %s · worker %d",
		preaudit.Version, set.OCRBase, set.UploadDir, set.Workers)

	if k := strings.TrimSpace(*key); k != "" {
		if err := ensureKey(db, k); err != nil {
			log.Printf("建密钥失败: %v", err)
		} else {
			log.Printf("密钥 %s… 已就绪", k[:8])
		}
	}

	runner := preaudit.NewRunner(db)
	ids := []string(nil)
	if s := strings.TrimSpace(*users); s != "" {
		for _, p := range strings.Split(s, ",") {
			if t := strings.TrimSpace(p); t != "" {
				ids = append(ids, t)
			}
		}
	}

	tag := func() string { return time.Now().Format("15:04:05") }
	run := func(name string) {
		log.Printf("=== %s 开始 ===", name)
		rep, rerr := runner.Run(context.Background(), set, preaudit.Job{
			UserIDs: ids, Force: *force, Limit: *limit,
		}, func(d preaudit.ProgressTick) {
			mark := "  "
			if d.Dup != "" {
				mark = "!"
			}
			log.Printf("%s %-20s %-7s %3d%% %s", mark, d.User, d.Tier, d.Conf, d.Dup)
		})
		if rerr != nil {
			log.Printf("=== %s 失败: %v ===", name, rerr)
			return
		}
		st, _ := runner.Stats()
		log.Printf("=== %s 完成 %d/%d 用时 %s | 档位 %v ===",
			name, rep.Done, rep.Scanned, rep.Duration, st.ByTier)
	}

	run("首轮")
	if *loopy <= 0 {
		return
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	for {
		select {
		case <-time.After(time.Duration(*loopy) * time.Second):
			run(tag())
		case <-ch:
			log.Printf("收到退出信号")
			return
		}
	}
}

// loadSettings 读 KV 里的设置，缺的落默认值。
//
// worker 是独立进程，没有 service 层的 Service 结构（那个要 allocator 和
// events hub），所以直接查 preaudit.* 的 KV 行。
func loadSettings(db *gorm.DB) preaudit.Settings {
	var rows []model.Setting
	db.Where("key LIKE ?", "preaudit.%").Find(&rows)
	m := make(map[string]string, len(rows))
	for _, r := range rows {
		m[strings.TrimPrefix(r.Key, "preaudit.")] = r.Value
	}
	return preaudit.LoadSettings(func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	})
}

// ensureKey 幂等建密钥：同前缀已存在就不重复建。
func ensureKey(db *gorm.DB, raw string) error {
	sum := sha256hex(raw)
	var n int64
	db.Model(&model.PreauditKey{}).Where("key_hash = ?", sum).Count(&n)
	if n > 0 {
		return nil
	}
	k := model.PreauditKey{
		ID: uuid.NewString(), Name: "worker", KeyHash: sum, Prefix: raw[:8],
		Scopes: []string{"training:read", "*"}, CreatedAt: time.Now().UTC(),
	}
	return db.Create(&k).Error
}

func sha256hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func envOr(k, def string) string {
	if v := os.Getenv(k); strings.TrimSpace(v) != "" {
		return v
	}
	return def
}

// Command liveapi-fixture 只在已完成迁移的隔离测试站手动运行。正式 API 不调用此命令。
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"slices"
	"time"

	"github.com/YtMour/ApexNexus/backend/internal/database"
	"github.com/YtMour/ApexNexus/backend/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const labDatabase = "evo_cup_lab"

type seedOptions struct {
	lab   bool
	order string
	renew bool
}

func parseOptions(args []string) (seedOptions, error) {
	flags := flag.NewFlagSet("liveapi-fixture", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // 即使把敏感信息误填到命令行，也不能回显。
	lab := flags.Bool("seed-lab", false, "")
	draft := flags.Bool("seed-draft", false, "")
	order := flags.String("draft-order", model.LandingOrderSnake, "")
	renew := flags.Bool("renew-draft", false, "")
	if flags.Parse(args) != nil || flags.NArg() != 0 || *lab == *draft || (*lab && flags.NFlag() != 1) {
		return seedOptions{}, errors.New("请选择 --seed-lab 或 --seed-draft [--draft-order=straight|snake|balanced] [--renew-draft]")
	}
	if *lab {
		return seedOptions{lab: true}, nil
	}
	if _, ok := draftModes[*order]; !ok {
		return seedOptions{}, errors.New("选点顺序仅支持 straight、snake、balanced")
	}
	return seedOptions{order: *order, renew: *renew}, nil
}

func main() {
	options, err := parseOptions(os.Args[1:])
	if err != nil {
		log.Fatal(err)
	}
	raw := os.Getenv("DATABASE_URL")
	if err := guard(options.lab || options.order != "", os.Getenv("LIVEAPI_MODE"), raw); err != nil {
		log.Fatal(err)
	}
	var hashes [2]string
	if options.order != "" {
		hashes, err = captainHashes(os.Getenv)
		if err != nil {
			log.Fatal(err)
		}
	}
	created, err := seed(raw, options, hashes)
	if err != nil {
		log.Fatal(err)
	}
	if options.order != "" {
		printDraft(os.Stdout, options, created)
		return
	}
	if created {
		fmt.Println("已创建 LiveAPI 房间演练赛，20 队、80 个落点，第 2 局应禁用探路者。")
	} else {
		fmt.Println("演练赛已存在，未改动任何数据或配置。")
	}
	fmt.Println("LIVEAPI_FIXTURE_TOURNAMENT=" + tournamentID)
}

// 建连前只接受指向专用测试库的 URL，拒绝 query 覆盖数据库名或连接选项。
func guard(enabled bool, mode, raw string) error {
	if !enabled || mode != "test" {
		return errors.New("需要显式传入 --seed-lab 或 --seed-draft 并设置 LIVEAPI_MODE=test")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() == "" ||
		u.EscapedPath() != "/"+labDatabase || u.Fragment != "" {
		return errors.New("DATABASE_URL 必须指向专用 PostgreSQL 测试库 evo_cup_lab")
	}
	params, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return errors.New("测试库连接参数无效")
	}
	for name, values := range params {
		if (name != "sslmode" && name != "connect_timeout") || len(values) != 1 {
			return errors.New("测试库连接参数仅支持 sslmode 和 connect_timeout")
		}
	}
	return nil
}

func seed(raw string, options seedOptions, hashes [2]string) (bool, error) {
	db, err := database.Open(raw)
	if err != nil {
		return false, errors.New("无法连接隔离测试库，请核对 DATABASE_URL")
	}
	pool, err := db.DB()
	if err != nil {
		return false, errors.New("无法获取测试库连接池")
	}
	defer pool.Close()

	created := false
	// 先在同一事务核对实际库名并锁住入口表，避免检查和写入之间新建账号或赛事。
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	err = db.Transaction(func(tx *gorm.DB) error {
		var actual string
		if err := tx.Raw("SELECT current_database()").Scan(&actual).Error; err != nil || actual != labDatabase {
			return errors.New("实际连接的数据库不是 evo_cup_lab，已停止")
		}
		if err := tx.Exec("SET LOCAL search_path = public").Error; err != nil {
			return err
		}
		if err := tx.Exec("LOCK TABLE users, tournaments, teams IN SHARE ROW EXCLUSIVE MODE NOWAIT").Error; err != nil {
			return errors.New("测试库尚未迁移或正在写入，请在 API 完成迁移且空闲时重试")
		}
		state, err := inspect(tx)
		if err != nil {
			return err
		}
		admin, exists, err := state.check()
		if err != nil {
			return err
		}
		if options.order != "" {
			created, err = seedDraft(tx, state, admin, options, hashes, time.Now().UTC())
			return err
		}
		if exists {
			return nil
		}
		f, err := buildFixture(time.Now().UTC())
		if err != nil {
			return err
		}
		f.tournament.CreatedBy = admin
		if err := insert(tx, f); err != nil {
			return err
		}
		created = true
		return nil
	})
	return created && err == nil, err
}

type account struct {
	ID        string
	Role      model.Role
	Disabled  bool
	Active    bool
	DraftName string
}

type inventory struct {
	events []string
	teams  []string
	users  []account
}

// 只读取校验所需的标识和状态。仅对指定测试 ID 且邮箱符合演练规则的账号核对用户名。
func inspect(tx *gorm.DB) (inventory, error) {
	var state inventory
	if err := tx.Model(&model.Tournament{}).Limit(len(draftModes)+2).Pluck("id", &state.events).Error; err != nil {
		return state, err
	}
	if err := tx.Model(&model.Team{}).Limit(teamCount+len(draftCaptains)+1).Pluck("id", &state.teams).Error; err != nil {
		return state, err
	}
	ids := draftUserIDs()
	err := tx.Model(&model.User{}).
		Select(`id, role, (status = 'suspended' AND password_hash = ?) AS disabled,
			(status = 'active' AND password_hash <> ?) AS active,
			CASE WHEN id IN ? AND email = username || '@example.invalid' THEN username ELSE '' END AS draft_name`,
			lockedHash, lockedHash, ids).
		Limit(teamCount*teamSize + len(ids) + 2).Find(&state.users).Error
	return state, err
}

// 只允许空库（至多一个超级管理员）或这份种子完整存在。发现部分残留也不修补，以免覆盖场控配置。
func (s inventory) check() (admin string, exists bool, err error) {
	exists = slices.Contains(s.events, tournamentID)
	hasDraft := false
	for _, id := range s.events {
		if id == tournamentID {
			continue
		}
		if !isDraftEvent(id) {
			return "", false, errors.New("测试库中已有其他赛事，拒绝写入")
		}
		hasDraft = true
	}
	users := map[string]bool{}
	teams := map[string]bool{}
	if exists {
		for i := 1; i <= teamCount*teamSize; i++ {
			users[seedID("user", i)] = true
		}
		for i := 1; i <= teamCount; i++ {
			teams[seedID("team", i)] = true
		}
	}
	draftAccounts := map[string]int{}
	if hasDraft {
		for i, id := range draftUserIDs() {
			draftAccounts[id] = i
		}
		for i := range draftCaptains {
			teams[seedID("draft-team", i+1)] = true
		}
	}
	for _, u := range s.users {
		if i, ok := draftAccounts[u.ID]; ok {
			if !validDraftAccount(u, i) {
				return "", false, errors.New("演练队长或队员的身份状态已变化，拒绝写入")
			}
			delete(draftAccounts, u.ID)
			continue
		}
		if u.Role == model.RoleAdmin && admin == "" && !users[u.ID] {
			admin = u.ID
			continue
		}
		if !users[u.ID] || !u.Disabled || (u.Role != model.RoleCaptain && u.Role != model.RolePlayer) {
			return "", false, errors.New("发现其他用户、启用了演练账号或有多名管理员，拒绝写入")
		}
		delete(users, u.ID)
	}
	for _, id := range s.teams {
		if !teams[id] {
			return "", false, errors.New("测试库中已有其他战队，拒绝写入")
		}
		delete(teams, id)
	}
	if len(users) != 0 || len(teams) != 0 || len(draftAccounts) != 0 {
		return "", false, errors.New("演练数据不完整，已停止并保留原有配置")
	}
	return admin, exists, nil
}

func insert(tx *gorm.DB, f *fixture) error {
	return insertRows(tx, f, &f.users, &f.teams, &f.members, &f.tournament, &f.registrations,
		&f.progress, &f.spots, &f.match, &f.results, &f.picks)
}

func insertRows(tx *gorm.DB, f *fixture, groups ...any) error {
	// 不走关联的自动保存，不执行更新或冲突覆盖。任何一项失败都由外层事务回滚。
	for _, rows := range groups {
		omit := []string{clause.Associations}
		if rows == &f.tournament && f.tournament.CreatedBy == "" {
			omit = append(omit, "CreatedBy")
		}
		if err := tx.Omit(omit...).Create(rows).Error; err != nil {
			return fmt.Errorf("写入演练数据 %T 失败，已取消事务，请检查冲突或表结构", rows)
		}
	}
	return nil
}

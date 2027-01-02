package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/l1jgo/server/internal/backup"
	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/guard"
	"github.com/l1jgo/server/internal/persist"
	"go.uber.org/zap"
)

const usage = `用法：
  l1jgo                  啟動遊戲伺服器
  l1jgo backup           立刻備份資料庫
  l1jgo restore <檔案>   從備份還原資料庫（先關閉遊戲伺服器與管理網頁）`

// runCommand 執行備份或還原指令；in、out 是使用者的輸入與輸出。
func runCommand(args []string, in io.Reader, out io.Writer) error {
	switch {
	case len(args) == 1 && args[0] == "backup":
	case len(args) == 2 && args[0] == "restore":
	default:
		return errors.New("不認得的指令\n" + usage)
	}
	cfg, err := config.Load(configPath())
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if args[0] == "backup" {
		db, err := persist.NewDB(ctx, cfg.Database, zap.NewNop())
		if err != nil {
			return err
		}
		defer db.Close()
		path, err := backup.Create(ctx, db.Pool, cfg.Backup.Dir, time.Now())
		if err != nil {
			return fmt.Errorf("備份失敗: %w", err)
		}
		fmt.Fprintln(out, "備份完成：", path)
		return nil
	}

	fmt.Fprintf(out, "即將把資料庫還原成 %s 的內容，備份之後的遊戲進度不會包含在內。\n原本的資料庫會改名保留。輸入 yes 繼續：", args[1])
	answer, _ := bufio.NewReader(in).ReadString('\n')
	if strings.TrimSpace(answer) != "yes" {
		return errors.New("已取消，資料庫沒有變動")
	}
	previous, err := backup.Restore(ctx, cfg.Database.DSN, args[1], time.Now())
	if err != nil {
		return fmt.Errorf("還原失敗，原本的資料庫沒有變動: %w", err)
	}
	fmt.Fprintln(out, "還原完成，可以啟動伺服器了。")
	if previous != "" {
		fmt.Fprintln(out, "原本的資料庫保留為", previous, "，確認沒問題後可以自行刪除。")
	}
	return nil
}

// configPath 是設定檔位置，可用環境變數 L1JGO_CONFIG 指定。
func configPath() string {
	if p := os.Getenv("L1JGO_CONFIG"); p != "" {
		return p
	}
	return "config/server.toml"
}

// startBackups 依設定啟動自動備份，回傳關閉伺服器時要呼叫的函式。
func startBackups(cfg config.BackupConfig, db *persist.DB, log *zap.Logger) (stop func()) {
	if !cfg.Enabled {
		return func() {}
	}
	return backup.Schedule{Dir: cfg.Dir, Interval: cfg.Interval, KeepDays: cfg.KeepDays, Log: log}.Start(db.Pool)
}

// clanHistoryDays 是血盟倉庫的存取紀錄保留幾天；遊戲裡只看得到最近 3 天。
const clanHistoryDays = 7

// purgeClanHistory 每天清一次過期的血盟倉庫紀錄；回傳的函式停止並等正在清的做完。
func purgeClanHistory(repo *persist.WarehouseRepo, log *zap.Logger) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(24 * time.Hour)
		defer tick.Stop()
		for {
			guard.Run(log, "清除過期的血盟倉庫紀錄", func() {
				n, err := repo.PurgeClanWarehouseHistory(ctx, time.Now().AddDate(0, 0, -clanHistoryDays))
				if err != nil {
					log.Error("清除過期的血盟倉庫紀錄失敗", zap.Error(err))
				} else if n > 0 {
					log.Info("已清除過期的血盟倉庫紀錄", zap.Int64("筆數", n))
				}
			})
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}

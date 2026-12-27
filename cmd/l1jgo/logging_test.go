package main

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/config"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestNewLoggerWritesFile(t *testing.T) {
	for _, format := range []string{"console", "json"} {
		t.Run(format, func(t *testing.T) {
			dir := t.TempDir()
			t.Cleanup(func() { _ = debug.SetCrashOutput(nil, debug.CrashOptions{}) }) // 放開 crash.log 才刪得掉
			log, closeLog, err := newLogger(config.LoggingConfig{Level: "error", Format: format, FileDir: dir, FileLevel: "info"})
			if err != nil {
				t.Fatal(err)
			}
			log.Debug("細節")
			log.Info("寫進檔案", zap.String("player", "測試"))
			closeLog()

			files, _ := filepath.Glob(filepath.Join(dir, "l1jgo-*.log"))
			if len(files) != 1 {
				t.Fatalf("日誌檔 %v", files)
			}
			b, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			got := string(b)
			if !strings.Contains(got, "寫進檔案") || !strings.Contains(got, "測試") || strings.Contains(got, "細節") || strings.Contains(got, "\x1b") {
				t.Fatalf("檔案內容 %q", got)
			}
		})
	}
}

func TestNewLoggerWithoutFile(t *testing.T) {
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// 關閉存檔、或目錄開不起來，都仍要有可用的 logger
	for _, dir := range []string{"", notDir} {
		log, closeLog, err := newLogger(config.LoggingConfig{Level: "不存在的等級", FileDir: dir})
		if err != nil || log == nil {
			t.Fatalf("dir=%q err=%v", dir, err)
		}
		closeLog()
	}
}

func TestWarnUnknownKeys(t *testing.T) {
	core, logs := observer.New(zapcore.WarnLevel)
	warnUnknownKeys(zap.New(core), "server.toml", []string{"network.read_timeout", "lua"})
	if logs.Len() != 2 || logs.All()[0].ContextMap()["renamed_to"] != "network.login_timeout" || logs.All()[1].ContextMap()["name"] != "lua" {
		t.Fatalf("警告 %+v", logs.All())
	}
}

// 玩家平常的動作只寫進檔案；王出現、攻城與警告要留在視窗。
func TestQuietCoreHidesActivities(t *testing.T) {
	seen, logs := observer.New(zapcore.InfoLevel)
	log := zap.New(quietCore{seen}).With(zap.String("k", "v"))
	log.Info("NPC 被擊殺  擊殺者=甲  NPC=妖魔  經驗=5")
	log.Info("回家卷軸  角色=甲  目標=(1,2) 地圖=4")
	log.Info("Boss 出現", zap.String("name", "巴風特"))
	log.Info("攻城戰開始")
	log.Warn("玩家連線")
	var got []string
	for _, e := range logs.All() {
		got = append(got, e.Message)
	}
	if want := []string{"Boss 出現", "攻城戰開始", "玩家連線"}; !slices.Equal(got, want) {
		t.Errorf("視窗顯示 %q，應該是 %q", got, want)
	}
}

package handler_test

import (
	"os"
	"testing"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/persist"
	"go.uber.org/zap"
)

// closedDB 回傳已關閉的連線池，用來模擬資料庫故障。
func closedDB(t *testing.T) *persist.DB {
	t.Helper()
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("未設定 L1JGO_TEST_DSN")
	}
	db, err := persist.NewDB(t.Context(), config.DatabaseConfig{DSN: dsn, MaxOpenConns: 1}, zap.NewNop())
	if err != nil {
		t.Fatal("連線失敗") // 不印出 err，避免帶出 DSN
	}
	db.Close()
	return db
}

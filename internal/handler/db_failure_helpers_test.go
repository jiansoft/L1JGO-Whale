package handler_test

import (
	"context"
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

// failOn 讓指定資料表的某種操作一律失敗，回傳解除函式。
func failOn(t *testing.T, db *persist.DB, table, event string) func() {
	t.Helper()
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE OR REPLACE FUNCTION injected_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected'; END $$`)
	exec(`CREATE TRIGGER injected BEFORE ` + event + ` ON ` + table + ` FOR EACH STATEMENT EXECUTE FUNCTION injected_failure()`)
	return func() { exec(`DROP TRIGGER injected ON ` + table) }
}

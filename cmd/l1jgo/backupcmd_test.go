package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/l1jgo/server/internal/persist"
)

func TestRunCommandUsage(t *testing.T) {
	for _, args := range [][]string{{"backp"}, {"restore"}, {"backup", "x"}, {"restore", "a", "b"}} {
		if err := runCommand(args, strings.NewReader(""), &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "用法") {
			t.Errorf("%v 應顯示用法：%v", args, err)
		}
	}
	t.Setenv("L1JGO_CONFIG", filepath.Join(t.TempDir(), "none.toml"))
	if err := runCommand([]string{"backup"}, strings.NewReader(""), &strings.Builder{}); err == nil {
		t.Error("沒有設定檔應回報錯誤")
	}
}

// 用指令備份、弄壞資料、再還原。需要資料庫：設定 L1JGO_TEST_DSN 才執行。
func TestBackupAndRestoreCommands(t *testing.T) {
	dsn := os.Getenv("L1JGO_TEST_DSN")
	u, err := url.Parse(dsn)
	if dsn == "" || err != nil || u.Scheme == "" {
		t.Skip("未設定網址格式的 L1JGO_TEST_DSN")
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("連線失敗") // 不印出 err，避免帶出 DSN
	}
	name := fmt.Sprintf("cmd_%d_%d", os.Getpid(), time.Now().UnixNano())
	exec := func(sql string) {
		t.Helper()
		if _, err := admin.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE DATABASE ` + name)
	t.Cleanup(func() {
		rows, _ := admin.Query(context.Background(), `SELECT datname::text FROM pg_database WHERE starts_with(datname, $1)`, name)
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Error(err)
		}
		for _, n := range names {
			exec(`DROP DATABASE ` + n + ` WITH (FORCE)`)
		}
		_ = admin.Close(context.Background())
	})
	u.Path = "/" + name

	dir := t.TempDir()
	cfg := fmt.Sprintf("[database]\ndsn = %q\n[backup]\ndir = %q\n", u.String(), filepath.ToSlash(filepath.Join(dir, "backups")))
	path := filepath.Join(dir, "server.toml")
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("L1JGO_CONFIG", path)

	// 每次都重新連線：還原時不能有別的連線
	query := func(sql string) (n int) {
		t.Helper()
		pool, err := pgxpool.New(ctx, u.String())
		if err != nil {
			t.Fatal("連線失敗")
		}
		defer pool.Close()
		if err := persist.RunMigrations(ctx, pool); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	query(`INSERT INTO accounts (name, password_hash) VALUES ('acc', '') RETURNING 1`)

	var out strings.Builder
	if err := runCommand([]string{"backup"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "backups", "l1jgo-*.zip"))
	if err != nil || len(files) != 1 || !strings.Contains(out.String(), filepath.Base(files[0])) {
		t.Fatalf("備份檔 %v，輸出 %q，err=%v", files, out.String(), err)
	}
	query(`DELETE FROM accounts RETURNING 1`)

	if err := runCommand([]string{"restore", files[0]}, strings.NewReader("y\n"), &out); err == nil || query(`SELECT count(*) FROM accounts`) != 0 {
		t.Fatalf("沒有輸入 yes 不可還原：%v", err)
	}
	if err := runCommand([]string{"restore", files[0]}, strings.NewReader("yes\r\n"), &out); err != nil {
		t.Fatal(err)
	}
	if n := query(`SELECT count(*) FROM accounts WHERE name = 'acc'`); n != 1 || !strings.Contains(out.String(), name+"_before_") {
		t.Fatalf("還原後帳號 %d 個，輸出 %q", n, out.String())
	}
}

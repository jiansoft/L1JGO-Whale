package backup

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/l1jgo/server/internal/persist"
	"go.uber.org/zap"
)

// 還原會建立與改名資料庫，所以每個測試用自己的資料庫，不碰 DSN 指定的那一個。
// 需要資料庫：設定 L1JGO_TEST_DSN 才執行。

type testDatabase struct {
	name, dsn string
	admin     *pgx.Conn
}

func newDatabase(t *testing.T) testDatabase {
	t.Helper()
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("未設定 L1JGO_TEST_DSN")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Scheme == "" {
		t.Skip("測試需要網址格式的 DSN")
	}
	admin, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal("連線失敗") // 不印出 err，避免帶出 DSN
	}
	d := testDatabase{name: fmt.Sprintf("bk_%d_%d", os.Getpid(), rand.Uint32()), admin: admin}
	u.Path = "/" + d.name
	d.dsn = u.String()
	d.exec(t, `CREATE DATABASE `+quote(d.name))
	t.Cleanup(func() {
		for _, name := range d.databases(t) {
			d.exec(t, `DROP DATABASE `+quote(name)+` WITH (FORCE)`)
		}
		_ = admin.Close(context.Background())
	})
	return d
}

func (d testDatabase) exec(t *testing.T, sql string) {
	t.Helper()
	if _, err := d.admin.Exec(context.Background(), sql); err != nil {
		t.Fatal(err)
	}
}

// databases 列出這個測試產生的所有資料庫（含還原時的暫時與改名後的資料庫）。
func (d testDatabase) databases(t *testing.T) []string {
	t.Helper()
	rows, err := d.admin.Query(context.Background(), `SELECT datname::text FROM pg_database WHERE starts_with(datname, $1) ORDER BY datname`, d.name)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func (d testDatabase) open(t *testing.T) *pgxpool.Pool { return openDatabase(t, d.dsn) }

func openDatabase(t *testing.T, dsn string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal("連線失敗")
	}
	t.Cleanup(pool.Close)
	return pool
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// contents 回傳每張表全部內容的摘要，用來比對還原前後是否一字不差。
func contents(t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	ctx := t.Context()
	rows, err := pool.Query(ctx, `SELECT relname::text FROM pg_class WHERE relnamespace = 'public'::regnamespace
		AND relkind IN ('r', 'p') AND NOT relispartition AND relname <> 'goose_db_version'`)
	must(t, err)
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	must(t, err)
	out := make(map[string]string)
	for _, name := range tables {
		var sum string
		must(t, pool.QueryRow(ctx, `SELECT count(*) || ' ' || COALESCE(md5(string_agg(t::text, '|' ORDER BY t::text)), '') FROM `+quote(name)+` t`).Scan(&sum))
		out[name] = sum
	}
	return out
}

func seed(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for _, sql := range []string{
		`INSERT INTO accounts (name, password_hash) VALUES ('acc', E'tab\t換行\n反斜線\\N')`,
		`INSERT INTO characters (account_name, name, class_type, sex, class_id, str, dex, con, wis, cha, intel, hp, mp, max_hp, max_mp)
			SELECT 'acc', n, 1, 0, 61, 10, 10, 10, 10, 10, 10, 20, 5, 20, 5 FROM unnest(ARRAY['勇者', '路人']) n`,
		`INSERT INTO character_items (char_id, item_id, count) SELECT id, 40308, 500 FROM characters`,
		`INSERT INTO clans (clan_name, leader_id, leader_name) SELECT '血盟', id, name FROM characters LIMIT 1`,
	} {
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
}

// seedFlow 放入三天的道具流向紀錄，每天各存在不同的地方。
func seedFlow(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for _, sql := range []string{
		`DO $$ BEGIN EXECUTE 'DROP TABLE ' || (SELECT inhrelid::regclass FROM pg_inherits WHERE inhparent = 'item_flow'::regclass); END $$`,
		`SELECT item_flow_open((NOW() AT TIME ZONE 'UTC')::date - n) FROM generate_series(0, 2) n`,
		`INSERT INTO item_flow (created_at, char_id, char_name, obj_id, item_id, item_name, delta, count_after, reason)
			SELECT NOW() - make_interval(days => n), 1, '勇者', 1, 40308, '金幣', 5, 5, '撿取' FROM generate_series(0, 2) n`,
	} {
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
}

func TestBackupAndRestore(t *testing.T) {
	d := newDatabase(t)
	ctx := t.Context()
	pool := d.open(t)
	must(t, persist.RunMigrations(ctx, pool))
	seed(t, pool)
	seedFlow(t, pool)
	want := contents(t, pool)
	if len(want) < 20 || !strings.HasPrefix(want["item_flow"], "3 ") {
		t.Fatalf("只比對到 %d 張表，道具流向 %q", len(want), want["item_flow"])
	}

	want["item_flow"] = "0 " // 太大，不備份

	dir := filepath.Join(t.TempDir(), "backups")
	now := time.Now()
	path, err := Create(ctx, pool, dir, now)
	must(t, err)
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("應只留下正式的備份檔：%v %v", entries, err)
	}

	// 備份後資料被弄壞
	_, err = pool.Exec(ctx, `DELETE FROM character_items`)
	must(t, err)
	if _, err := Restore(ctx, d.dsn, path, now); !errors.Is(err, ErrInUse) {
		t.Fatalf("還有連線時應拒絕還原：%v", err)
	}
	pool.Close()

	previous, err := Restore(ctx, d.dsn, path, now)
	must(t, err)
	restored := d.open(t)
	got := contents(t, restored)
	if len(got) != len(want) {
		t.Fatalf("還原後 %d 張表，應為 %d", len(got), len(want))
	}
	for name := range want {
		if got[name] != want[name] {
			t.Errorf("%s 還原後不同：%s，應為 %s", name, got[name], want[name])
		}
	}
	// 序號要接續，否則新資料會撞到既有編號
	var id, highest int32
	must(t, restored.QueryRow(ctx, `SELECT max(id) FROM characters`).Scan(&highest))
	must(t, restored.QueryRow(ctx, `INSERT INTO characters (account_name, name, class_type, sex, class_id, str, dex, con, wis, cha, intel, hp, mp, max_hp, max_mp)
		VALUES ('acc', '新人', 1, 0, 61, 10, 10, 10, 10, 10, 10, 20, 5, 20, 5) RETURNING id`).Scan(&id))
	if id != highest+1 {
		t.Fatalf("新角色編號 %d，應為 %d", id, highest+1)
	}

	// 原本的資料庫只改名，內容仍在
	if names := d.databases(t); len(names) != 2 || names[1] != previous {
		t.Fatalf("資料庫 %v，原本的應改名為 %s", names, previous)
	}
	old := openDatabase(t, strings.Replace(d.dsn, "/"+d.name, "/"+previous, 1))
	var chars, items int
	must(t, old.QueryRow(ctx, `SELECT (SELECT count(*) FROM characters), (SELECT count(*) FROM character_items)`).Scan(&chars, &items))
	if chars != 2 || items != 0 {
		t.Fatalf("原本的資料庫 chars=%d items=%d", chars, items)
	}
}

// 舊版伺服器的備份也能還原，並自動升級到目前版本；資料庫整個不見時一樣可以還原。
func TestRestoreOldBackupIntoMissingDatabase(t *testing.T) {
	d := newDatabase(t)
	ctx := t.Context()
	pool := d.open(t)
	must(t, persist.MigrateTo(ctx, pool, 30))
	seed(t, pool)
	path, err := Create(ctx, pool, t.TempDir(), time.Now())
	must(t, err)
	pool.Close()
	d.exec(t, `DROP DATABASE `+quote(d.name))

	previous, err := Restore(ctx, d.dsn, path, time.Now())
	if err != nil || previous != "" {
		t.Fatalf("previous=%q err=%v", previous, err)
	}
	restored := d.open(t)
	latest, err := persist.LatestMigration()
	must(t, err)
	var version int64
	var chars int
	must(t, restored.QueryRow(ctx, `SELECT (SELECT max(version_id) FROM goose_db_version), (SELECT count(*) FROM characters)`).Scan(&version, &chars))
	if version != latest || chars != 2 {
		t.Fatalf("版本 %d（應為 %d），角色 %d", version, latest, chars)
	}
}

func writeZip(t *testing.T, m any, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "b.zip")
	f, err := os.Create(path)
	must(t, err)
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		must(t, err)
		_, err = w.Write([]byte(body))
		must(t, err)
	}
	if m != nil {
		w, err := zw.Create(manifestName)
		must(t, err)
		must(t, json.NewEncoder(w).Encode(m))
	}
	must(t, errors.Join(zw.Close(), f.Close()))
	return path
}

// 還原到一半失敗時，原本的資料庫維持原狀，也不留下暫時的資料庫。
func TestRestoreFailureKeepsOriginal(t *testing.T) {
	d := newDatabase(t)
	ctx := t.Context()
	pool := d.open(t)
	must(t, persist.RunMigrations(ctx, pool))
	seed(t, pool)
	want := contents(t, pool)
	pool.Close()

	accounts := table{Name: "accounts", Columns: []string{"name", "password_hash"}, Rows: 1}
	file := map[string]string{accounts.file(): "a\tb\n"}
	unknownColumn, wrongRow := accounts, accounts
	unknownColumn.Columns = []string{"name", "沒有這欄"}
	latest, err := persist.LatestMigration()
	must(t, err)
	base := manifest{Format: formatVersion, Migration: latest}
	with := func(edit func(*manifest)) manifest {
		m := base
		edit(&m)
		return m
	}
	for name, path := range map[string]string{
		"欄位不存在":  writeZip(t, with(func(m *manifest) { m.Tables = []table{unknownColumn} }), file),
		"內容不合規則": writeZip(t, with(func(m *manifest) { m.Tables = []table{wrongRow} }), map[string]string{wrongRow.file(): "少一欄\n"}),
		"內容提早結束": writeZip(t, with(func(m *manifest) { m.Tables = []table{{Name: "accounts", Columns: accounts.Columns, Rows: 2}} }), map[string]string{accounts.file(): "a\tb\n\\.\n"}),
		"表不存在":   writeZip(t, with(func(m *manifest) { m.Tables = []table{{Name: "nope", Columns: []string{"a"}}} }), map[string]string{"tables/nope.copy": ""}),
		"序號不存在":  writeZip(t, with(func(m *manifest) { m.Sequences = []sequence{{Name: "nope", Value: 1}} }), nil),
		"版本太新":   writeZip(t, with(func(m *manifest) { m.Migration = latest + 1 }), nil),
	} {
		if _, err := Restore(ctx, d.dsn, path, time.Now()); err == nil {
			t.Errorf("%s 應回報錯誤", name)
		}
		if names := d.databases(t); len(names) != 1 || names[0] != d.name {
			t.Fatalf("%s：資料庫 %v", name, names)
		}
	}
	after := d.open(t)
	for name, sum := range contents(t, after) {
		if sum != want[name] {
			t.Errorf("失敗的還原改到了 %s", name)
		}
	}
	after.Close() // 還有連線的話，下面每一種情況都會先被當成使用中

	good := writeZip(t, base, nil)
	// 要用的名稱已經有資料庫：不可動到那個資料庫，也不可動到原本的
	now := time.Now()
	for _, taken := range []string{"_restore_", "_before_"} {
		other := d.name + taken + now.Format("20060102_150405")
		d.exec(t, `CREATE DATABASE `+quote(other))
		if _, err := Restore(ctx, d.dsn, good, now); err == nil || errors.Is(err, ErrInUse) {
			t.Errorf("%s 已存在時應回報錯誤：%v", taken, err)
		}
		if names := d.databases(t); len(names) != 2 || names[0] != d.name || names[1] != other {
			t.Fatalf("資料庫 %v", names)
		}
		d.exec(t, `DROP DATABASE `+quote(other))
	}
	// 新的資料庫換不上去：原本的要改回原名
	if err := swap(ctx, d.admin, d.name, d.name+"_gone", d.name+"_old"); err == nil {
		t.Error("換不上去時應回報錯誤")
	}
	if names := d.databases(t); len(names) != 1 || names[0] != d.name {
		t.Fatalf("換不上去後資料庫剩 %v", names)
	}
	if _, err := Restore(ctx, "postgres://x:secret@127.0.0.1:1/none?connect_timeout=1", good, time.Now()); err == nil {
		t.Error("連不上資料庫應回報錯誤")
	}
	if _, err := Restore(ctx, "postgres://x:secret@host:port/none", good, time.Now()); err == nil || strings.Contains(err.Error(), "secret") {
		t.Error("DSN 錯誤應回報，且不可帶出密碼")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Restore(canceled, d.dsn, good, time.Now()); err == nil {
		t.Error("取消時應回報錯誤")
	}
}

// 連線中斷或備份檔在途中消失時，每一步都要回報錯誤。
func TestRestoreStepErrors(t *testing.T) {
	d := newDatabase(t)
	ctx := t.Context()
	pool := d.open(t)
	conn, err := pgx.Connect(ctx, d.dsn)
	must(t, err)
	if err := rename(ctx, d.admin, d.name, d.name+"_x"); !errors.Is(err, ErrInUse) {
		t.Errorf("還有連線時改名應回報使用中：%v", err)
	}
	must(t, conn.Close(ctx))
	if _, err := checkIdle(ctx, conn, d.name); err == nil {
		t.Error("斷線後檢查應回報錯誤")
	}
	if err := createLike(ctx, conn, d.name+"_y", d.name, true); err == nil {
		t.Error("斷線後建立應回報錯誤")
	}
	cfg, err := pgxpool.ParseConfig(d.dsn)
	must(t, err)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := fill(canceled, cfg, "", manifest{}); err == nil {
		t.Error("取消時應回報錯誤")
	}
	cfg.MaxConns = 0
	if err := fill(ctx, cfg, "", manifest{}); err == nil {
		t.Error("連線設定不能用時應回報錯誤")
	}
	gone := manifest{Tables: []table{{Name: "gone", Columns: []string{"a"}}}}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `CREATE TABLE gone (a INT)`)
		return errors.Join(err, load(ctx, tx, writeZip(t, gone, nil), gone))
	}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("備份檔裡少了一張表應回報錯誤：%v", err)
	}
	must(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := load(ctx, tx, filepath.Join(t.TempDir(), "none.zip"), manifest{}); err == nil {
			t.Error("備份檔消失應回報錯誤")
		}
		return nil
	}))
	if _, err := Restore(ctx, d.dsn, filepath.Join(t.TempDir(), "none.zip"), time.Now()); err == nil {
		t.Error("備份檔不存在應回報錯誤")
	}
	// 交易已經失敗：後續查詢都會被拒絕
	_ = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, broken := tx.Exec(ctx, `SELECT 1/0`)
		if err := load(ctx, tx, writeZip(t, manifest{}, nil), manifest{}); err == nil {
			t.Error("查不到外鍵時應回報錯誤")
		}
		return broken
	})
}

func TestLoadOrderRejectsCycles(t *testing.T) {
	d := newDatabase(t)
	ctx := t.Context()
	pool := d.open(t)
	_, err := pool.Exec(ctx, `CREATE TABLE a (id INT PRIMARY KEY, b INT); CREATE TABLE b (id INT PRIMARY KEY, a INT REFERENCES a);
		ALTER TABLE a ADD FOREIGN KEY (b) REFERENCES b; CREATE TABLE c (id INT PRIMARY KEY, up INT REFERENCES c)`)
	must(t, err)
	must(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if order, err := loadOrder(ctx, tx, []table{{Name: "c"}}); err != nil || len(order) != 1 {
			t.Errorf("參照自己的表可以還原：%v %v", order, err)
		}
		if _, err := loadOrder(ctx, tx, []table{{Name: "a"}, {Name: "b"}}); err == nil {
			t.Error("互相參照應回報錯誤")
		}
		return nil
	}))
}

var errFull = errors.New("磁碟滿了")

// fullDisk 寫滿 room bytes 後就失敗。
type fullDisk struct{ room int }

func (d *fullDisk) Write(p []byte) (int, error) {
	if d.room -= len(p); d.room < 0 {
		return 0, errFull
	}
	return len(p), nil
}

func TestCreateErrors(t *testing.T) {
	d := newDatabase(t)
	ctx := t.Context()
	pool := d.open(t)
	dir := t.TempDir()
	// 還沒建表：沒有版本表，不能產生看似正常的備份
	if _, err := Create(ctx, pool, dir, time.Now()); err == nil {
		t.Error("空資料庫應回報錯誤")
	}
	file := filepath.Join(t.TempDir(), "file")
	must(t, os.WriteFile(file, nil, 0o600))
	if _, err := Create(ctx, pool, file, time.Now()); err == nil {
		t.Error("備份目錄是檔案時應回報錯誤")
	}
	must(t, persist.RunMigrations(ctx, pool))
	// 磁碟寫滿：不論停在哪裡都要回報
	for _, room := range []int{0, 5000} {
		if err := write(ctx, pool, &fullDisk{room: room}, time.Now()); !errors.Is(err, errFull) {
			t.Errorf("剩 %d bytes 時應回報寫入失敗：%v", room, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Create(canceled, pool, dir, time.Now()); err == nil {
		t.Error("取消時應回報錯誤")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("失敗的備份不可留下檔案：%v %v", entries, err)
	}
}

func TestScheduleStart(t *testing.T) {
	d := newDatabase(t)
	pool := d.open(t)
	must(t, persist.RunMigrations(t.Context(), pool))
	dir := t.TempDir()
	stop := Schedule{Dir: dir, Interval: time.Hour, KeepDays: 1, Log: zap.NewNop()}.Start(pool)
	defer stop()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if times, err := list(dir); err == nil && len(times) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("啟動後應立刻備份")
		}
	}
}

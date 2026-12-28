package persist

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// migrateDown 把資料庫降到指定版本。
func migrateDown(ctx context.Context, pool *pgxpool.Pool, version int64) error {
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	return goose.DownToContext(ctx, conn, "migrations", version)
}

func TestItemFlowRepo(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	repo := NewItemFlowRepo(db)
	var now time.Time // 資料庫的今天：程式這邊可能剛好跨過午夜
	if err := db.Pool.QueryRow(ctx, `SELECT to_date(right(inhrelid::regclass::text, 8), 'YYYYMMDD') FROM pg_inherits WHERE inhparent = 'item_flow'::regclass`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	ok(t, repo.Insert(ctx, nil), repo.Insert(ctx, []ItemFlowRow{
		{At: now.AddDate(0, 0, -10), CharID: 1, CharName: "甲", ObjID: 5, ItemID: 40308, ItemName: "金幣", Delta: -2_000_000_000, Reason: "丟棄"},
		{At: now, CharID: 1, CharName: "甲", ObjID: 6, ItemID: 35, ItemName: "劍", CountAfter: 1, EnchantFrom: 6, Enchant: 7, Reason: "使用道具", Other: "x", MapID: 4, X: 1, Y: 2},
	}))
	days := func() (n int) {
		t.Helper()
		if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM pg_inherits WHERE inhparent = 'item_flow'::regclass`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := days(); n != 1 {
		t.Fatalf("今天以前的都放在同一塊，現在有 %d 塊", n)
	}
	later := now.AddDate(0, 0, 3)
	other := NewItemFlowRepo(db) // 管理網頁或重新啟動的伺服器：那一天已經準備好了
	ok(t, repo.Insert(ctx, []ItemFlowRow{{At: later, CharID: 2, ItemID: 1, Delta: 1}, {At: later.AddDate(0, 0, 1), CharID: 2, ItemID: 1, Delta: 1}}),
		other.Insert(ctx, []ItemFlowRow{{At: later, CharID: 2, ItemID: 1, Delta: 1}}))
	if n := days(); n != 3 {
		t.Fatalf("三天後和四天後各一塊，加上原本的，現在有 %d 塊", n)
	}
	if n := must[int64](t)(repo.Purge(ctx, now.AddDate(0, 0, -9))); n != 0 {
		t.Fatalf("今天的還要留，卻丟掉 %d 天", n)
	}
	if n := must[int64](t)(repo.Purge(ctx, later.AddDate(0, 0, 1).UTC().Truncate(24*time.Hour))); n != 2 || days() != 1 {
		t.Fatalf("只留最後一天，卻丟掉 %d 天、剩下 %d 塊", n, days())
	}
	ok(t, repo.Insert(ctx, []ItemFlowRow{
		{At: later.AddDate(0, 0, 1), CharID: 1, CharName: "甲", ObjID: 6, ItemID: 35, ItemName: "劍", CountAfter: 1, EnchantFrom: 6, Enchant: 7, Reason: "使用道具", Other: "x", MapID: 4, X: 1, Y: 2},
	}))
	var got ItemFlowRow
	if err := db.Pool.QueryRow(ctx, `SELECT char_id, char_name, obj_id, item_id, item_name, delta, count_after, enchant_from,
		enchant_lvl, reason, other, map_id, x, y FROM item_flow WHERE char_id = 1`).Scan(&got.CharID, &got.CharName, &got.ObjID, &got.ItemID, &got.ItemName,
		&got.Delta, &got.CountAfter, &got.EnchantFrom, &got.Enchant, &got.Reason, &got.Other, &got.MapID, &got.X, &got.Y); err != nil {
		t.Fatal(err)
	}
	want := ItemFlowRow{CharID: 1, CharName: "甲", ObjID: 6, ItemID: 35, ItemName: "劍", CountAfter: 1, EnchantFrom: 6, Enchant: 7,
		Reason: "使用道具", Other: "x", MapID: 4, X: 1, Y: 2}
	if got != want {
		t.Fatalf("讀回 %+v", got)
	}
	if _, err := db.Pool.Exec(ctx, `DROP TABLE item_flow`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Purge(ctx, now); err == nil {
		t.Fatal("清除失敗要回報")
	}
	if err := repo.Insert(ctx, []ItemFlowRow{{At: now.AddDate(1, 0, 0)}}); err == nil {
		t.Fatal("沒有地方放要回報")
	}
}

// 備份正在讀的時候，也要能開新的一天並寫入，否則半夜備份時會掉紀錄。
func TestItemFlowOpensDayDuringBackup(t *testing.T) {
	db := testDB(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	reading := must[pgx.Tx](t)(db.Pool.Begin(ctx))
	defer func() { _ = reading.Rollback(context.Background()) }()
	if _, err := reading.Exec(ctx, `SELECT * FROM item_flow`); err != nil {
		t.Fatal(err)
	}
	if err := NewItemFlowRepo(db).Insert(ctx, []ItemFlowRow{{At: time.Now().AddDate(0, 0, 2), CharID: 1, ItemID: 1}}); err != nil {
		t.Fatalf("要等備份結束才能寫入：%v", err)
	}
}

// 升級時原本的紀錄留在原地，編號接著往下算；降級時全部搬回同一張表。
func TestItemFlowMigrationKeepsRecords(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	run := func(sql string) {
		t.Helper()
		if _, err := db.Pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	add := func(name, at string) {
		run(`INSERT INTO item_flow (created_at, char_id, char_name, obj_id, item_id, item_name, delta, count_after, reason)
			VALUES (` + at + `, 7, '` + name + `', 1, 1, 'a', 1, 1, 'r')`)
	}
	names := func() (got string) {
		t.Helper()
		if err := db.Pool.QueryRow(ctx, `SELECT string_agg(char_name, ',' ORDER BY id) FROM item_flow WHERE char_id = 7`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	ok(t, migrateDown(ctx, db.Pool, 46))
	add("舊", "NOW() - INTERVAL '40 days'")
	add("今天", "NOW()")
	add("時鐘快了", "NOW() + INTERVAL '30 hours'")
	ok(t, RunMigrations(ctx, db.Pool))
	add("升級後", "NOW()")
	run(`SELECT item_flow_open(((NOW() + INTERVAL '5 days') AT TIME ZONE 'UTC')::date)`)
	add("五天後", "NOW() + INTERVAL '5 days'")
	const want = "舊,今天,時鐘快了,升級後,五天後"
	if got := names(); got != want {
		t.Fatalf("升級後剩下 %s", got)
	}
	ok(t, migrateDown(ctx, db.Pool, 46))
	add("降級後", "NOW()")
	if got := names(); got != want+",降級後" {
		t.Fatalf("降級後剩下 %s", got)
	}
}

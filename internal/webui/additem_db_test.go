package webui

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/l1jgo/server/internal/scripting"
)

// 需要資料庫：設定 L1JGO_TEST_DSN 才執行。在獨立 schema 建一張倉庫表，不碰正式資料。
func TestPGWarehouseAdd(t *testing.T) {
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("未設定 L1JGO_TEST_DSN")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "webui_test,public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(sql string) {
		if _, err := pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DROP SCHEMA IF EXISTS webui_test CASCADE`)
	exec(`CREATE SCHEMA webui_test`)
	defer exec(`DROP SCHEMA webui_test CASCADE`)
	exec(`CREATE TABLE webui_test.warehouse_items (LIKE public.warehouse_items INCLUDING DEFAULTS)`)

	w := &pgWriter{pool: pool}
	type row struct{ count, enchant, bless, charge int }
	rows := func(itemID int) (out []row) {
		r, err := pool.Query(ctx, `SELECT count, enchant_lvl, bless, charge_count FROM warehouse_items WHERE item_id = $1 ORDER BY id`, itemID)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		for r.Next() {
			var v row
			if err := r.Scan(&v.count, &v.enchant, &v.bless, &v.charge); err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
		return out
	}
	add := func(req warehouseAdd) error {
		req.Account, req.CharName, req.Type = "acc", "角色", whPersonal
		return w.add(ctx, req)
	}

	// 可堆疊：同祝福狀態併在一起，不同則分開
	gold := warehouseAdd{ItemID: 40308, Count: 100, Bless: 1, Stackable: true}
	for range 2 {
		if err := add(gold); err != nil {
			t.Fatal(err)
		}
	}
	blessed := gold
	blessed.Bless = 0
	if err := add(blessed); err != nil {
		t.Fatal(err)
	}
	if got := rows(40308); len(got) != 2 || got[0].count != 200 || got[1].count != 100 {
		t.Fatalf("金幣=%+v", got)
	}
	over := gold
	over.Count = maxStack
	if err := add(over); !errors.Is(err, errStackTooBig) {
		t.Fatalf("應拒絕超量堆疊 err=%v", err)
	}

	// 不可堆疊：每件一列
	if err := add(warehouseAdd{ItemID: 1, Count: 3, Enchant: 10, Bless: 1, Charge: 5}); err != nil {
		t.Fatal(err)
	}
	if got := rows(1); len(got) != 3 || got[0] != (row{1, 10, 1, 5}) {
		t.Fatalf("武器=%+v", got)
	}

	// 目前 5 格，再放 96 件超過上限，整批不寫入
	if err := add(warehouseAdd{ItemID: 2, Count: 96, Bless: 1}); !errors.Is(err, errWarehouseFull) {
		t.Fatalf("應回報倉庫已滿 err=%v", err)
	}
	if got := rows(2); len(got) != 0 {
		t.Fatalf("超量時不可寫入部分資料 len=%d", len(got))
	}
	if err := add(warehouseAdd{ItemID: 2, Count: 95, Bless: 1}); err != nil {
		t.Fatal(err)
	}
	// 滿了仍可加到既有堆疊
	if err := add(gold); err != nil {
		t.Fatalf("滿倉時堆疊應成功 err=%v", err)
	}
}

// 在獨立 schema 驗證能力值寫入：只動指定欄位，帳號在線時拒絕。
func TestPGSetStats(t *testing.T) {
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("未設定 L1JGO_TEST_DSN")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "webui_stats_test,public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(sql string) {
		if _, err := pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DROP SCHEMA IF EXISTS webui_stats_test CASCADE`)
	exec(`CREATE SCHEMA webui_stats_test`)
	defer exec(`DROP SCHEMA webui_stats_test CASCADE`)
	exec(`CREATE TABLE webui_stats_test.accounts (LIKE public.accounts INCLUDING DEFAULTS)`)
	exec(`CREATE TABLE webui_stats_test.characters (LIKE public.characters INCLUDING DEFAULTS)`)
	exec(`INSERT INTO accounts (name, password_hash, online) VALUES ('acc', '', TRUE)`)
	exec(`INSERT INTO characters (id, account_name, name, level, class_type, sex, class_id, str, dex, con, wis, cha, intel, hp, mp, max_hp, max_mp)
		VALUES (1, 'acc', 'x', 5, 1, 0, 61, 10, 11, 12, 13, 14, 15, 20, 5, 20, 5)`)

	w := &pgWriter{pool: pool}
	changes := map[string]int64{"level": 52, "exp": 9999, "str": 35, "max_hp": 500, "hp": 500, "max_mp": 50, "mp": 50,
		"lawful": -100, "pk_count": 3, "food": 225, "con": 12, "wis": 13, "intel": 14, "cha": 15}
	if err := w.setStats(ctx, 1, changes); !errors.Is(err, errOnline) {
		t.Fatalf("在線應拒絕 err=%v", err)
	}
	exec(`UPDATE accounts SET online = FALSE`)
	if err := w.setStats(ctx, 1, changes); err != nil {
		t.Fatal(err)
	}
	var level, high, str, dex, food int16
	var exp int64
	if err := pool.QueryRow(ctx, `SELECT level, high_level, str, dex, food, exp FROM characters WHERE id = 1`).
		Scan(&level, &high, &str, &dex, &food, &exp); err != nil {
		t.Fatal(err)
	}
	if level != 52 || high != 52 || str != 35 || dex != 11 || food != 225 || exp != 9999 {
		t.Fatalf("level=%d high=%d str=%d dex=%d food=%d exp=%d", level, high, str, dex, food, exp)
	}
	if err := w.setStats(ctx, 2, changes); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("不存在的角色 err=%v", err)
	}
}

// 在獨立 schema 驗證 Buff 寫入：取代同類加速、移除、重設時間。
func TestPGSetBuffs(t *testing.T) {
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("未設定 L1JGO_TEST_DSN")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "webui_buff_test,public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(sql string) {
		if _, err := pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DROP SCHEMA IF EXISTS webui_buff_test CASCADE`)
	exec(`CREATE SCHEMA webui_buff_test`)
	defer exec(`DROP SCHEMA webui_buff_test CASCADE`)
	exec(`CREATE TABLE webui_buff_test.accounts (LIKE public.accounts INCLUDING DEFAULTS)`)
	exec(`CREATE TABLE webui_buff_test.characters (LIKE public.characters INCLUDING DEFAULTS)`)
	exec(`CREATE TABLE webui_buff_test.character_buffs (LIKE public.character_buffs INCLUDING ALL)`)
	exec(`INSERT INTO accounts (name, password_hash, online) VALUES ('acc', '', FALSE)`)
	exec(`INSERT INTO characters (id, account_name, name, level, class_type, sex, class_id, str, dex, con, wis, cha, intel, hp, mp, max_hp, max_mp)
		VALUES (1, 'acc', 'x', 5, 1, 0, 61, 10, 11, 12, 13, 14, 15, 20, 5, 20, 5)`)
	exec(`INSERT INTO character_buffs (char_id, skill_id, remaining_time, set_move_speed) VALUES (1, 1001, 100, 1), (1, 3, 100, 0), (1, 21, 100, 0)`)

	w := &pgWriter{pool: pool}
	err = w.setBuffs(ctx, 1, buffChange{
		Add:    []buffInsert{{SkillID: 54, Effect: scripting.BuffEffect{MoveSpeed: 1}}, {SkillID: 4009, Effect: scripting.BuffEffect{MaxHP: 100, HitMod: 5}}},
		Remove: []int32{21}, Retime: []int32{3}, Seconds: 600, DropHaste: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT skill_id, remaining_time, delta_max_hp, set_move_speed FROM character_buffs ORDER BY skill_id`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ ID, Sec, HP, Move int32 }])
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ ID, Sec, HP, Move int32 }{{3, 600, 0, 0}, {54, 600, 0, 1}, {4009, 600, 100, 0}}
	if !slices.Equal(got, want) {
		t.Fatalf("got=%v want %v", got, want)
	}
	exec(`UPDATE accounts SET online = TRUE`)
	if err := w.setBuffs(ctx, 1, buffChange{Remove: []int32{3}}); !errors.Is(err, errOnline) {
		t.Fatalf("在線應拒絕 err=%v", err)
	}
}

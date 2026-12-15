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
		return w.add(ctx, []warehouseAdd{req})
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

	// 容量不設限（遊戲內存入倉庫也沒有上限）：超過 100 格仍可新增
	for range 2 {
		if err := add(warehouseAdd{ItemID: 2, Count: maxPerAdd, Bless: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if got := rows(2); len(got) != 2*maxPerAdd {
		t.Fatalf("超過 100 格應可寫入 len=%d", len(got))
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

// 批次新增整批同一個交易；刪除只動該帳號的個人／精靈倉庫。
func TestPGWarehouseBatchAndRemove(t *testing.T) {
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("未設定 L1JGO_TEST_DSN")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "webui_batch_test,public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(sql string, args ...any) {
		if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DROP SCHEMA IF EXISTS webui_batch_test CASCADE`)
	exec(`CREATE SCHEMA webui_batch_test`)
	defer exec(`DROP SCHEMA webui_batch_test CASCADE`)
	exec(`CREATE TABLE webui_batch_test.warehouse_items (LIKE public.warehouse_items INCLUDING DEFAULTS)`)

	w := &pgWriter{pool: pool}
	count := func(account string) (n int) {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM warehouse_items WHERE account_name = $1`, account).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	req := func(item int32, c int32, stack bool) warehouseAdd {
		return warehouseAdd{Account: "acc", CharName: "角色", Type: whPersonal, ItemID: item, Count: c, Bless: 1, Stackable: stack}
	}

	// 整批成功；同一個可堆疊道具在同一批出現兩次會併成一列
	batch := []warehouseAdd{req(40308, 100, true), req(1, 2, false), req(40308, 50, true)}
	if err := w.add(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if n := count("acc"); n != 3 {
		t.Fatalf("應有 3 列（金幣 1 + 武器 2）n=%d", n)
	}
	var gold int32
	if err := pool.QueryRow(ctx, `SELECT count FROM warehouse_items WHERE item_id = 40308`).Scan(&gold); err != nil || gold != 150 {
		t.Fatalf("金幣=%d err=%v", gold, err)
	}

	// 其中一項失敗 → 整批回復
	bad := []warehouseAdd{req(2, 1, false), req(40308, maxStack, true)}
	if err := w.add(ctx, bad); !errors.Is(err, errStackTooBig) {
		t.Fatalf("err=%v", err)
	}
	if n := count("acc"); n != 3 {
		t.Fatalf("失敗的整批不應留下任何一筆 n=%d", n)
	}

	// 刪除：別人的帳號、血盟倉庫（wh_type=5）都刪不到
	exec(`INSERT INTO warehouse_items (account_name, char_name, wh_type, item_id, count, enchant_lvl, bless, identified, charge_count)
		VALUES ('other', 'o', 3, 1, 1, 0, 1, TRUE, 0), ('acc', 'c', 5, 1, 1, 0, 1, TRUE, 0)`)
	rows, err := pool.Query(ctx, `SELECT id FROM warehouse_items ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int32])
	if err != nil {
		t.Fatal(err)
	}
	n, err := w.remove(ctx, "acc", ids)
	if err != nil || n != 3 {
		t.Fatalf("只該刪掉自己帳號個人倉庫的 3 列 n=%d err=%v", n, err)
	}
	if count("other") != 1 || count("acc") != 1 {
		t.Fatalf("other=%d acc=%d", count("other"), count("acc"))
	}
	if n, err := w.remove(ctx, "acc", ids); err != nil || n != 0 {
		t.Fatalf("重複刪除 n=%d err=%v", n, err)
	}
}

// 背包刪除：角色在線不能刪、不碰裝備中與別人的道具、寵物項圈連同寵物資料一起刪。
func TestPGRemoveBag(t *testing.T) {
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("未設定 L1JGO_TEST_DSN")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "webui_bag_del_test,public"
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
	exec(`DROP SCHEMA IF EXISTS webui_bag_del_test CASCADE`)
	exec(`CREATE SCHEMA webui_bag_del_test`)
	defer exec(`DROP SCHEMA webui_bag_del_test CASCADE`)
	exec(`CREATE TABLE webui_bag_del_test.accounts (LIKE public.accounts INCLUDING DEFAULTS)`)
	exec(`CREATE TABLE webui_bag_del_test.characters (LIKE public.characters INCLUDING DEFAULTS)`)
	exec(`CREATE TABLE webui_bag_del_test.character_items (LIKE public.character_items INCLUDING DEFAULTS)`)
	exec(`CREATE TABLE webui_bag_del_test.character_pets (LIKE public.character_pets INCLUDING DEFAULTS)`)
	exec(`INSERT INTO accounts (name, password_hash, online) VALUES ('acc', '', TRUE)`)
	exec(`INSERT INTO characters (id, account_name, name, level, class_type, sex, class_id, str, dex, con, wis, cha, intel, hp, mp, max_hp, max_mp)
		VALUES (1, 'acc', 'x', 5, 1, 0, 61, 10, 11, 12, 13, 14, 15, 20, 5, 20, 5),
		       (2, 'acc', 'y', 5, 1, 0, 61, 10, 11, 12, 13, 14, 15, 20, 5, 20, 5)`)
	exec(`INSERT INTO character_items (id, char_id, item_id, count, equipped, obj_id) VALUES
		(101, 1, 40308, 500, FALSE, 0), (102, 1, 1, 1, TRUE, 0), (103, 1, 40314, 1, FALSE, 777), (104, 2, 40308, 9, FALSE, 0)`)
	exec(`INSERT INTO character_pets (item_obj_id, obj_id, npc_id, name) VALUES (777, 888, 45313, 'dog'), (999, 889, 45313, 'other')`)

	w := &pgWriter{pool: pool}
	count := func(sql string) (n int) {
		if err := pool.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if _, err := w.removeBag(ctx, 1, []int32{101}); !errors.Is(err, errOnline) {
		t.Fatalf("在線應拒絕 err=%v", err)
	}
	if count(`SELECT count(*) FROM character_items`) != 4 {
		t.Fatal("在線時不應刪到任何東西")
	}

	exec(`UPDATE accounts SET online = FALSE`)
	n, err := w.removeBag(ctx, 1, []int32{101, 102, 103, 104})
	if err != nil || n != 2 {
		t.Fatalf("只該刪掉自己背包未裝備的 2 列（裝備中與別的角色不動）n=%d err=%v", n, err)
	}
	if count(`SELECT count(*) FROM character_items WHERE id IN (102, 104)`) != 2 {
		t.Fatal("裝備中的道具與別的角色的道具被誤刪")
	}
	if count(`SELECT count(*) FROM character_pets WHERE item_obj_id = 777`) != 0 || count(`SELECT count(*) FROM character_pets WHERE item_obj_id = 999`) != 1 {
		t.Fatal("項圈被刪時對應的寵物資料要一起刪，別人的寵物不動")
	}
	if n, err := w.removeBag(ctx, 1, []int32{101}); err != nil || n != 0 {
		t.Fatalf("重複刪除 n=%d err=%v", n, err)
	}
}

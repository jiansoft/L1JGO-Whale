package persist

import (
	"context"
	"fmt"
	"testing"
)

// failOn 讓指定資料表的某種操作一律失敗，回傳解除函式。
func failOn(t *testing.T, db *DB, table, event, when string) func() {
	t.Helper()
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	level := "FOR EACH STATEMENT"
	if when != "" {
		level = "FOR EACH ROW WHEN (" + when + ")"
	}
	exec(`CREATE OR REPLACE FUNCTION injected_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected'; END $$`)
	exec(`CREATE TRIGGER injected BEFORE ` + event + ` ON ` + table + ` ` + level + ` EXECUTE FUNCTION injected_failure()`)
	return func() { exec(`DROP TRIGGER injected ON ` + table) }
}

// WAL 復原途中任何一步失敗，整批都要回滾：金幣與道具原封不動，紀錄保留到下次再試。
func TestRecoverWALRollsBackOnAnyFailure(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	repo := NewWALRepo(db)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	scalar := func(sql string, args ...any) (n int64) {
		t.Helper()
		if err := db.Pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	count := func(char, item int32) int64 {
		return scalar(`SELECT COALESCE(SUM(count), 0) FROM character_items WHERE char_id = $1 AND item_id = $2`, char, item)
	}
	pending := func() int64 { return scalar(`SELECT COUNT(*) FROM economic_wal WHERE processed = FALSE`) }

	// character_items 的 char_id 有外鍵，先建兩位角色
	if _, err := NewAccountRepo(db).Create(ctx, "wal", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	ids := make([]int32, 2)
	for i, name := range []string{"甲", "乙"} {
		row := &CharacterRow{AccountName: "wal", Name: name, Level: 1}
		if err := NewCharacterRepo(db).Create(ctx, row); err != nil {
			t.Fatal(err)
		}
		ids[i] = row.ID
	}
	from, to := ids[0], ids[1]
	toFilter := fmt.Sprintf("NEW.char_id = %d", to)

	cases := map[string]WALEntry{
		"金幣":   {TxType: "trade", FromChar: from, ToChar: to, GoldAmount: 100},
		"堆疊道具": {TxType: "trade", FromChar: from, ToChar: to, ItemID: 40010, Count: 3},
	}
	faults := []struct{ table, event, when string }{
		{"character_items", "UPDATE", ""},
		{"character_items", "DELETE", ""},
		{"character_items", "UPDATE", toFilter},
		{"character_items", "INSERT", ""},
		{"economic_wal", "UPDATE", ""},
	}
	for name, entry := range cases {
		item := entry.ItemID
		if entry.GoldAmount > 0 {
			item = defaultWALGoldItemID
		}
		for _, f := range faults {
			exec(`DELETE FROM character_items`)
			exec(`DELETE FROM economic_wal`)
			exec(`INSERT INTO character_items (char_id, item_id, count, obj_id) VALUES ($1, $2, 500, 1)`, from, item)
			// 第二步「加到對方」需要對方已有一疊，INSERT 故障則需要沒有
			if f.event != "INSERT" {
				exec(`INSERT INTO character_items (char_id, item_id, count, obj_id) VALUES ($1, $2, 1, 2)`, to, item)
			}
			had := count(to, item)
			if err := repo.WriteWAL(ctx, []WALEntry{entry}); err != nil {
				t.Fatal(err)
			}
			restore := failOn(t, db, f.table, f.event, f.when)
			n, err := repo.RecoverWAL(ctx)
			restore()
			if err == nil || n != 0 {
				t.Fatalf("%s %v：應回報失敗，n=%d err=%v", name, f, n, err)
			}
			if count(from, item) != 500 || count(to, item) != had || pending() != 1 {
				t.Fatalf("%s %v：from=%d to=%d pending=%d", name, f, count(from, item), count(to, item), pending())
			}
			// 故障排除後重試成功
			if n, err := repo.RecoverWAL(ctx); err != nil || n != 1 || pending() != 0 {
				t.Fatalf("%s %v 重試：n=%d err=%v", name, f, n, err)
			}
			moved := int64(entry.Count)
			if entry.GoldAmount > 0 {
				moved = entry.GoldAmount
			}
			if count(from, item) != 500-moved || count(to, item) != had+moved {
				t.Fatalf("%s %v 重試後：from=%d to=%d", name, f, count(from, item), count(to, item))
			}
		}
	}

	// 寫入 WAL 失敗時整批不落地
	exec(`DELETE FROM economic_wal`)
	restore := failOn(t, db, "economic_wal", "INSERT", "NEW.to_char = 999")
	err := repo.WriteWAL(ctx, []WALEntry{cases["金幣"], {TxType: "trade", FromChar: from, ToChar: 999, GoldAmount: 1}})
	restore()
	if err == nil || pending() != 0 {
		t.Fatalf("部分寫入：err=%v pending=%d", err, pending())
	}
}

// 讀取血盟時任一張表讀不到就整個回報錯誤，不回傳半套資料。
func TestClanLoadFailsAsAWhole(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if _, err := db.Pool.Exec(ctx, `ALTER TABLE clan_members RENAME TO clan_members_gone`); err != nil {
		t.Fatal(err)
	}
	clans, members, err := NewClanRepo(db).LoadAll(ctx)
	if err == nil || clans != nil || members != nil {
		t.Fatalf("clans=%v members=%v err=%v", clans, members, err)
	}
}

package persist

// 做到一半才失敗的情況：讀到壞資料、最後提交才被拒絕。都要回錯誤，而且前面做的也要取消。

import (
	"embed"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// failCommit 讓異動 table 的交易在提交時才失敗。
func failCommit(t *testing.T, db *DB, table, event string) {
	t.Helper()
	for _, sql := range []string{
		`CREATE OR REPLACE FUNCTION injected_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected'; END $$`,
		`CREATE CONSTRAINT TRIGGER late AFTER ` + event + ` ON ` + table + ` DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION injected_failure()`,
	} {
		if _, err := db.Pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
}

func count(t *testing.T, db *DB, sql string, args ...any) (n int64) {
	t.Helper()
	if err := db.Pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCollectReportsBadRows(t *testing.T) {
	db := testDB(t)
	one := func(n *int32) []any { return []any{n} }
	got := must[[]int32](t)(collect(t.Context(), db.Pool, one, `SELECT n FROM generate_series(1, 3) n WHERE n > $1`, 1))
	if len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Errorf("讀到 %v", got)
	}
	if got := must[[]int32](t)(collect(t.Context(), db.Pool, one, `SELECT 1 WHERE false`)); got != nil {
		t.Errorf("沒有資料時應該是 nil：%v", got)
	}
	for name, sql := range map[string]string{
		"語法錯誤": `SELECT 沒有這個欄位`, "型別不合": `SELECT 'x'::text`, "空值": `SELECT NULL::int`, "讀到一半才出錯": `SELECT 10 / (2 - n) FROM generate_series(1, 3) n`,
	} {
		if got, err := collect(t.Context(), db.Pool, one, sql); err == nil || got != nil {
			t.Errorf("%s：要回錯誤、不回傳讀到一半的資料，卻是 %v", name, got)
		}
	}
}

func TestLateFailuresUndoEverything(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	must[*AccountRow](t)(NewAccountRepo(db).Create(ctx, "late", "pw-123456", "", ""))
	chars := NewCharacterRepo(db)
	a, b := &CharacterRow{AccountName: "late", Name: "甲", Level: 1}, &CharacterRow{AccountName: "late", Name: "乙", Level: 1}
	ok(t, chars.Create(ctx, a), chars.Create(ctx, b))
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	// 前一位出價者已經不存在，退不了錢，這次出價就不算
	house := count(t, db, `SELECT MIN(house_id) FROM houses`)
	exec(`DELETE FROM auction_board`)
	ok(t, NewAuctionRepo(db).InsertAuction(ctx, &AuctionEntry{HouseID: int32(house), Deadline: time.Now().Add(time.Hour), Price: 100}))
	snap := InventorySnapshot{CharID: a.ID, Inv: world.NewInventory(), Equip: &world.Equipment{}}
	if err := NewAuctionRepo(db).PlaceBidWithInventory(ctx, int32(house), 200, "甲", a.ID, 0, snap, &BidRefund{CharID: 999999, Amount: 100}); err == nil {
		t.Error("退款失敗要回錯誤")
	}
	if price := count(t, db, `SELECT price FROM auction_board WHERE house_id = $1`, house); price != 100 {
		t.Errorf("退款失敗，出價卻變成 %d", price)
	}

	restoreBox := failOn(t, db, "warehouse_items", "INSERT", "")
	put := &WarehouseVisit{Moves: []WarehouseMove{{Item: WarehouseItem{AccountName: "late", WhType: 3, ItemID: 1, Count: 1}}}, Snap: snap}
	if err := NewWarehouseRepo(db).Move(ctx, put); err == nil {
		t.Error("存不進倉庫要回錯誤")
	}
	restoreBox()

	// 單件道具搬不過去，復原紀錄要留到下次
	const obj = minGeneratedWALItemObjectID + 5
	exec(`INSERT INTO character_items (char_id, item_id, count, obj_id) VALUES ($1, 1, 1, $2)`, a.ID, obj)
	wal := NewWALRepo(db)
	ok(t, wal.WriteWAL(ctx, []WALEntry{{TxType: "trade", FromChar: a.ID, ToChar: b.ID, ItemID: obj, Count: 1}}))
	still := func(when string) {
		t.Helper()
		if n, err := wal.RecoverWAL(ctx); err == nil || n != 0 {
			t.Errorf("%s：要回錯誤，卻處理了 %d 筆", when, n)
		}
		if count(t, db, `SELECT char_id FROM character_items WHERE obj_id = $1`, obj) != int64(a.ID) || count(t, db, `SELECT COUNT(*) FROM economic_wal WHERE NOT processed`) != 1 {
			t.Errorf("%s：道具要還在原主身上，紀錄也要留著", when)
		}
	}
	restore := failOn(t, db, "character_items", "UPDATE", "")
	still("搬不過去")
	restore()
	failCommit(t, db, "economic_wal", "UPDATE")
	still("提交失敗")
	exec(`ALTER TABLE economic_wal RENAME COLUMN gold_amount TO gone`)
	if _, err := wal.RecoverWAL(ctx); err == nil {
		t.Error("讀不到紀錄要回錯誤")
	}

	failCommit(t, db, "clans", "INSERT")
	if _, err := NewClanRepo(db).CreateClan(ctx, a.ID, "甲", "新盟", 0); err == nil || count(t, db, `SELECT COUNT(*) FROM clans`) != 0 {
		t.Error("提交失敗時不可以留下血盟")
	}

	exec(`ALTER TABLE clan_matching_apclist RENAME COLUMN pc_name TO gone`)
	if _, _, err := NewClanMatchingRepo(db).LoadAll(ctx); err == nil {
		t.Error("讀不到申請要回錯誤")
	}

	// 沒有村莊的人不會重算福利金，欄位是空的就讀不出來
	exec(`ALTER TABLE characters ALTER town_pay DROP NOT NULL`)
	exec(`UPDATE characters SET town_pay = NULL WHERE id = $1`, b.ID)
	if pays, err := NewTownRepo(db).SettleMonth(ctx, []TownResident{{CharID: b.ID}}); err == nil || pays != nil {
		t.Error("讀不到福利金要回錯誤")
	}

	if err := chars.saveJSON(ctx, saveBookmarksSQL, "甲", func() {}); err == nil {
		t.Error("不能存的資料要回錯誤")
	}
}

func TestPurgeStopsAtTheDayItCannotDrop(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	part := must[[]string](t)(collect(ctx, db.Pool, func(s *string) []any { return []any{s} },
		`SELECT inhrelid::regclass::text FROM pg_inherits WHERE inhparent = 'item_flow'::regclass`))[0]
	if _, err := db.Pool.Exec(ctx, `CREATE VIEW watching AS SELECT * FROM `+part); err != nil {
		t.Fatal(err)
	}
	if n, err := NewItemFlowRepo(db).Purge(ctx, time.Now().AddDate(0, 0, 9)); err == nil || n != 0 {
		t.Errorf("那一天還有人在用、丟不掉，卻回報丟了 %d 天", n)
	}
}

func TestStartupFailures(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if _, err := NewDB(ctx, config.DatabaseConfig{DSN: db.Pool.Config().ConnString()}, zap.NewNop()); err == nil {
		t.Error("連線數是 0 要回錯誤")
	}
	// 同名函式參數完全相符，會蓋過系統內建的
	if _, err := db.Pool.Exec(ctx, `CREATE FUNCTION hashtextextended(text, int) RETURNS bigint LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected'; END $$`); err != nil {
		t.Fatal(err)
	}
	if lease, _, err := NewAccountRepo(db).BeginOnlineState(ctx); err == nil || lease != nil {
		t.Error("拿不到鎖要回錯誤")
	}

	saved := migrations
	defer func() { migrations = saved }()
	migrations = embed.FS{}
	if _, err := LatestMigration(); err == nil {
		t.Error("沒有內建的資料庫版本要回錯誤")
	}
}

func TestPetNamesAreUniqueIgnoringCase(t *testing.T) {
	db := testDB(t)
	repo := NewPetRepo(db)
	ok(t, repo.Save(t.Context(), &PetRow{ItemObjID: 1, Name: "Lucky"}))
	if !must[bool](t)(repo.NameExists(t.Context(), "lucky")) || must[bool](t)(repo.NameExists(t.Context(), "luck")) {
		t.Error("大小寫不同也算同一個名字，只有部分相同不算")
	}
}

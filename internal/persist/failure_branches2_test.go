package persist

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// JSON 欄位被寫成錯誤型別時，讀取要回錯誤，不可吞掉。
func TestLoadJSONColumnsRejectWrongType(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	chars := NewCharacterRepo(db)
	must[*AccountRow](t)(NewAccountRepo(db).Create(ctx, "json", "pw-123456", "", ""))
	c := &CharacterRow{AccountName: "json", Name: "壞資料", Level: 1, HP: 1, MaxHP: 1, MapID: 4}
	ok(t, chars.Create(ctx, c))
	for _, col := range []string{"bookmarks", "known_spells", "map_times"} {
		if _, err := db.Pool.Exec(ctx, `UPDATE characters SET `+col+` = '"壞"'::jsonb WHERE id = $1`, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := chars.LoadBookmarks(ctx, c.Name); err == nil {
		t.Error("書籤型別錯誤要回錯誤")
	}
	if _, err := chars.LoadKnownSpells(ctx, c.Name); err == nil {
		t.Error("已學魔法型別錯誤要回錯誤")
	}
	if _, err := chars.LoadMapTimes(ctx, c.Name); err == nil {
		t.Error("地圖時間型別錯誤要回錯誤")
	}
}

// 各資料表寫入失敗時，交易型操作都回錯誤。
func TestTransactionalWritesReportStatementFailure(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	must[*AccountRow](t)(NewAccountRepo(db).Create(ctx, "tx", "pw-123456", "", ""))
	c := &CharacterRow{AccountName: "tx", Name: "交易", Level: 1, HP: 1, MaxHP: 1, MapID: 4}
	ok(t, NewCharacterRepo(db).Create(ctx, c))
	snap := InventorySnapshot{CharID: c.ID, Inv: world.NewInventory(), Equip: &world.Equipment{}}

	fail := func(name, table, event string, op func() error) {
		t.Helper()
		restore := failOn(t, db, table, event, "")
		defer restore()
		if err := op(); err == nil {
			t.Errorf("%s：%s %s 失敗要回錯誤", name, event, table)
		}
	}
	fail("新增初始道具", "character_items", "INSERT", func() error {
		return NewItemRepo(db).AddNewItems(ctx, c.ID, []NewItem{{ItemID: 1, Count: 1}})
	})
	fail("城堡寶庫", "castles", "UPDATE", func() error {
		return NewCastleRepo(db).UpdatePublicMoneyWithInventory(ctx, 1, 1, snap)
	})
	fail("拍賣出價", "auction_board", "UPDATE", func() error {
		return NewAuctionRepo(db).PlaceBidWithInventory(ctx, 1, 1, "x", c.ID, 0, snap, nil)
	})
	fail("狀態存檔", "character_buffs", "DELETE", func() error {
		return NewBuffRepo(db).SaveBuffs(ctx, c.ID, nil)
	})

	// 整筆取出倉庫道具時，刪除空列失敗要回錯誤
	wh := NewWarehouseRepo(db)
	id := store(t, wh, WarehouseItem{AccountName: "tx", WhType: 3, ItemID: 40010, Count: 1})
	fail("取出倉庫", "warehouse_items", "DELETE", func() error {
		return wh.Move(ctx, &WarehouseVisit{Moves: []WarehouseMove{{RowID: id, Delta: -1}}, Snap: nobody})
	})
}

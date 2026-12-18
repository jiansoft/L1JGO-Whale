package persist

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 多個角色的背包寫在同一個交易：任何一個失敗全部回滾。
func TestSaveInventoriesIsAtomic(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if _, err := NewAccountRepo(db).Create(ctx, "multi", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	a := &CharacterRow{AccountName: "multi", Name: "甲", Level: 1}
	b := &CharacterRow{AccountName: "multi", Name: "乙", Level: 1}
	ok(t, NewCharacterRepo(db).Create(ctx, a))
	ok(t, NewCharacterRepo(db).Create(ctx, b))
	repo := NewItemRepo(db)
	mk := func(id, objID int32) InventorySnapshot {
		inv := world.NewInventory()
		inv.AddItemWithID(objID, 40010, 1, "藥水", 0, 0, false, 1)
		return InventorySnapshot{CharID: id, Inv: inv, Equip: &world.Equipment{}}
	}
	ok(t, repo.SaveInventories(ctx, mk(a.ID, 720000001), mk(b.ID, 720000002)))
	count := func(id int32) int { return len(must[[]ItemRow](t)(repo.LoadByCharID(ctx, id))) }
	if count(a.ID) != 1 || count(b.ID) != 1 {
		t.Fatal("兩人都應寫入")
	}

	restore := failOn(t, db, "character_items", "INSERT", "NEW.obj_id = 720000004")
	defer restore()
	if err := repo.SaveInventories(ctx, mk(a.ID, 720000003), mk(b.ID, 720000004)); err == nil {
		t.Fatal("第二人寫入失敗要回傳錯誤")
	}
	rows := must[[]ItemRow](t)(repo.LoadByCharID(ctx, a.ID))
	if len(rows) != 1 || rows[0].ObjID != 720000001 {
		t.Fatalf("失敗要整筆回滾，甲目前 %+v", rows)
	}
	ok(t, repo.SaveInventories(ctx))
}

package persist

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 整份背包用 pgx.Batch 一次寫入：大量道具全數寫入；任一筆失敗整份回滾，保留上次的存檔。
func TestSaveInventoryBatch(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if _, err := NewAccountRepo(db).Create(ctx, "batch", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	hero := &CharacterRow{AccountName: "batch", Name: "批次", Level: 1}
	ok(t, NewCharacterRepo(db).Create(ctx, hero))
	items := NewItemRepo(db)

	inv := world.NewInventory()
	for i := range int32(250) {
		inv.AddItemWithID(700_000_000+i, 40010, 1, "藥水", 0, 0, false, 1)
	}
	ok(t, items.SaveInventory(ctx, hero.ID, inv, &world.Equipment{}))
	if rows := must[[]ItemRow](t)(items.LoadByCharID(ctx, hero.ID)); len(rows) != 250 {
		t.Fatalf("寫入 %d 件，預期 250", len(rows))
	}

	// 第 3 件寫入失敗：前面的刪除與寫入都要回滾
	smaller := world.NewInventory()
	for i := range int32(5) {
		smaller.AddItemWithID(710_000_000+i, 40010, 1, "藥水", 0, 0, false, 1)
	}
	restore := failOn(t, db, "character_items", "INSERT", "NEW.obj_id = 710000002")
	if err := items.SaveInventory(ctx, hero.ID, smaller, &world.Equipment{}); err == nil {
		t.Fatal("中途失敗應回傳錯誤")
	}
	restore()
	if rows := must[[]ItemRow](t)(items.LoadByCharID(ctx, hero.ID)); len(rows) != 250 {
		t.Fatalf("失敗後應保留上次存檔，剩 %d 件", len(rows))
	}
}

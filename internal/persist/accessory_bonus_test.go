package persist

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 飾品強化加成要跟著道具存檔，並在倉庫存取之間保留。
func TestAccessoryBonusPersistsInInventoryAndWarehouse(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	must[*AccountRow](t)(NewAccountRepo(db).Create(ctx, "acc", "pw-123456", "", ""))
	c := &CharacterRow{AccountName: "acc", Name: "飾品", Level: 1}
	ok(t, NewCharacterRepo(db).Create(ctx, c))
	repo := NewItemRepo(db)

	const remain = 359_999 // 時限裝備的剩餘秒數也要一起保留
	bonus := world.AccessoryBonus{EarthMR: 1, FireMR: 2, WaterMR: 3, WindMR: 4, HPR: 1, MPR: 1, HP: 4, MP: 5, MDef: 1, SP: 1}
	inv := world.NewInventory()
	inv.AddItemWithID(730000001, 20250, 1, "項鍊", 0, 0, false, 1)
	inv.AddItemWithID(730000002, 20254, 1, "無加成", 0, 0, false, 1)
	inv.FindByObjectID(730000001).Acc = bonus
	inv.FindByObjectID(730000001).RemainTime = remain
	ok(t, repo.SaveInventories(ctx, InventorySnapshot{CharID: c.ID, Inv: inv, Equip: &world.Equipment{}}))

	rows := must[[]ItemRow](t)(repo.LoadByCharID(ctx, c.ID))
	got := map[int32]world.AccessoryBonus{}
	for _, r := range rows {
		got[r.ObjID] = world.AccessoryBonusFrom(r.AccBonus)
		if want := map[int32]int32{730000001: remain}[r.ObjID]; r.RemainTime != want {
			t.Errorf("背包道具 %d 剩餘時間 %d，應為 %d", r.ObjID, r.RemainTime, want)
		}
	}
	if got[730000001] != bonus || !got[730000002].IsZero() {
		t.Fatalf("背包加成 %+v", got)
	}

	wh := NewWarehouseRepo(db)
	id := must[int32](t)(wh.Deposit(ctx, WarehouseItem{AccountName: "acc", CharName: "飾品", WhType: 3, ItemID: 20250, Count: 1, AccBonus: bonus.Slice(), RemainTime: remain}))
	plain := must[int32](t)(wh.Deposit(ctx, WarehouseItem{AccountName: "acc", CharName: "飾品", WhType: 3, ItemID: 20254, Count: 1}))
	items := must[[]WarehouseItem](t)(wh.Load(ctx, "acc", 3))
	for _, it := range items {
		switch it.ID {
		case id:
			if !slices.Equal(it.AccBonus, bonus.Slice()) || it.RemainTime != remain {
				t.Fatalf("倉庫加成 %v、剩餘時間 %d", it.AccBonus, it.RemainTime)
			}
		case plain:
			if !world.AccessoryBonusFrom(it.AccBonus).IsZero() {
				t.Fatalf("無加成的道具不應有加成 %v", it.AccBonus)
			}
		}
	}
	byChar := must[[]WarehouseItem](t)(wh.LoadByCharName(ctx, "飾品", 3))
	if len(byChar) != 2 {
		t.Fatalf("依角色名載入 %d 筆", len(byChar))
	}
	for _, it := range byChar {
		if it.ID == id && it.RemainTime != remain {
			t.Errorf("依角色名載入的剩餘時間 %d", it.RemainTime)
		}
	}
}

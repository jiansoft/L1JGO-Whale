package persist

import (
	"context"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 家具依道具存位置；道具已經不在的紀錄，載入時要清掉。
func TestFurnitureRepo(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	repo := NewFurnitureRepo(db)
	must[*AccountRow](t)(NewAccountRepo(db).Create(ctx, "furniture", "password", "", ""))
	owner := &CharacterRow{AccountName: "furniture", Name: "屋主", Level: 1}
	ok(t, NewCharacterRepo(db).Create(ctx, owner))
	inv := world.NewInventory()
	inv.Items = append(inv.Items,
		&world.InvItem{ObjectID: 700000001, ItemID: 41383, Count: 1},
		&world.InvItem{ObjectID: 700000002, ItemID: 41384, Count: 1})
	ok(t, NewItemRepo(db).SaveInventory(ctx, owner.ID, inv, &world.Equipment{}))

	statue := Furniture{ItemObjID: 700000001, NpcID: 80109, X: 33368, Y: 32651, MapID: 4}
	desk := Furniture{ItemObjID: 700000002, NpcID: 80110, X: 32770, Y: 32800, MapID: 5001}
	lost := Furniture{ItemObjID: 700000003, NpcID: 80111, X: 33369, Y: 32651, MapID: 4}
	ok(t, repo.Save(ctx, desk), repo.Save(ctx, statue), repo.Save(ctx, lost))
	statue.X = 33370
	ok(t, repo.Save(ctx, statue))
	if got := must[[]Furniture](t)(repo.LoadAll(ctx)); !slices.Equal(got, []Furniture{statue, desk}) {
		t.Fatalf("重複存要覆寫，沒有道具的要清掉：%+v", got)
	}

	ok(t, repo.Delete(ctx, statue.ItemObjID), repo.Delete(ctx, statue.ItemObjID))
	if got := must[[]Furniture](t)(repo.LoadAll(ctx)); !slices.Equal(got, []Furniture{desk}) {
		t.Fatalf("只應收回雕像：%+v", got)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := repo.LoadAll(canceled); err == nil {
		t.Fatal("查詢失敗應回傳錯誤")
	}
}

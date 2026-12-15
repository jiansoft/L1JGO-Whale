package system

import (
	"testing"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 沒有打變更標記的背包異動（交易、倉庫、商店、撿丟）也要被自動存檔寫入。
func TestAutoSaveDetectsInventoryChanges(t *testing.T) {
	db := newFlowDB(t)
	w := newFullWorld(t)
	chars, items := persist.NewCharacterRepo(db), persist.NewItemRepo(db)
	ctx := t.Context()
	if _, err := persist.NewAccountRepo(db).Create(ctx, "存檔", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	row := &persist.CharacterRow{AccountName: "存檔", Name: "存檔", Level: 1}
	if err := chars.Create(ctx, row); err != nil {
		t.Fatal(err)
	}
	p := w.player(t, row.ID, "存檔")
	sys := NewPersistenceSystem(w.deps.World, chars, items, persist.NewBuffRepo(db), persist.NewWALRepo(db), w.deps.Log, 1)
	autoSave := func() int32 {
		p.Dirty = false
		sys.Update(0)
		rows, err := items.LoadByCharID(ctx, row.ID)
		if err != nil {
			t.Fatal(err)
		}
		var gold int32
		for _, r := range rows {
			if r.ItemID == world.AdenaItemID {
				gold += r.Count
			}
		}
		return gold
	}

	autoSave()
	give(t, w.deps, p, world.AdenaItemID, 500)
	if got := autoSave(); got != 500 {
		t.Fatalf("拿到金幣後存檔=%d，應為 500", got)
	}
	// 直接改數量是扣款常見的寫法
	p.Inv.FindByItemID(world.AdenaItemID).Count -= 200
	if got := autoSave(); got != 300 {
		t.Fatalf("扣款後存檔=%d，應為 300", got)
	}
}

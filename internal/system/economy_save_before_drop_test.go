package system

import (
	"testing"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 道具落到地上之前先存背包；存檔失敗就取消，崩潰後以舊存檔重放才不會複製。
func TestDropSavesInventoryFirst(t *testing.T) {
	db := newFlowDB(t)
	seedFlowChars(t, db, 1)
	deps := newFlowDeps(t)
	deps.ItemRepo = persist.NewItemRepo(db)
	s := NewItemGroundSystem(deps)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	deps.World.UpdatePosition(p.SessionID, 33000, 33000, 4, 0)
	potion := give(t, deps, p, itemPotion, 10)

	restore := failOn(t, db, "character_items", "INSERT")
	s.DropItem(sess, p, potion.ObjectID, 4)
	dagger := give(t, deps, p, itemDagger, 1)
	s.DropItem(sess, p, dagger.ObjectID, 1) // 整件丟（背包還有藥水，存檔仍會寫入而失敗）
	if total(p, itemPotion) != 10 || total(p, itemDagger) != 1 || len(deps.World.GetNearbyGroundItems(p.X, p.Y, p.MapID)) != 0 {
		t.Fatalf("存檔失敗要取消 身上=%d", total(p, itemPotion))
	}
	restore()

	s.DropItem(sess, p, potion.ObjectID, 4)
	rows, err := deps.ItemRepo.LoadByCharID(t.Context(), 1)
	if err != nil || total(p, itemPotion) != 6 || len(rows) != 2 || rows[0].Count != 6 {
		t.Fatalf("存檔成功 身上=%d 資料庫=%v err=%v", total(p, itemPotion), rows, err)
	}
}

// 放上交易視窗（已從背包扣除）的道具，存檔時仍算在主人身上。
func TestInventoryForSaveKeepsTradeItems(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.TradeItems = []*world.InvItem{{ObjectID: 5, ItemID: 40, Count: 1}}
	if n := len(w.deps.World.InventoryForSave(p).Items); n != 1 {
		t.Fatalf("交易中的道具要一起存，實際 %d", n)
	}
	if err := saveInventoriesNow(w.deps, p); err != nil {
		t.Fatal(err)
	}
}

// PK 掉落同樣先存背包，存檔失敗就不掉。
func TestPKDropCancelledWhenSaveFails(t *testing.T) {
	db := newFlowDB(t)
	seedFlowChars(t, db, 1)
	w := newFullWorld(t)
	w.deps.ItemRepo = persist.NewItemRepo(db)
	victim := w.player(t, 1, "甲")
	death := w.deps.Death.(*DeathSystem)
	give(t, w.deps, victim, 1, 1)
	give(t, w.deps, victim, itemPotion, 5) // 背包不會是空的，存檔一定有寫入

	restore := failOn(t, db, "character_items", "INSERT")
	for range 30 {
		death.dropOneItem(victim, reasonPKDrop)
	}
	restore()
	if total(victim, 1) != 1 || total(victim, itemPotion) != 5 {
		t.Fatal("存檔失敗不可掉落")
	}
}

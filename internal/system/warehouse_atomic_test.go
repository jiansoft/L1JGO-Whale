package system

import (
	"context"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// savedInventory 回傳資料庫中角色背包的道具：道具編號 → 總數。
func savedInventory(t *testing.T, db *persist.DB, charID int32) map[int32]int32 {
	t.Helper()
	rows, err := persist.NewItemRepo(db).LoadByCharID(context.Background(), charID)
	if err != nil {
		t.Fatal(err)
	}
	out := map[int32]int32{}
	for _, r := range rows {
		out[r.ItemID] += r.Count
	}
	return out
}

// 倉庫存入、領出後背包立刻寫入資料庫（與倉庫資料列同一個交易），
// 當機時道具不會同時留在倉庫與上次存檔的背包裡。
func TestWarehouseTransferSavesInventoryAtomically(t *testing.T) {
	db := newFlowDB(t)
	seedFlowChars(t, db, 1)
	deps := newFlowDeps(t)
	deps.WarehouseRepo = persist.NewWarehouseRepo(db)
	deps.Config.Gameplay.WarehousePersonalFee = 30
	s := NewWarehouseSystem(deps)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	give(t, deps, p, world.AdenaItemID, 100)
	dagger := give(t, deps, p, itemDagger, 1)
	potion := give(t, deps, p, itemPotion, 50)
	s.OpenWarehouse(sess, p, 9000, handler.WhTypePersonal)

	s.HandleWarehouseOp(sess, dwords(dagger.ObjectID, 1, potion.ObjectID, 20), opDeposit, 2, p)
	if inv := savedInventory(t, db, 1); inv[itemDagger] != 0 || inv[itemPotion] != 30 || inv[world.AdenaItemID] != 100 {
		t.Fatalf("存入後資料庫背包=%v", inv)
	}
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 10), opDeposit, 1, p) // 併入既有堆疊
	if inv := savedInventory(t, db, 1); inv[itemPotion] != 20 {
		t.Fatalf("堆疊存入後資料庫背包=%v", inv)
	}

	// 背包寫入失敗：倉庫資料列一起回滾，記憶體背包還原。
	restore := failOn(t, db, "character_items", "INSERT")
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 5), opDeposit, 1, p)
	s.HandleWarehouseOp(sess, dwords(cached(p, itemDagger).TempObjID, 1), opWithdraw, 1, p)
	restore()
	if total(p, itemPotion) != 20 || total(p, itemDagger) != 0 || total(p, world.AdenaItemID) != 100 {
		t.Fatalf("失敗後背包要還原：藥水=%d 匕首=%d 金幣=%d", total(p, itemPotion), total(p, itemDagger), total(p, world.AdenaItemID))
	}
	if got := stored(t, deps, "甲", handler.WhTypePersonal); got[itemPotion][0] != 30 || len(got[itemDagger]) != 1 {
		t.Fatalf("失敗後倉庫要回滾：%v", got)
	}
	if cached(p, itemDagger) == nil || cached(p, itemPotion).Count != 30 {
		t.Fatal("失敗後倉庫快取不可變動")
	}

	// 領出：道具與手續費在同一個交易內寫入。
	s.HandleWarehouseOp(sess, dwords(cached(p, itemDagger).TempObjID, 1, cached(p, itemPotion).TempObjID, 30), opWithdraw, 2, p)
	inv := savedInventory(t, db, 1)
	if inv[itemDagger] != 1 || inv[itemPotion] != 50 || inv[world.AdenaItemID] != 70 {
		t.Fatalf("領出後資料庫背包=%v", inv)
	}
	if total(p, world.AdenaItemID) != 70 {
		t.Fatalf("手續費只收一次：金幣=%d", total(p, world.AdenaItemID))
	}
}

// 城堡寶庫存提款與背包同一個交易；寫入失敗時金幣與寶庫都還原。
func TestCastleTreasurySavesInventoryAtomically(t *testing.T) {
	db := newFlowDB(t)
	seedFlowChars(t, db, 1)
	deps := newFlowDeps(t)
	deps.CastleRepo = persist.NewCastleRepo(db)
	s := NewCastleSystem(deps)
	ci := s.GetCastle(1)
	ci.OwnerClanID, ci.PublicMoney = 9, 0
	p, sess := newFlowPlayer(t, deps, 1, "盟主")
	p.ClanID, p.ClanRank = 9, world.ClanRankPrince
	give(t, deps, p, world.AdenaItemID, 1000)

	s.Deposit(sess, p, 1, 400)
	if inv := savedInventory(t, db, 1); inv[world.AdenaItemID] != 600 || ci.PublicMoney != 400 {
		t.Fatalf("存款後資料庫背包=%v 寶庫=%d", inv, ci.PublicMoney)
	}
	s.Deposit(sess, p, 1, 600) // 全部存入，金幣格移除
	if p.Inv.FindByItemID(world.AdenaItemID) != nil || savedInventory(t, db, 1)[world.AdenaItemID] != 0 {
		t.Fatal("全部存入後背包不應有金幣")
	}
	s.Withdraw(sess, p, 1, 300)
	if inv := savedInventory(t, db, 1); inv[world.AdenaItemID] != 300 || ci.PublicMoney != 700 {
		t.Fatalf("提款後資料庫背包=%v 寶庫=%d", inv, ci.PublicMoney)
	}

	restore := failOn(t, db, "character_items", "INSERT")
	s.Deposit(sess, p, 1, 100)
	s.Withdraw(sess, p, 1, 100)
	restore()
	if total(p, world.AdenaItemID) != 300 || ci.PublicMoney != 700 {
		t.Fatalf("失敗後要還原：身上=%d 寶庫=%d", total(p, world.AdenaItemID), ci.PublicMoney)
	}
	var money int64
	if err := db.Pool.QueryRow(context.Background(), `SELECT public_money FROM castles WHERE castle_id = 1`).Scan(&money); err != nil || money != 700 {
		t.Fatalf("資料庫寶庫=%d err=%v", money, err)
	}

	// 背包全部提出的金幣格在失敗時要被移除
	s.Deposit(sess, p, 1, 300)
	restore = failOn(t, db, "character_items", "INSERT")
	s.Withdraw(sess, p, 1, 50)
	restore()
	if p.Inv.FindByItemID(world.AdenaItemID) != nil || ci.PublicMoney != 1000 {
		t.Fatal("新增的金幣格在失敗時要移除")
	}
}

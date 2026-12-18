package persist

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"

	"github.com/l1jgo/server/internal/config"
)

// 倉庫與城堡寶庫異動和整份背包同一個交易提交；任一步失敗全部回滾。
func TestTransfersWithInventory(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	must[*AccountRow](t)(NewAccountRepo(db).Create(ctx, "wh", "pw", "", ""))
	hero := &CharacterRow{AccountName: "wh", Name: "倉管"}
	ok(t, NewCharacterRepo(db).Create(ctx, hero))
	items := NewItemRepo(db)
	wh := NewWarehouseRepo(db)

	inv := world.NewInventory()
	inv.AddItem(40010, 7, "藥水", 0, 0, true, 1)
	snap := InventorySnapshot{CharID: hero.ID, Inv: inv, Equip: &world.Equipment{}}
	saved := func() int32 {
		t.Helper()
		var n int32
		for _, r := range must[[]ItemRow](t)(items.LoadByCharID(ctx, hero.ID)) {
			n += r.Count
		}
		return n
	}

	id := must[int32](t)(wh.DepositWithInventory(ctx, WarehouseItem{AccountName: "wh", WhType: 3, ItemID: 40010, Count: 3}, snap))
	if saved() != 7 {
		t.Fatalf("存入後背包=%d", saved())
	}
	inv.Items[0].Count = 5
	ok(t, wh.AddToStackWithInventory(ctx, id, 2, snap))
	if saved() != 5 {
		t.Fatalf("堆疊後背包=%d", saved())
	}
	if err := wh.AddToStackWithInventory(ctx, id+999, 1, snap); err == nil {
		t.Fatal("堆疊到不存在的資料列要失敗")
	}
	inv.Items[0].Count = 6
	if removed := must[bool](t)(wh.WithdrawWithInventory(ctx, id, 1, snap)); removed {
		t.Fatal("還有剩餘不應整列刪除")
	}
	if removed := must[bool](t)(wh.WithdrawWithInventory(ctx, id, 4, snap)); !removed || saved() != 6 {
		t.Fatalf("全部領出要刪除資料列 removed=%v 背包=%d", removed, saved())
	}
	if _, err := wh.WithdrawWithInventory(ctx, id, 1, snap); err == nil {
		t.Fatal("已領完的資料列不可再領")
	}

	// 背包寫入失敗（角色不存在，外鍵錯誤）：倉庫資料列一起回滾。
	bad := InventorySnapshot{CharID: hero.ID + 999, Inv: inv, Equip: &world.Equipment{}}
	if _, err := wh.DepositWithInventory(ctx, WarehouseItem{AccountName: "wh", WhType: 3, ItemID: 40010, Count: 1}, bad); err == nil {
		t.Fatal("背包寫入失敗要回錯誤")
	}
	if rows := must[[]WarehouseItem](t)(wh.Load(ctx, "wh", 3)); len(rows) != 0 {
		t.Fatalf("失敗後倉庫不可留下資料列：%d", len(rows))
	}
	id = must[int32](t)(wh.Deposit(ctx, WarehouseItem{AccountName: "wh", WhType: 3, ItemID: 40010, Count: 2}))
	if err := wh.AddToStackWithInventory(ctx, id, 1, bad); err == nil {
		t.Fatal("堆疊時背包寫入失敗要回錯誤")
	}
	if _, err := wh.WithdrawWithInventory(ctx, id, 2, bad); err == nil {
		t.Fatal("領出時背包寫入失敗要回錯誤")
	}
	if rows := must[[]WarehouseItem](t)(wh.Load(ctx, "wh", 3)); len(rows) != 1 || rows[0].Count != 2 {
		t.Fatalf("失敗後倉庫要回滾：%+v", rows)
	}

	castles := NewCastleRepo(db)
	ok(t, castles.UpdatePublicMoneyWithInventory(ctx, 1, 1234, snap))
	states := must[[]CastleState](t)(castles.LoadAll(ctx))
	if states[0].PublicMoney != 1234 && states[0].CastleID == 1 {
		t.Fatalf("寶庫=%d", states[0].PublicMoney)
	}
	if err := castles.UpdatePublicMoneyWithInventory(ctx, 999, 1, snap); err == nil {
		t.Fatal("不存在的城堡要失敗")
	}
	if err := castles.UpdatePublicMoneyWithInventory(ctx, 1, 1, bad); err == nil {
		t.Fatal("背包寫入失敗要回錯誤")
	}

	// 連線已關閉：開交易就失敗。
	closed, err := NewDB(ctx, config.DatabaseConfig{DSN: db.Pool.Config().ConnString(), MaxOpenConns: 1}, zap.NewNop())
	if err != nil {
		t.Fatal("連線失敗")
	}
	closed.Close()
	if _, err := NewWarehouseRepo(closed).Withdraw(ctx, id, 1); err == nil {
		t.Fatal("關閉的連線要回錯誤")
	}
	if err := NewCastleRepo(closed).UpdatePublicMoneyWithInventory(ctx, 1, 1, snap); err == nil {
		t.Fatal("關閉的連線要回錯誤")
	}
}

package persist

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/world"
)

func TestPlaceBidWithInventory(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if _, err := db.Pool.Exec(ctx, `DELETE FROM auction_board`); err != nil {
		t.Fatal(err)
	}
	if _, err := NewAccountRepo(db).Create(ctx, "bid", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	chars, items, repo := NewCharacterRepo(db), NewItemRepo(db), NewAuctionRepo(db)
	a := &CharacterRow{AccountName: "bid", Name: "出價甲", Level: 1}
	b := &CharacterRow{AccountName: "bid", Name: "出價乙", Level: 1}
	ok(t, chars.Create(ctx, a), chars.Create(ctx, b))
	ok(t, repo.InsertAuction(ctx, &AuctionEntry{HouseID: 262145, HouseName: "屋", Deadline: time.Now().Add(time.Hour), Price: 1000}))

	bag := func(charID int32, gold int32) InventorySnapshot {
		inv := world.NewInventory()
		inv.AddItemWithID(0, world.AdenaItemID, gold, "金幣", 0, 0, true, 1)
		return InventorySnapshot{CharID: charID, Inv: inv, Equip: &world.Equipment{}}
	}
	gold := func(charID int32) (sum int32) {
		for _, r := range must[[]ItemRow](t)(items.LoadByCharID(ctx, charID)) {
			sum += r.Count
		}
		return sum
	}

	ok(t, repo.PlaceBidWithInventory(ctx, 262145, 1000, a.Name, a.ID, 0, bag(a.ID, 4000), nil))
	// 前一位在線：寫入其背包快照
	online := bag(a.ID, 5000)
	ok(t, repo.PlaceBidWithInventory(ctx, 262145, 1500, b.Name, b.ID, a.ID, bag(b.ID, 500), &BidRefund{CharID: a.ID, Amount: 1000, Online: &online}))
	if gold(a.ID) != 5000 || gold(b.ID) != 500 {
		t.Fatalf("甲=%d 乙=%d", gold(a.ID), gold(b.ID))
	}
	// 前一位離線：直接加到存檔金幣
	ok(t, repo.PlaceBidWithInventory(ctx, 262145, 2000, a.Name, a.ID, b.ID, bag(a.ID, 3000), &BidRefund{CharID: b.ID, Amount: 1500}))
	if gold(b.ID) != 2000 {
		t.Fatalf("離線退款後乙=%d", gold(b.ID))
	}
	// 出價者不符：拒絕
	if err := repo.PlaceBidWithInventory(ctx, 262145, 2500, b.Name, b.ID, b.ID, bag(b.ID, 0), nil); !errors.Is(err, ErrBidRejected) {
		t.Fatalf("出價者不符應拒絕：%v", err)
	}
	// 退款失敗：整筆回滾
	restore := failOn(t, db, "character_items", "UPDATE", "")
	if err := repo.PlaceBidWithInventory(ctx, 262145, 2500, b.Name, b.ID, a.ID, bag(b.ID, 0), &BidRefund{CharID: a.ID, Amount: 2000}); err == nil {
		t.Fatal("退款失敗應回傳錯誤")
	}
	restore()
	if gold(b.ID) != 2000 {
		t.Fatalf("回滾後乙=%d", gold(b.ID))
	}
	// 已截止：拒絕；背包寫入失敗也回傳錯誤
	if _, err := db.Pool.Exec(ctx, `UPDATE auction_board SET deadline = NOW() - INTERVAL '1 second'`); err != nil {
		t.Fatal(err)
	}
	if err := repo.PlaceBidWithInventory(ctx, 262145, 2500, b.Name, b.ID, a.ID, bag(b.ID, 0), nil); !errors.Is(err, ErrBidRejected) {
		t.Fatalf("截止後應拒絕：%v", err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE auction_board SET deadline = NOW() + INTERVAL '1 hour'`); err != nil {
		t.Fatal(err)
	}
	restore = failOn(t, db, "character_items", "INSERT", "")
	err1 := repo.PlaceBidWithInventory(ctx, 262145, 2500, b.Name, b.ID, a.ID, bag(b.ID, 1), nil)
	err2 := repo.PlaceBidWithInventory(ctx, 262145, 2500, b.Name, b.ID, a.ID, bag(b.ID, 0), &BidRefund{CharID: a.ID, Amount: 1, Online: &online})
	restore()
	if err1 == nil || err2 == nil {
		t.Fatal("背包寫入失敗應回傳錯誤")
	}
	ctxDone, cancel := context.WithCancel(ctx)
	cancel()
	if err := repo.PlaceBidWithInventory(ctxDone, 262145, 1, "", 0, 0, bag(b.ID, 0), nil); err == nil {
		t.Fatal("無法開始交易應回傳錯誤")
	}
}

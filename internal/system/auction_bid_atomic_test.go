package system

import (
	"context"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/world"
)

// 出價：截止後拒絕；出價、扣款、退款同一個交易，立即寫進資料庫；寫入失敗時記憶體還原。
func TestAuctionBidIsAtomic(t *testing.T) {
	deps, repo, db := newAuctionFlowDB(t)
	s := NewAuctionSystem(deps.World, deps, repo)
	a, _ := newFlowPlayer(t, deps, 1, "甲")
	b, _ := newFlowPlayer(t, deps, 2, "乙")
	give(t, deps, a, world.AdenaItemID, 5000)
	give(t, deps, b, world.AdenaItemID, 1500)
	if !s.CreateSale(saleEntry(0, "", time.Now().Add(time.Hour))) {
		t.Fatal("上架失敗")
	}

	if !s.PlaceBid(a.Session, a, flowHouse, 1000) {
		t.Fatal("出價失敗")
	}
	if _, sum := storedAdena(t, deps, a.CharID); sum != 4000 {
		t.Fatalf("扣款要立即寫進資料庫，存檔金幣=%d", sum)
	}
	// 乙出價用光金幣：整疊移除；甲在線，退款立即寫進甲的存檔
	if !s.PlaceBid(b.Session, b, flowHouse, 1500) || b.Inv.FindByItemID(world.AdenaItemID) != nil {
		t.Fatal("出價失敗或金幣沒有整疊移除")
	}
	if _, sum := storedAdena(t, deps, a.CharID); sum != 5000 || total(a, world.AdenaItemID) != 5000 {
		t.Fatalf("退款要同時寫進記憶體與資料庫：存檔=%d 身上=%d", sum, total(a, world.AdenaItemID))
	}

	// 資料庫上的出價者已被別處改掉：拒絕，記憶體不變
	if _, err := db.Pool.Exec(context.Background(), `UPDATE auction_board SET bidder_id = 999`); err != nil {
		t.Fatal(err)
	}
	if s.PlaceBid(a.Session, a, flowHouse, 2000) {
		t.Fatal("出價者已變動時應拒絕")
	}
	if total(a, world.AdenaItemID) != 5000 || b.Inv.FindByItemID(world.AdenaItemID) != nil {
		t.Fatalf("失敗後要還原記憶體：甲=%d", total(a, world.AdenaItemID))
	}
	if _, err := db.Pool.Exec(context.Background(), `UPDATE auction_board SET bidder_id = 2`); err != nil {
		t.Fatal(err)
	}

	// 背包寫入失敗：整筆回滾，出價者與前一位出價者的金幣都不變
	restore := failOn(t, db, "character_items", "INSERT")
	if s.PlaceBid(a.Session, a, flowHouse, 2000) {
		t.Fatal("寫入失敗時應回傳失敗")
	}
	restore()
	if total(a, world.AdenaItemID) != 5000 || b.Inv.FindByItemID(world.AdenaItemID) != nil || s.GetEntry(flowHouse).BidderID != b.CharID {
		t.Fatal("寫入失敗後記憶體要還原")
	}
	if e := reloaded(deps, repo); e.BidderID != b.CharID || e.Price != 1500 {
		t.Fatalf("資料庫出價不可變動：%+v", e)
	}

	// 已截止、尚未結算：不接受出價
	s.GetEntry(flowHouse).Deadline = time.Now().Add(-time.Second)
	if s.PlaceBid(a.Session, a, flowHouse, 3000) || total(a, world.AdenaItemID) != 5000 {
		t.Fatal("截止後不可出價")
	}
}

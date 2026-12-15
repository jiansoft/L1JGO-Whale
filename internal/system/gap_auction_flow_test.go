package system

// 拍賣在資料庫寫入失敗時的金幣安全。

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/world"
)

// 結標時刪除拍賣紀錄失敗，下一輪會重試；賣家只能拿到一次款項。
func TestAuctionSettlementPaysSellerOnlyOnce(t *testing.T) {
	deps, repo, db := newAuctionFlowDB(t)
	s := NewAuctionSystem(deps.World, deps, repo)
	seller, _ := newFlowPlayer(t, deps, 1001, "賣家")
	buyer, _ := newFlowPlayer(t, deps, 1002, "買家")
	entry := saleEntry(seller.CharID, seller.Name, time.Now().Add(-time.Minute))
	entry.Bidder, entry.BidderID = buyer.Name, buyer.CharID
	s.CreateSale(entry)

	restore := failOn(t, db, "auction_board", "DELETE")
	for range 3 {
		settle(s)
	}
	if got := total(seller, world.AdenaItemID); got != 0 {
		t.Fatalf("紀錄還沒刪掉就付款，賣家已收 %d", got)
	}
	restore()
	settle(s)
	settle(s)
	if got := total(seller, world.AdenaItemID); got != 900 {
		t.Fatalf("賣家應收一次 900，實得 %d", got)
	}
	if s.GetEntry(flowHouse) != nil || reloaded(deps, repo) != nil {
		t.Fatal("拍賣應結束")
	}
}

// 其他結標分支寫入失敗時保留紀錄，恢復後完成。
func TestAuctionKeepsEntryWhenWritesFail(t *testing.T) {
	deps, repo, db := newAuctionFlowDB(t)
	s := NewAuctionSystem(deps.World, deps, repo)
	buyer, _ := newFlowPlayer(t, deps, 1002, "買家")
	for _, c := range []struct {
		name            string
		ownerID, bidder int32
		event           string
	}{
		{"新屋主", 0, buyer.CharID, "DELETE"},
		{"流標", 1001, 0, "DELETE"},
		{"延期", 0, 0, "UPDATE"},
	} {
		entry := saleEntry(c.ownerID, "", time.Now().Add(-time.Minute))
		if c.ownerID != 0 {
			entry.OldOwner = "不在線上"
		}
		if c.bidder != 0 {
			entry.Bidder, entry.BidderID = buyer.Name, c.bidder
		}
		s.CreateSale(entry)
		deadline := s.GetEntry(flowHouse).Deadline
		restore := failOn(t, db, "auction_board", c.event)
		settle(s)
		restore()
		if got := s.GetEntry(flowHouse); got == nil || !got.Deadline.Equal(deadline) {
			t.Fatalf("%s：寫入失敗應原樣保留", c.name)
		}
		if _, err := db.Pool.Exec(t.Context(), `DELETE FROM auction_board`); err != nil {
			t.Fatal(err)
		}
		delete(s.entries, flowHouse)
	}
}

// 出價寫入失敗時不可扣款。
func TestAuctionBidNotChargedWhenWriteFails(t *testing.T) {
	deps, repo, db := newAuctionFlowDB(t)
	s := NewAuctionSystem(deps.World, deps, repo)
	p, _ := newFlowPlayer(t, deps, 1001, "甲")
	give(t, deps, p, world.AdenaItemID, 100_000)
	s.CreateSale(saleEntry(0, "", time.Now().Add(time.Hour)))
	restore := failOn(t, db, "auction_board", "UPDATE")
	defer restore()
	if s.PlaceBid(p.Session, p, flowHouse, 5000) || total(p, world.AdenaItemID) != 100_000 {
		t.Fatal("寫入失敗不可扣款")
	}
}

package system

import (
	"context"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

const flowHouse int32 = 262145

func newAuctionFlow(t *testing.T) (*handler.Deps, *persist.AuctionRepo) {
	t.Helper()
	db := newFlowDB(t)
	// migrations 會灌入各城鎮的初始拍賣，測試自己建資料
	if _, err := db.Pool.Exec(context.Background(), `DELETE FROM auction_board`); err != nil {
		t.Fatal(err)
	}
	return newFlowDeps(t), persist.NewAuctionRepo(db)
}

func saleEntry(ownerID int32, owner string, deadline time.Time) *persist.AuctionEntry {
	return &persist.AuctionEntry{
		HouseID: flowHouse, HouseName: "測試小屋", HouseArea: 40, Location: "奇岩",
		Price: 1000, OldOwner: owner, OldOwnerID: ownerID, Deadline: deadline,
	}
}

// reloaded 從資料庫重新建立系統，確認狀態有落地。
func reloaded(deps *handler.Deps, repo *persist.AuctionRepo) *persist.AuctionEntry {
	return NewAuctionSystem(deps.World, deps, repo).GetEntry(flowHouse)
}

func settle(s *AuctionSystem) {
	s.elapsed = auctionSettleTicks - 1
	s.Update(0)
}

func TestAuctionBidRefundsPreviousBidder(t *testing.T) {
	deps, repo := newAuctionFlow(t)
	s := NewAuctionSystem(deps.World, deps, repo)
	a, _ := newFlowPlayer(t, deps, 1, "甲")
	b, _ := newFlowPlayer(t, deps, 2, "乙")
	give(t, deps, a, world.AdenaItemID, 5000)
	give(t, deps, b, world.AdenaItemID, 5000)

	if s.PlaceBid(a.Session, a, flowHouse, 1000) {
		t.Fatal("沒有這筆拍賣")
	}
	if !s.CreateSale(saleEntry(0, "", time.Now().Add(time.Hour))) || s.CreateSale(saleEntry(0, "", time.Now())) || s.CreateSale(nil) {
		t.Fatal("同一小屋只能上架一次")
	}
	if s.PlaceBid(a.Session, a, flowHouse, 999) || s.PlaceBid(a.Session, a, flowHouse, 9999) {
		t.Fatal("低於底價或金幣不足應失敗")
	}
	if !s.PlaceBid(a.Session, a, flowHouse, 1000) || s.PlaceBid(b.Session, b, flowHouse, 1000) {
		t.Fatal("首次出價可等於底價，之後必須更高")
	}
	if !s.PlaceBid(b.Session, b, flowHouse, 2000) {
		t.Fatal("出價失敗")
	}
	if total(a, world.AdenaItemID) != 5000 || total(b, world.AdenaItemID) != 3000 {
		t.Fatalf("甲=%d 乙=%d", total(a, world.AdenaItemID), total(b, world.AdenaItemID))
	}
	if s.IsAlreadyBidding("甲") || !s.IsAlreadyBidding("乙") {
		t.Fatal("競標中身分判斷錯誤")
	}
	if e := reloaded(deps, repo); e == nil || e.Price != 2000 || e.BidderID != b.CharID {
		t.Fatalf("資料庫=%+v", e)
	}
}

func TestAuctionSettlement(t *testing.T) {
	past := time.Now().Add(-time.Minute)
	t.Run("有屋主有得標者", func(t *testing.T) {
		deps, repo := newAuctionFlow(t)
		s := NewAuctionSystem(deps.World, deps, repo)
		seller, _ := newFlowPlayer(t, deps, 1, "甲")
		buyer, _ := newFlowPlayer(t, deps, 2, "乙")
		give(t, deps, seller, world.AdenaItemID, 1)
		give(t, deps, buyer, world.AdenaItemID, 5000)
		sellerClan := &world.ClanInfo{ClanID: 1, ClanName: "賣方", HasHouse: flowHouse}
		buyerClan := &world.ClanInfo{ClanID: 2, ClanName: "買方"}
		deps.World.Clans.AddClan(sellerClan)
		deps.World.Clans.AddClan(buyerClan)
		seller.ClanID, buyer.ClanID = 1, 2

		s.CreateSale(saleEntry(seller.CharID, seller.Name, time.Now().Add(time.Hour)))
		s.PlaceBid(buyer.Session, buyer, flowHouse, 3000)
		settle(s) // 尚未到期
		if s.GetEntry(flowHouse) == nil {
			t.Fatal("未到期不可結算")
		}
		s.GetEntry(flowHouse).Deadline = past
		settle(s)
		if total(seller, world.AdenaItemID) != 2701 || buyerClan.HasHouse != flowHouse || sellerClan.HasHouse != 0 {
			t.Fatalf("賣方金=%d 買方屋=%d 賣方屋=%d", total(seller, world.AdenaItemID), buyerClan.HasHouse, sellerClan.HasHouse)
		}
		if reloaded(deps, repo) != nil {
			t.Fatal("結標後應刪除紀錄")
		}
	})
	t.Run("無屋主有得標者", func(t *testing.T) {
		deps, repo := newAuctionFlow(t)
		s := NewAuctionSystem(deps.World, deps, repo)
		buyer, _ := newFlowPlayer(t, deps, 2, "乙")
		give(t, deps, buyer, world.AdenaItemID, 5000)
		clan := &world.ClanInfo{ClanID: 2, ClanName: "買方"}
		deps.World.Clans.AddClan(clan)
		buyer.ClanID = 2
		s.CreateSale(saleEntry(0, "", time.Now().Add(time.Hour)))
		s.PlaceBid(buyer.Session, buyer, flowHouse, 1500)
		s.GetEntry(flowHouse).Deadline = past
		settle(s)
		if clan.HasHouse != flowHouse || reloaded(deps, repo) != nil || total(buyer, world.AdenaItemID) != 3500 {
			t.Fatalf("屋=%d 金=%d", clan.HasHouse, total(buyer, world.AdenaItemID))
		}
	})
	t.Run("有屋主無人出價", func(t *testing.T) {
		deps, repo := newAuctionFlow(t)
		s := NewAuctionSystem(deps.World, deps, repo)
		s.CreateSale(saleEntry(1, "甲", past))
		settle(s)
		if s.GetEntry(flowHouse) != nil || reloaded(deps, repo) != nil {
			t.Fatal("流標應下架")
		}
	})
	t.Run("無屋主無人出價", func(t *testing.T) {
		deps, repo := newAuctionFlow(t)
		s := NewAuctionSystem(deps.World, deps, repo)
		s.CreateSale(saleEntry(0, "", past))
		settle(s)
		e := reloaded(deps, repo)
		if e == nil || !e.Deadline.After(time.Now()) {
			t.Fatalf("應延期 %+v", e)
		}
	})
}

// 回歸測試；標記 Skip 者是尚未修正的缺陷。

func TestAuctionRefundWhenBidderSpentAllAdena(t *testing.T) {
	deps, repo := newAuctionFlow(t)
	s := NewAuctionSystem(deps.World, deps, repo)
	a, _ := newFlowPlayer(t, deps, 1, "甲")
	b, _ := newFlowPlayer(t, deps, 2, "乙")
	all := give(t, deps, a, world.AdenaItemID, 1000)
	give(t, deps, b, world.AdenaItemID, 5000)
	s.CreateSale(saleEntry(0, "", time.Now().Add(time.Hour)))
	s.PlaceBid(a.Session, a, flowHouse, 1000)
	a.Inv.RemoveItem(all.ObjectID, 0) // 花光後金幣道具從背包消失
	s.PlaceBid(b.Session, b, flowHouse, 2000)
	if got := total(a, world.AdenaItemID); got != 1000 {
		t.Fatalf("被超過出價後應退回 1000，實得 %d", got)
	}
}

func TestAuctionPaysSellerWithoutAdena(t *testing.T) {
	deps, repo := newAuctionFlow(t)
	s := NewAuctionSystem(deps.World, deps, repo)
	seller, _ := newFlowPlayer(t, deps, 1, "甲")
	buyer, _ := newFlowPlayer(t, deps, 2, "乙")
	give(t, deps, buyer, world.AdenaItemID, 5000)
	s.CreateSale(saleEntry(seller.CharID, seller.Name, time.Now().Add(time.Hour)))
	s.PlaceBid(buyer.Session, buyer, flowHouse, 3000)
	s.GetEntry(flowHouse).Deadline = time.Now().Add(-time.Minute)
	settle(s)
	if got := total(seller, world.AdenaItemID); got != 2700 || !seller.Dirty {
		t.Fatalf("賣家應收 2700，實得 %d", got)
	}
}

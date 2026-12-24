package system

import (
	"context"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

const stackCap = world.MaxStackCount

// 退款與退還道具不能拒收，超過上限時停在上限，不可溢位成負數。
func TestAddItemClampsAtStackLimit(t *testing.T) {
	deps := newFlowDeps(t)
	p, _ := newFlowPlayer(t, deps, 1, "甲")
	give(t, deps, p, world.AdenaItemID, stackCap-1)
	give(t, deps, p, world.AdenaItemID, stackCap)
	if got := total(p, world.AdenaItemID); got != stackCap {
		t.Fatalf("金幣=%d", got)
	}
}

func TestPickupOverStackLimitLeavesItemOnGround(t *testing.T) {
	deps := newFlowDeps(t)
	s := NewItemGroundSystem(deps)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	p.X = 33000
	deps.World.UpdatePosition(p.SessionID, 33000, 33000, 4, 0)
	potion := give(t, deps, p, itemPotion, 10)
	s.DropItem(sess, p, potion.ObjectID, 10)
	give(t, deps, p, itemPotion, stackCap-5)
	items := deps.World.GetNearbyGroundItems(p.X, p.Y, p.MapID)
	s.PickupItem(sess, p, items[0].ID)
	if total(p, itemPotion) != stackCap-5 || len(deps.World.GetNearbyGroundItems(p.X, p.Y, p.MapID)) != 1 {
		t.Fatalf("超過上限不可撿取，身上=%d", total(p, itemPotion))
	}
}

func TestTradeOverStackLimitIsCancelled(t *testing.T) {
	s, deps, a, b := newTradeFlow(t)
	give(t, deps, a, world.AdenaItemID, 100)
	give(t, deps, b, world.AdenaItemID, stackCap-50)
	openTrade(s, a, b)
	s.AddItem(a.Session, a, 0, 100)
	s.Accept(a.Session, a)
	s.Accept(b.Session, b)
	if total(a, world.AdenaItemID) != 100 || total(b, world.AdenaItemID) != stackCap-50 || a.TradePartnerID != 0 {
		t.Fatalf("應取消交易並退還，甲=%d 乙=%d", total(a, world.AdenaItemID), total(b, world.AdenaItemID))
	}
}

func TestPrivateShopRespectsStackLimit(t *testing.T) {
	s, deps, owner, visitor := newShopFlow(t)
	potion := give(t, deps, owner, itemPotion, 10)
	give(t, deps, owner, world.AdenaItemID, stackCap)
	give(t, deps, visitor, world.AdenaItemID, 1000)
	s.SetupShop(owner, []*world.PrivateShopSell{{ItemObjectID: potion.ObjectID, SellTotal: 10, SellPrice: 10}},
		[]*world.PrivateShopBuy{{ItemObjectID: potion.ObjectID, ItemID: itemPotion, BuyTotal: 5, BuyPrice: 10}}, nil)
	visitor.ShopPartnerCount = 1
	s.ExecuteBuy(visitor, owner, []handler.ShopBuyOrder{{Order: 0, Count: 1}}) // 店主金幣已滿

	full := give(t, deps, visitor, itemPotion, stackCap)
	s.ExecuteSell(visitor, owner, []handler.ShopSellOrder{{Order: 0, Count: 1, ItemObjID: full.ObjectID}}) // 店主藥水放得下
	if total(owner, itemPotion) != 11 || total(visitor, world.AdenaItemID) != 1010 {
		t.Fatalf("店主藥水=%d 客人金=%d", total(owner, itemPotion), total(visitor, world.AdenaItemID))
	}
	give(t, deps, owner, itemPotion, stackCap)
	s.ExecuteSell(visitor, owner, []handler.ShopSellOrder{{Order: 0, Count: 1, ItemObjID: full.ObjectID}}) // 店主藥水已滿
	if total(owner, world.AdenaItemID) != stackCap-10 || total(visitor, world.AdenaItemID) != 1010 {
		t.Fatalf("超過上限不可成交，店主金=%d 客人金=%d", total(owner, world.AdenaItemID), total(visitor, world.AdenaItemID))
	}
}

func TestNpcShopRespectsStackLimit(t *testing.T) {
	s, deps, p := newNpcShopFlow(t)
	potion := give(t, deps, p, itemPotion, 10)
	give(t, deps, p, world.AdenaItemID, stackCap-100)

	// 每個賣 30，放得下 3 個；第二筆超過上限，道具要留在身上
	s.SellToNpc(p.Session, dwords(potion.ObjectID, 3, potion.ObjectID, 1), 2, p, flowShop)
	if total(p, itemPotion) != 7 || total(p, world.AdenaItemID) != stackCap-10 {
		t.Fatalf("藥水=%d 金=%d", total(p, itemPotion), total(p, world.AdenaItemID))
	}
	give(t, deps, p, itemPotion, stackCap-8)
	gold := total(p, world.AdenaItemID)
	s.BuyFromNpc(p.Session, dwords(0, 1, 0, 1), 2, p, flowShop, nil)
	if total(p, itemPotion) != stackCap-1 || total(p, world.AdenaItemID) != gold {
		t.Fatalf("超過上限不可購買，藥水=%d 金=%d", total(p, itemPotion), total(p, world.AdenaItemID))
	}
}

func TestWarehouseRespectsStackLimit(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	give(t, deps, p, world.AdenaItemID, 1000)
	potion := give(t, deps, p, itemPotion, stackCap)
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, stackCap-5), opDeposit, 1, p)
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 5), opDeposit, 1, p) // 倉庫剛好到上限
	give(t, deps, p, itemPotion, 1)
	s.HandleWarehouseOp(sess, dwords(p.Inv.FindByItemID(itemPotion).ObjectID, 1), opDeposit, 1, p)
	got := stored(t, deps, "甲", handler.WhTypePersonal)
	if total(p, itemPotion) != 1 || len(got[itemPotion]) != 1 || got[itemPotion][0] != stackCap {
		t.Fatalf("超過上限不可存入，身上=%d 倉庫=%v", total(p, itemPotion), got)
	}

	s.HandleWarehouseOp(sess, dwords(cached(p, itemPotion).TempObjID, stackCap), opWithdraw, 1, p)
	if total(p, itemPotion) != 1 || cached(p, itemPotion).Count != stackCap {
		t.Fatalf("超過上限不可領出，身上=%d", total(p, itemPotion))
	}
}

func TestCastleRespectsStackLimit(t *testing.T) {
	db := newFlowDB(t)
	seedFlowChars(t, db, 1, 2)
	deps := newFlowDeps(t)
	deps.ItemCreate = NewItemCreateSystem(deps)
	deps.CastleRepo = persist.NewCastleRepo(db)
	s := NewCastleSystem(deps)
	ci := s.GetCastle(1)
	ci.OwnerClanID, ci.PublicMoney = 9, 500
	p, sess := newFlowPlayer(t, deps, 1, "盟主")
	p.ClanID, p.ClanRank = 9, world.ClanRankPrince

	give(t, deps, p, world.AdenaItemID, stackCap-100)
	s.Withdraw(sess, p, 1, 500)
	if ci.PublicMoney != 500 || total(p, world.AdenaItemID) != stackCap-100 {
		t.Fatalf("超過上限不可提款，國庫=%d 身上=%d", ci.PublicMoney, total(p, world.AdenaItemID))
	}
	s.Deposit(sess, p, 1, stackCap-100)
	if p.Inv.FindByItemID(world.AdenaItemID) != nil {
		t.Fatal("金幣全部存入後不應留下 0 個的金幣")
	}
}

func TestOfflineRefundClampsAtStackLimit(t *testing.T) {
	deps, repo, db := newAuctionFlowDB(t)
	row := offlineChar(t, deps, db, "離線者")
	for range 2 {
		if err := repo.RefundOfflineGold(context.Background(), row.ID, int64(stackCap)-1); err != nil {
			t.Fatal(err)
		}
	}
	if stacks, sum := storedAdena(t, deps, row.ID); stacks != 1 || sum != stackCap {
		t.Fatalf("金幣疊數=%d 總數=%d", stacks, sum)
	}
}

// 召喚中的寵物項鍊、魔法娃娃與擺著的家具，不可經由倉庫、商店、丟棄、刪除或 PK 掉落離開背包。
func TestItemInUseCannotLeaveInventory(t *testing.T) {
	s, deps, owner, visitor := newShopFlow(t)
	w, wdeps := newWarehouseFlow(t)
	wp, wsess := newFlowPlayer(t, wdeps, 1, "甲")
	item := give(t, wdeps, wp, itemDagger, 1)
	wdeps.World.AddPet(&world.PetInfo{ID: 9001, OwnerCharID: wp.CharID, ItemObjID: item.ObjectID})
	w.HandleWarehouseOp(wsess, dwords(item.ObjectID, 1), opDeposit, 1, wp)
	if total(wp, itemDagger) != 1 {
		t.Fatal("寵物項鍊不可存入倉庫")
	}
	placed := give(t, wdeps, wp, itemDagger, 1)
	wdeps.World.AddFurnitureNpc(placed.ObjectID, 9003)
	w.HandleWarehouseOp(wsess, dwords(placed.ObjectID, 1), opDeposit, 1, wp)
	ground := NewItemGroundSystem(wdeps)
	ground.DropItem(wsess, wp, placed.ObjectID, 1)
	ground.DestroyItem(wsess, wp, placed.ObjectID, 1)
	if wp.Inv.FindByObjectID(placed.ObjectID) == nil {
		t.Fatal("擺著的家具要先收回")
	}

	used := give(t, deps, owner, itemDagger, 1)
	deps.World.AddDoll(&world.DollInfo{ID: 9002, OwnerCharID: owner.CharID, ItemObjID: used.ObjectID})
	give(t, deps, visitor, world.AdenaItemID, 1000)
	s.SetupShop(owner, []*world.PrivateShopSell{{ItemObjectID: used.ObjectID, SellTotal: 1, SellPrice: 10}}, nil, nil)
	visitor.ShopPartnerCount = 1
	s.ExecuteBuy(visitor, owner, []handler.ShopBuyOrder{{Order: 0, Count: 1}})

	deps.ItemCreate = NewItemCreateSystem(deps)
	NewShopSystem(deps).SellToNpc(owner.Session, dwords(used.ObjectID, 1), 1, owner, flowShop)

	NewDeathSystem(deps).dropOneItem(owner, reasonDeathDrop)
	if total(owner, itemDagger) != 1 {
		t.Fatal("使用中的魔法娃娃道具不應離開背包")
	}
}

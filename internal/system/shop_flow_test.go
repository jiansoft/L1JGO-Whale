package system

import (
	"math"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func newNpcShopFlow(t *testing.T) (*ShopSystem, *handler.Deps, *world.PlayerInfo) {
	t.Helper()
	deps := newFlowDeps(t)
	deps.ItemCreate = NewItemCreateSystem(deps)
	p, _ := newFlowPlayer(t, deps, 1, "甲")
	p.Str, p.Con = 100, 100 // 避免負重限制干擾
	return NewShopSystem(deps), deps, p
}

var flowShop = &data.Shop{
	SellingItems:    []*data.ShopItem{{ItemID: itemPotion, SellingPrice: 100, PackCount: 1}, {ItemID: itemDagger, SellingPrice: 1000, PackCount: 1}},
	PurchasingItems: []*data.ShopItem{{ItemID: itemPotion, PurchasingPrice: 30}, {ItemID: itemDagger, PurchasingPrice: 400}},
}

func TestNpcShopBuyChargesPriceAndTax(t *testing.T) {
	s, deps, p := newNpcShopFlow(t)
	give(t, deps, p, world.AdenaItemID, 10_000)
	buy := func(pairs ...int32) { s.BuyFromNpc(p.Session, dwords(pairs...), len(pairs)/2, p, flowShop, nil) }

	buy(0, 3) // 300 + 戰爭稅 15%
	if total(p, itemPotion) != 3 || total(p, world.AdenaItemID) != 9655 {
		t.Fatalf("藥水=%d 金=%d", total(p, itemPotion), total(p, world.AdenaItemID))
	}
	buy(1, -5) // 負數量視為 1
	if total(p, itemDagger) != 1 || total(p, world.AdenaItemID) != 8505 {
		t.Fatalf("匕首=%d 金=%d", total(p, itemDagger), total(p, world.AdenaItemID))
	}
	buy(9, 1, -1, 1) // 序號不存在
	buy(1, 100)      // 金幣不足
	s.BuyFromNpc(p.Session, dwords(), 0, p, flowShop, nil)
	s.BuyFromNpc(p.Session, dwords(), 101, p, flowShop, nil)
	if total(p, itemDagger) != 1 || total(p, world.AdenaItemID) != 8505 {
		t.Fatalf("不合法的購買不應扣款 金=%d", total(p, world.AdenaItemID))
	}
}

func TestNpcShopBuyRejectsWhenFullOrTooHeavy(t *testing.T) {
	s, deps, p := newNpcShopFlow(t)
	give(t, deps, p, world.AdenaItemID, 2_000_000_000)
	s.BuyFromNpc(p.Session, dwords(1, 300), 1, p, flowShop, nil)     // 超過背包格數
	s.BuyFromNpc(p.Session, dwords(0, 100_000), 1, p, flowShop, nil) // 超過負重
	deps.ItemCreate = nil
	s.BuyFromNpc(p.Session, dwords(0, 1), 1, p, flowShop, nil)
	if total(p, itemDagger) != 0 || total(p, itemPotion) != 0 || total(p, world.AdenaItemID) != 2_000_000_000 {
		t.Fatalf("買不成就不可扣款 金=%d", total(p, world.AdenaItemID))
	}
}

func TestNpcShopSell(t *testing.T) {
	s, deps, p := newNpcShopFlow(t)
	potion := give(t, deps, p, itemPotion, 10)
	dagger := give(t, deps, p, itemDagger, 1)
	mithril := give(t, deps, p, itemMithril, 5) // NPC 不收

	s.SellToNpc(p.Session, dwords(potion.ObjectID, 4, mithril.ObjectID, 5, 999999, 1), 3, p, flowShop)
	if total(p, itemPotion) != 6 || total(p, itemMithril) != 5 || total(p, world.AdenaItemID) != 120 {
		t.Fatalf("藥水=%d 米索莉=%d 金=%d", total(p, itemPotion), total(p, itemMithril), total(p, world.AdenaItemID))
	}
	// 超量只賣持有量；同一物件重複送出不會重複給錢
	s.SellToNpc(p.Session, dwords(potion.ObjectID, 999, potion.ObjectID, 999, dagger.ObjectID, -1), 3, p, flowShop)
	if total(p, itemPotion) != 0 || total(p, itemDagger) != 0 || total(p, world.AdenaItemID) != 700 {
		t.Fatalf("藥水=%d 匕首=%d 金=%d", total(p, itemPotion), total(p, itemDagger), total(p, world.AdenaItemID))
	}
	s.SellToNpc(p.Session, dwords(), 0, p, flowShop)
	s.SellToNpc(p.Session, dwords(), 101, p, flowShop)
}

// 回歸測試。

func TestNpcShopSellRejectsProtectedItems(t *testing.T) {
	for name, mark := range map[string]func(*world.InvItem){
		"裝備中": func(it *world.InvItem) { it.Equipped = true },
		"封印":  func(it *world.InvItem) { it.Bless = 129 },
	} {
		t.Run(name, func(t *testing.T) {
			s, deps, p := newNpcShopFlow(t)
			dagger := give(t, deps, p, itemDagger, 1)
			mark(dagger)
			s.SellToNpc(p.Session, dwords(dagger.ObjectID, 1), 1, p, flowShop)
			if total(p, itemDagger) != 1 {
				t.Fatal("受保護的道具被賣掉了")
			}
		})
	}
}

func TestNpcShopBuyHugeQuantityIsOverWeight(t *testing.T) {
	s, deps, p := newNpcShopFlow(t)
	give(t, deps, p, world.AdenaItemID, 2_000_000_000)
	s.BuyFromNpc(p.Session, dwords(0, 5_000_000), 1, p, flowShop, nil)
	if got := total(p, itemPotion); got != 0 {
		t.Fatalf("超過負重仍買到 %d 個", got)
	}
}

func TestInventoryWeightDoesNotOverflow(t *testing.T) {
	_, deps, p := newNpcShopFlow(t)
	give(t, deps, p, itemPotion, 2_000_000_000)
	if w := p.Inv.TotalWeight(); w != math.MaxInt32 || !p.Inv.IsOverWeight(1, world.PlayerMaxWeight(p)) {
		t.Fatalf("總負重=%d", w)
	}
}

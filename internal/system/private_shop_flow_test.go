package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func newShopFlow(t *testing.T) (s *PrivateShopSystem, deps *handler.Deps, owner, visitor *world.PlayerInfo) {
	t.Helper()
	deps = newFlowDeps(t)
	s = NewPrivateShopSystem(deps)
	owner, _ = newFlowPlayer(t, deps, 1, "店主")
	visitor, _ = newFlowPlayer(t, deps, 2, "客人")
	return
}

func TestPrivateShopBuyMovesItemsAndGold(t *testing.T) {
	s, deps, owner, visitor := newShopFlow(t)
	dagger := give(t, deps, owner, itemDagger, 1)
	dagger.EnchantLvl = 6
	potion := give(t, deps, owner, itemPotion, 10)
	give(t, deps, visitor, world.AdenaItemID, 1000)
	s.SetupShop(owner, []*world.PrivateShopSell{
		{ItemObjectID: dagger.ObjectID, SellTotal: 1, SellPrice: 500},
		{ItemObjectID: potion.ObjectID, SellTotal: 10, SellPrice: 10},
	}, nil, []byte("shop"))
	if !owner.PrivateShop {
		t.Fatal("應進入擺攤狀態")
	}

	visitor.ShopPartnerCount = 1 // 客人看到的清單與目前不一致
	s.ExecuteBuy(visitor, owner, []handler.ShopBuyOrder{{Order: 0, Count: 1}})
	if total(visitor, itemDagger) != 0 {
		t.Fatal("清單數量不一致時不可成交")
	}

	visitor.ShopPartnerCount = 2
	s.ExecuteBuy(visitor, owner, []handler.ShopBuyOrder{{Order: -1, Count: 1}, {Order: 9, Count: 1}, {Order: 1, Count: 0}, {Order: 1, Count: 4}})
	if total(visitor, itemPotion) != 4 || total(owner, itemPotion) != 6 ||
		total(visitor, world.AdenaItemID) != 960 || total(owner, world.AdenaItemID) != 40 {
		t.Fatalf("部分購買 客人藥水=%d 金=%d 店主藥水=%d 金=%d", total(visitor, itemPotion),
			total(visitor, world.AdenaItemID), total(owner, itemPotion), total(owner, world.AdenaItemID))
	}

	// 剩 6 個，要求超量只給剩下的；匕首一併買走後商店自動關閉
	s.ExecuteBuy(visitor, owner, []handler.ShopBuyOrder{{Order: 1, Count: 99}, {Order: 0, Count: 1}})
	if total(visitor, itemPotion) != 10 || total(visitor, itemDagger) != 1 ||
		total(visitor, world.AdenaItemID) != 400 || total(owner, world.AdenaItemID) != 600 {
		t.Fatalf("全部買下 客人藥水=%d 匕首=%d 金=%d", total(visitor, itemPotion), total(visitor, itemDagger), total(visitor, world.AdenaItemID))
	}
	if visitor.Inv.FindByItemID(itemDagger).EnchantLvl != 6 || owner.PrivateShop || len(owner.ShopSellList) != 0 {
		t.Fatal("要保留強化值，售完後應收攤")
	}
}

// 買方拿不動時買不到；收購的店家拿不動時賣不出去。
func TestPrivateShopChecksWeight(t *testing.T) {
	s, deps, owner, visitor := newShopFlow(t)
	load := func(p *world.PlayerInfo) {
		p.Inv.AddItem(99999998, 1, "重物", 0, world.PlayerMaxWeight(p)*1000, false, 1)
		drainSkillTestPackets(p.Session)
	}
	potion := give(t, deps, owner, itemPotion, 10)
	give(t, deps, visitor, world.AdenaItemID, 1000)
	s.SetupShop(owner, []*world.PrivateShopSell{{ItemObjectID: potion.ObjectID, SellTotal: 10, SellPrice: 1}}, nil, nil)
	visitor.ShopPartnerCount = 1
	load(visitor)
	s.ExecuteBuy(visitor, owner, []handler.ShopBuyOrder{{Order: 0, Count: 5}})
	if total(visitor, itemPotion) != 0 || total(visitor, world.AdenaItemID) != 1000 || !hasServerMessage(drainSkillTestPackets(visitor.Session), 270) {
		t.Fatal("買方太重時不可成交，也不可扣錢")
	}

	s, deps, owner, visitor = newShopFlow(t)
	give(t, deps, owner, world.AdenaItemID, 1000)
	potion = give(t, deps, visitor, itemPotion, 10)
	s.SetupShop(owner, nil, []*world.PrivateShopBuy{{ItemID: itemPotion, BuyTotal: 10, BuyPrice: 1}}, nil)
	load(owner)
	s.ExecuteSell(visitor, owner, []handler.ShopSellOrder{{ItemObjID: potion.ObjectID, Order: 0, Count: 5}})
	if total(visitor, itemPotion) != 10 || total(visitor, world.AdenaItemID) != 0 || !hasServerMessage(drainSkillTestPackets(visitor.Session), 271) {
		t.Fatal("店家太重時不可成交")
	}
}

func TestPrivateShopBuyRejects(t *testing.T) {
	s, deps, owner, visitor := newShopFlow(t)
	potion := give(t, deps, owner, itemPotion, 10)
	sell := func(price int32) {
		s.SetupShop(owner, []*world.PrivateShopSell{{ItemObjectID: potion.ObjectID, SellTotal: 10, SellPrice: price}}, nil, nil)
		visitor.ShopPartnerCount = 1
	}
	buy := func(n int32) { s.ExecuteBuy(visitor, owner, []handler.ShopBuyOrder{{Order: 0, Count: n}}) }

	sell(100)
	buy(1) // 沒有金幣
	give(t, deps, visitor, world.AdenaItemID, 2_000_000_000)
	sell(1_000_000_000)
	buy(3) // 總價超過 20 億
	owner.ShopTradingLocked = true
	sell(1)
	owner.ShopTradingLocked = true
	buy(1) // 另一筆交易進行中
	owner.ShopTradingLocked = false
	owner.Inv.RemoveItem(potion.ObjectID, 8)
	buy(5) // 店主實際只剩 2 個
	owner.Inv.RemoveItem(potion.ObjectID, 2)
	buy(1) // 道具已不在
	s.SetupShop(owner, nil, nil, nil)
	buy(1)
	if total(visitor, itemPotion) != 0 || total(visitor, world.AdenaItemID) != 2_000_000_000 {
		t.Fatalf("不合法的購買不應成交 藥水=%d 金=%d", total(visitor, itemPotion), total(visitor, world.AdenaItemID))
	}
	s.CancelShopNotTradable(owner)
	s.CloseShop(owner)
	if owner.PrivateShop || owner.ShopSellList != nil {
		t.Fatal("收攤後應清除清單")
	}
}

func TestPrivateShopSell(t *testing.T) {
	s, deps, owner, visitor := newShopFlow(t)
	give(t, deps, owner, world.AdenaItemID, 100)
	potion := give(t, deps, visitor, itemPotion, 10)
	dagger := give(t, deps, visitor, itemDagger, 1)
	dagger.EnchantLvl = 2
	want := func() []*world.PrivateShopBuy {
		return []*world.PrivateShopBuy{
			{ItemID: itemPotion, BuyTotal: 8, BuyPrice: 10},
			{ItemID: itemDagger, EnchantLvl: 0, BuyTotal: 1, BuyPrice: 10},
		}
	}
	s.SetupShop(owner, nil, want(), nil)
	sell := func(obj, n int32, order int) {
		s.ExecuteSell(visitor, owner, []handler.ShopSellOrder{{ItemObjID: obj, Count: n, Order: order}})
	}
	sell(potion.ObjectID, 1, 9)  // 序號不存在
	sell(999999, 1, 0)           // 沒有這個道具
	sell(dagger.ObjectID, 1, 0)  // 道具種類不符
	sell(dagger.ObjectID, 1, 1)  // 強化值不符
	sell(potion.ObjectID, 99, 0) // 超過收購量只收 8 個
	if total(owner, itemPotion) != 8 || total(visitor, itemPotion) != 2 ||
		total(visitor, world.AdenaItemID) != 80 || total(owner, world.AdenaItemID) != 20 || total(owner, itemDagger) != 0 {
		t.Fatalf("收購後 店主藥水=%d 客人藥水=%d 客人金=%d 店主金=%d", total(owner, itemPotion),
			total(visitor, itemPotion), total(visitor, world.AdenaItemID), total(owner, world.AdenaItemID))
	}

	// 店主金幣不足時不成交
	s.SetupShop(owner, nil, []*world.PrivateShopBuy{{ItemID: itemPotion, BuyTotal: 2, BuyPrice: 50}}, nil)
	sell(potion.ObjectID, 2, 0)
	s.SetupShop(owner, nil, []*world.PrivateShopBuy{{ItemID: itemPotion, BuyTotal: 2, BuyPrice: 2_000_000_000}}, nil)
	sell(potion.ObjectID, 2, 0) // 總價超過上限
	owner.ShopTradingLocked = true
	sell(potion.ObjectID, 1, 0)
	owner.ShopTradingLocked = false
	if total(visitor, itemPotion) != 2 || total(owner, world.AdenaItemID) != 20 {
		t.Fatal("不合法的收購不應成交")
	}
	// 收購完成後自動收攤
	s.SetupShop(owner, nil, []*world.PrivateShopBuy{{ItemID: itemPotion, BuyTotal: 2, BuyPrice: 10}}, nil)
	sell(potion.ObjectID, 2, 0)
	if owner.PrivateShop || total(owner, itemPotion) != 10 {
		t.Fatalf("收購完應收攤 藥水=%d", total(owner, itemPotion))
	}
}

// 回歸測試。

func TestPrivateShopSellRejectsProtectedItems(t *testing.T) {
	for name, mark := range map[string]func(*world.InvItem){
		"裝備中": func(it *world.InvItem) { it.Equipped = true },
		"封印":  func(it *world.InvItem) { it.Bless = 129 },
	} {
		t.Run(name, func(t *testing.T) {
			s, deps, owner, visitor := newShopFlow(t)
			give(t, deps, owner, world.AdenaItemID, 100)
			dagger := give(t, deps, visitor, itemDagger, 1)
			mark(dagger)
			s.SetupShop(owner, nil, []*world.PrivateShopBuy{{ItemID: itemDagger, BuyTotal: 1, BuyPrice: 1}}, nil)
			s.ExecuteSell(visitor, owner, []handler.ShopSellOrder{{ItemObjID: dagger.ObjectID, Count: 1}})
			if total(owner, itemDagger) != 0 {
				t.Fatal("受保護的道具被收走了")
			}
		})
	}
}

func TestPrivateShopBuyRejectsItemProtectedAfterOpening(t *testing.T) {
	s, deps, owner, visitor := newShopFlow(t)
	dagger := give(t, deps, owner, itemDagger, 1)
	give(t, deps, visitor, world.AdenaItemID, 100)
	s.SetupShop(owner, []*world.PrivateShopSell{{ItemObjectID: dagger.ObjectID, SellTotal: 1, SellPrice: 10}}, nil, nil)
	visitor.ShopPartnerCount = 1
	dagger.Equipped = true
	s.ExecuteBuy(visitor, owner, []handler.ShopBuyOrder{{Order: 0, Count: 1}})
	if total(owner, itemDagger) != 1 || total(visitor, world.AdenaItemID) != 100 {
		t.Fatal("裝備中的道具不可被買走")
	}
}

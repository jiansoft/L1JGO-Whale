package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
)

// 天寶幣商城：金額上限、餘額不足、背包滿都不能買；買成功扣幣；給不出道具時退幣。
func TestShopCnBuyRules(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	shop := NewShopCnSystem(w.deps)
	t.Logf("天寶幣模板存在=%v", w.deps.Items.Get(handler.CnCurrencyItemID) != nil)
	coins := p.Inv.AddItem(handler.CnCurrencyItemID, 1000, "天寶幣", 0, 0, true, 0)
	potion := &data.ShopCnItem{ItemID: 40010, SellingPrice: 100}
	left := func() int32 {
		if c := p.Inv.FindByItemID(handler.CnCurrencyItemID); c != nil {
			return c.Count
		}
		return 0
	}

	shop.BuyCnItem(p.Session, p, &data.ShopCnItem{ItemID: 40010, SellingPrice: 2_000_000_000}, 2, 2)
	shop.BuyCnItem(p.Session, p, potion, 11, 11)
	if left() != 1000 || total(p, 40010) != 0 {
		t.Fatal("超過上限或餘額不足不應成交")
	}
	shop.BuyCnItem(p.Session, p, potion, 3, 3)
	if left() != 700 || total(p, 40010) != 3 {
		t.Fatalf("成交後 天寶幣=%d 藥水=%d", left(), total(p, 40010))
	}

	// 負重過重給不出道具：天寶幣要退回（模板存在時）
	if w.deps.Items.Get(handler.CnCurrencyItemID) != nil {
		heavy := findWearable(t, w.deps.Items, "armor")
		before := left()
		p.Inv.AddItem(99999998, 1, "重物", 0, 99999999, false, 0)
		shop.BuyCnItem(p.Session, p, &data.ShopCnItem{ItemID: heavy.ItemID, SellingPrice: 10}, 1, 1)
		if left() != before {
			t.Errorf("給不出道具應退回天寶幣：%d → %d", before, left())
		}
	}

	// 沒有道具建立器時直接放進背包，帶強化值
	bare := NewShopCnSystem(&handler.Deps{Items: w.deps.Items, World: w.deps.World, Log: w.deps.Log})
	bare.BuyCnItem(p.Session, p, &data.ShopCnItem{ItemID: 99999999, SellingPrice: 1, EnchantLevel: 4}, 1, 1)
	if it := p.Inv.FindByItemID(99999999); it == nil || it.EnchantLvl != 4 {
		t.Fatal("無模板道具應直接放入並帶強化值")
	}

	// 用光天寶幣時從背包移除
	coins.Count = 5
	bare.BuyCnItem(p.Session, p, &data.ShopCnItem{ItemID: 40010, SellingPrice: 5}, 1, 1)
	if p.Inv.FindByItemID(handler.CnCurrencyItemID) != nil {
		t.Fatal("天寶幣用完應移除")
	}

	// 背包滿
	p.Inv.AddItem(handler.CnCurrencyItemID, 100, "天寶幣", 0, 0, true, 0)
	for !p.Inv.IsFull() {
		p.Inv.AddItem(99999998, 1, "x", 0, 0, false, 0)
	}
	shop.BuyCnItem(p.Session, p, potion, 1, 1)
	if left() != 100 {
		t.Fatal("背包滿不應扣幣")
	}
}

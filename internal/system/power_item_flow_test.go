package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 強化物品商店：錢不夠、背包滿不能買；買到的道具帶強化、祝福與屬性；給不出道具時不能扣錢。
func TestPowerItemBuyRules(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	shop := NewPowerItemSystem(w.deps)
	sword := findWearable(t, w.deps.Items, "sword")
	offer := &data.PowerShopItem{ItemID: sword.ItemID, Price: 1000, EnchantLvl: 7, Bless: 1, AttrKind: 1, AttrLevel: 3}

	shop.BuyPowerItem(p.Session, p, offer)
	if total(p, sword.ItemID) != 0 {
		t.Fatal("沒錢不應買到")
	}
	give(t, w.deps, p, world.AdenaItemID, 2500)
	shop.BuyPowerItem(p.Session, p, offer)
	got := p.Inv.FindByItemID(sword.ItemID)
	if got == nil || got.EnchantLvl != 7 || got.Bless != 1 || got.AttrEnchantKind != 1 || got.AttrEnchantLevel != 3 || total(p, world.AdenaItemID) != 1500 {
		t.Fatalf("買到的道具=%+v 金幣=%d", got, total(p, world.AdenaItemID))
	}
	shop.BuyPowerItem(p.Session, p, &data.PowerShopItem{ItemID: 40010, Price: 100})
	if total(p, 40010) != 1 || total(p, world.AdenaItemID) != 1400 {
		t.Fatal("一般道具應照價購買")
	}

	// 負重過重給不出道具：金幣不能少
	heavy := findWearable(t, w.deps.Items, "armor")
	load := p.Inv.AddItem(99999998, 1, "重物", 0, 99999999, false, 0)
	before, count := total(p, world.AdenaItemID), total(p, heavy.ItemID)
	shop.BuyPowerItem(p.Session, p, &data.PowerShopItem{ItemID: heavy.ItemID, Price: 100, EnchantLvl: 1})
	if total(p, heavy.ItemID) != count || total(p, world.AdenaItemID) != before {
		t.Fatalf("給不出道具時不應扣錢：金幣 %d → %d，盔甲 %d → %d", before, total(p, world.AdenaItemID), count, total(p, heavy.ItemID))
	}

	// 沒有道具建立器時直接放進背包；花光金幣時金幣從背包移除
	p.Inv.RemoveItem(load.ObjectID, 0)
	bare := NewPowerItemSystem(&handler.Deps{Items: w.deps.Items, World: w.deps.World, Log: w.deps.Log})
	bare.BuyPowerItem(p.Session, p, &data.PowerShopItem{ItemID: 99999999, Price: total(p, world.AdenaItemID), AttrKind: 2, AttrLevel: 1})
	if it := p.Inv.FindByItemID(99999999); it == nil || it.AttrEnchantKind != 2 || p.Inv.FindByItemID(world.AdenaItemID) != nil {
		t.Fatal("無模板道具應直接放入，金幣用完應移除")
	}

	give(t, w.deps, p, world.AdenaItemID, 100)
	for !p.Inv.IsFull() {
		p.Inv.AddItem(99999998, 1, "x", 0, 0, false, 0)
	}
	shop.BuyPowerItem(p.Session, p, &data.PowerShopItem{ItemID: 40010, Price: 10})
	if total(p, world.AdenaItemID) != 100 {
		t.Fatal("背包滿不應扣錢")
	}
}

package system

// 撿取地上物品的距離、地圖、背包與負重限制。

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

func TestPickupRespectsDistanceMapBagAndWeight(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	ground := w.deps.ItemGround
	next := int32(900000)
	drop := func(dx, dy int32, itemID, count int32) int32 {
		next++
		w.deps.World.AddGroundItem(&world.GroundItem{ID: next, ItemID: itemID, Count: count, Name: "x",
			X: p.X + dx, Y: p.Y + dy, MapID: p.MapID, ShowID: p.ShowID})
		return next
	}
	pick := func(id int32) { ground.PickupItem(p.Session, p, id); w.drain() }

	// 四個方向的距離判定（含負向差）
	for _, c := range [][2]int32{{-4, 0}, {0, -4}, {4, 4}, {0, 9}} {
		pick(drop(c[0], c[1], 40010, 1))
	}
	if total(p, 40010) != 0 {
		t.Fatal("太遠不可撿")
	}
	for _, c := range [][2]int32{{-3, 0}, {0, -3}, {2, 3}} {
		pick(drop(c[0], c[1], 40010, 1))
	}
	if total(p, 40010) != 3 {
		t.Fatalf("近處應撿起 3 個：%d", total(p, 40010))
	}

	other := drop(0, 1, 40010, 1)
	w.deps.World.GetGroundItem(other).MapID = p.MapID + 1
	pick(other)
	other = drop(0, 1, 40010, 1)
	w.deps.World.GetGroundItem(other).ShowID = p.ShowID + 1
	pick(other)
	p.Dead = true
	pick(drop(0, 1, 40010, 1))
	p.Dead = false
	pick(999999999)
	if total(p, 40010) != 3 {
		t.Fatal("不同地圖、副本或死亡時不可撿")
	}

	// 堆疊上限與負重
	pick(drop(0, 1, 40010, world.MaxStackCount))
	pick(drop(0, 1, world.AdenaItemID, 1))
	heavy := drop(1, 0, 35, 1)
	w.deps.World.GetGroundItem(heavy).Item = &world.InvItem{ItemID: 35, Count: 1, Name: "劍", EnchantLvl: 7, Durability: 2}
	p.Str, p.Con = 1, 1
	before := p.Inv.Size()
	for range 40 {
		pick(drop(1, 0, 35, 1))
	}
	if p.Inv.Size() > before+40 {
		t.Fatal("背包數量異常")
	}
	p.Str, p.Con = 40, 40
	pick(heavy)
	var picked *world.InvItem
	for _, it := range p.Inv.Items {
		if it.ItemID == 35 && it.EnchantLvl == 7 {
			picked = it
		}
	}
	if picked == nil || picked.Durability != 2 {
		t.Fatal("撿起時應保留強化與耐久")
	}

	// 背包已滿
	for id := int32(100); !p.Inv.IsFull() && id < 90000; id++ {
		if info := w.deps.Items.Get(id); info != nil && !info.Stackable {
			p.Inv.AddItem(id, 1, info.Name, info.InvGfx, info.Weight, false, 1)
		}
	}
	full := drop(0, 1, 35, 1)
	pick(full)
	if w.deps.World.GetGroundItem(full) == nil {
		t.Fatal("背包已滿不可撿起")
	}
	// 能併入身上的堆疊就不佔格子
	for _, it := range p.Inv.Items {
		it.Weight = 0
	}
	p.Inv.Items[0].ItemID, p.Inv.Items[0].Stackable, p.Inv.Items[0].Count = itemPotion, true, 5
	potions := drop(0, 1, itemPotion, 3)
	pick(potions)
	if w.deps.World.GetGroundItem(potions) != nil || total(p, itemPotion) != 8 {
		t.Fatalf("背包滿了仍要能撿起同一種藥水，現在 %d 瓶", total(p, itemPotion))
	}
	checkInventory(t, "撿取", p)
}

package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// 製作的限制：別的 NPC 的配方、超過堆疊上限、背包放不下、太重都不製作也不扣材料；材料分散在多堆時都能扣到。
func TestCraftLimits(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	cs := NewCraftSystem(w.deps)
	npc := w.npc(t, 70017, p.X+1, p.Y)
	sword := findWearable(t, w.deps.Items, "sword")
	mat := func(n int32) { p.Inv.AddItem(40308, n, "金幣", 0, 0, false, 0) } // 不可堆疊的多堆材料
	recipe := func() *data.CraftRecipe {
		return &data.CraftRecipe{
			Materials: []data.CraftMaterial{{ItemID: 40308, Amount: 3}},
			Items:     []data.CraftOutput{{ItemID: sword.ItemID, Amount: 1}},
		}
	}
	craft := func(r *data.CraftRecipe, amount int32) { cs.ExecuteCraft(p.Session, p, npc, r, amount); w.drain() }
	for range 4 {
		mat(1)
	}

	other := recipe()
	other.NpcID = npc.NpcID + 1
	craft(other, 1)
	if total(p, sword.ItemID) != 0 {
		t.Fatal("別的 NPC 的配方不能做")
	}

	stack := recipe()
	stack.Items = []data.CraftOutput{{ItemID: 40010, Amount: 2_000_000_000}}
	craft(stack, 2)
	if total(p, 40010) != 0 || total(p, 40308) != 4 {
		t.Fatal("超過堆疊上限不應製作")
	}

	heavy := recipe()
	load := p.Inv.AddItem(99999998, 1, "重物", 0, 99999999, false, 0)
	craft(heavy, 1)
	p.Inv.RemoveItem(load.ObjectID, 0)
	if total(p, sword.ItemID) != 0 || total(p, 40308) != 4 {
		t.Fatal("太重不應製作")
	}

	full := recipe()
	full.BonusItemID, full.BonusItemCount = sword.ItemID, 1
	var fillers []*world.InvItem
	for p.Inv.Size() < world.MaxInventorySize-1 {
		fillers = append(fillers, p.Inv.AddItem(99999997, 1, "x", 0, 0, false, 0))
	}
	craft(full, 1)
	if total(p, sword.ItemID) != 0 {
		t.Fatal("背包放不下成品與獎勵時不應製作")
	}
	for _, f := range fillers {
		p.Inv.RemoveItem(f.ObjectID, 0)
	}

	craft(recipe(), 1)
	if total(p, sword.ItemID) != 1 || total(p, 40308) != 1 {
		t.Fatalf("製作後 劍=%d 材料=%d", total(p, sword.ItemID), total(p, 40308))
	}
	craft(recipe(), 0)
}

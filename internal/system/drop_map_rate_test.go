package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 掉落機率要乘地圖掉落倍率（Java MapsTable.getDropRate），舊版訓練村（6801）倍率 0 不掉落。
func TestDropChanceUsesMapRate(t *testing.T) {
	w := newFullWorld(t)
	killer := w.player(t, 1, "甲")
	w.deps.Config.Rates.DropRate, w.deps.Config.Rates.GoldRate = 1000, 1000
	if info := w.deps.MapData.GetInfo(6801); info == nil || info.DropRate != 0 {
		t.Fatal("6801 的掉落倍率應為 0")
	}
	mob := w.npc(t, 45005, killer.X, killer.Y+2)
	mob.MapID = 6801
	for range 50 {
		w.deps.ItemUse.GiveDrops(killer, mob)
	}
	if len(killer.Inv.Items) != 0 || killer.Inv.FindByItemID(world.AdenaItemID) != nil {
		t.Fatalf("倍率 0 的地圖不可掉落，拿到 %d 種", len(killer.Inv.Items))
	}
	mob.MapID = killer.MapID
	for range 50 {
		w.deps.ItemUse.GiveDrops(killer, mob)
	}
	if len(killer.Inv.Items) == 0 {
		t.Fatal("一般地圖照常掉落")
	}
}

package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 丟在地上的道具照設定檔 ground_item_expiry 的時間消失，0 是不會消失。
func TestGroundItemsExpireAsConfigured(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	ground := NewItemGroundSystem(w.deps)
	dropped := func() (items []*world.GroundItem) {
		give(t, w.deps, p, 40010, 1)
		ground.DropItem(p.Session, p, p.Inv.FindByItemID(40010).ObjectID, 1)
		return w.deps.World.GetNearbyGroundItems(p.X, p.Y, p.MapID)
	}

	w.deps.Config.World.GroundItemExpiry = 3
	if items := dropped(); len(items) != 1 || items[0].TTL != 3 {
		t.Fatalf("地上的道具 %+v", items)
	}
	if len(w.deps.World.TickGroundItems()) != 0 || len(w.deps.World.TickGroundItems()) != 0 || len(w.deps.World.TickGroundItems()) != 1 {
		t.Error("第 3 個 tick 才消失")
	}

	w.deps.Config.World.GroundItemExpiry = 0
	if items := dropped(); len(items) != 1 {
		t.Fatalf("地上的道具 %+v", items)
	}
	for range 5 {
		if len(w.deps.World.TickGroundItems()) != 0 {
			t.Fatal("設 0 時不會消失")
		}
	}
	w.deps.Config = nil
	if groundItemTTL(w.deps) != 0 {
		t.Error("沒有設定時不會消失")
	}
}

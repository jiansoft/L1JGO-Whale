package system

// PK 死亡掉落與打怪經驗分配。

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 倒下時先取消交易，放在交易視窗裡的東西也可能噴出來。
func TestDeathCancelsTrade(t *testing.T) {
	w := newFullWorld(t)
	victim, friend := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	trade := w.deps.Trade.(*TradeSystem)
	openTrade(trade, victim, friend)
	sword := give(t, w.deps, victim, 1, 1)
	trade.AddItem(victim.Session, victim, sword.ObjectID, 1)
	if total(victim, 1) != 0 {
		t.Fatal("放進交易視窗的東西已經離開背包")
	}
	w.deps.Death.KillPlayer(victim, "測試")
	w.drain()
	if victim.TradePartnerID != 0 || friend.TradePartnerID != 0 || len(victim.TradeItems) != 0 {
		t.Error("倒下時應該取消交易")
	}
	if total(victim, 1) != 1 && w.deps.World.GetGroundItem(sword.ObjectID) == nil {
		t.Error("武器應該回到背包，或是噴在地上")
	}
}

func TestPKDropKeepsItemState(t *testing.T) {
	w := newFullWorld(t)
	victim, thief := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	thief.X, thief.Y = victim.X, victim.Y
	thief.Str, thief.Con = 30, 30
	death := w.deps.Death.(*DeathSystem)

	sword := give(t, w.deps, victim, 1, 1)
	sword.Bless, sword.EnchantLvl, sword.Identified, sword.Durability = 0, 7, true, 3
	victim.Dirty = false
	death.dropOneItem(victim, reasonPKDrop)
	w.drain()

	ground := w.deps.World.GetGroundItem(sword.ObjectID)
	if ground == nil || total(victim, 1) != 0 {
		t.Fatal("武器應掉落")
	}
	if !victim.Dirty || ground.TTL <= 0 {
		t.Fatalf("Dirty=%v TTL=%d", victim.Dirty, ground.TTL)
	}
	w.deps.ItemGround.PickupItem(thief.Session, thief, ground.ID)
	w.drain()
	got := thief.Inv.FindByItemID(1)
	if got == nil || got.Bless != 0 || got.EnchantLvl != 7 || !got.Identified || got.Durability != 3 {
		t.Fatalf("撿起後狀態 %+v", got)
	}

	sealed := give(t, w.deps, victim, 1, 1)
	sealed.Bless = 128
	death.dropOneItem(victim, reasonPKDrop)
	if total(victim, 1) != 1 {
		t.Fatal("封印道具不可掉落")
	}

	victim.Inv = world.NewInventory()
	give(t, w.deps, victim, world.AdenaItemID, 100)
	death.dropOneItem(victim, reasonPKDrop)
	if total(victim, world.AdenaItemID) != 100 {
		t.Fatal("金幣不掉落")
	}

	victim.Inv = world.NewInventory()
	const bound = 20031 // 火焰之影頭盔
	if w.deps.Items.Get(bound).Tradeable {
		t.Fatal("要挑不能交易的道具")
	}
	give(t, w.deps, victim, bound, 1)
	death.dropOneItem(victim, reasonPKDrop)
	if total(victim, bound) != 1 {
		t.Fatal("不能交易的道具不掉落")
	}
}

// TestSharedKillExpDoesNotOverflow 經驗值乘上傷害量超過 int32 時仍要照比例分配。
func TestSharedKillExpDoesNotOverflow(t *testing.T) {
	w := newFullWorld(t)
	a, b := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	boss := w.npc(t, 45005, sweepX+2, sweepY)
	boss.Exp = 20000
	boss.HateList = map[uint64]int32{a.SessionID: 300_000, b.SessionID: 100_000}
	a.Exp = int32(w.deps.Scripting.ExpForLevel(int(a.Level)))
	b.Exp = int32(w.deps.Scripting.ExpForLevel(int(b.Level)))
	beforeA, beforeB := a.Exp, b.Exp

	handleNpcDeath(boss, a, nil, w.deps)
	w.drain()

	if a.Exp-beforeA != 15000 || b.Exp-beforeB != 5000 {
		t.Fatalf("經驗分配 %d %d", a.Exp-beforeA, b.Exp-beforeB)
	}
}

// TestPKDropStackDoesNotDuplicate 整疊掉落時身上那疊要一起扣掉。
func TestPKDropStackDoesNotDuplicate(t *testing.T) {
	w := newFullWorld(t)
	victim := w.player(t, 1, "甲")
	potion := give(t, w.deps, victim, 40010, 500)
	w.deps.Death.(*DeathSystem).dropOneItem(victim, reasonPKDrop)
	w.drain()
	ground := w.deps.World.GetGroundItem(potion.ObjectID)
	if ground == nil || ground.Count != 500 {
		t.Fatalf("地上 %+v", ground)
	}
	if n := total(victim, 40010); n != 0 {
		t.Fatalf("道具被複製：身上仍有 %d", n)
	}
}

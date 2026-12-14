package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

func TestDropPickupAndDestroy(t *testing.T) {
	deps := newFlowDeps(t)
	s := NewItemGroundSystem(deps)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	p.X = 33000
	deps.World.UpdatePosition(p.SessionID, 33000, 33000, 4, 0)
	potion := give(t, deps, p, itemPotion, 10)
	ground := func() *world.GroundItem {
		items := deps.World.GetNearbyGroundItems(p.X, p.Y, p.MapID)
		if len(items) != 1 {
			t.Fatalf("地上道具=%d", len(items))
		}
		return items[0]
	}

	s.DropItem(sess, p, 999999, 1)
	s.DropItem(sess, p, potion.ObjectID, 4)
	drainSkillTestPackets(sess)
	g := ground()
	if total(p, itemPotion) != 6 || g.Count != 4 {
		t.Fatalf("丟棄後 身上=%d 地上=%d", total(p, itemPotion), g.Count)
	}

	p.Dead = true
	s.PickupItem(sess, p, g.ID)
	p.Dead, p.X = false, 33010 // 太遠
	s.PickupItem(sess, p, g.ID)
	p.X, p.MapID = 33000, 0
	s.PickupItem(sess, p, g.ID)
	p.MapID = 4
	if total(p, itemPotion) != 6 {
		t.Fatal("不符條件不可撿取")
	}
	s.PickupItem(sess, p, g.ID)
	s.PickupItem(sess, p, g.ID) // 已不在地上
	drainSkillTestPackets(sess)
	if total(p, itemPotion) != 10 {
		t.Fatalf("撿回後=%d", total(p, itemPotion))
	}

	s.DestroyItem(sess, p, 999999, 1)
	s.DestroyItem(sess, p, potion.ObjectID, 3)
	if total(p, itemPotion) != 7 {
		t.Fatalf("銷毀 3 個後=%d", total(p, itemPotion))
	}
	s.DestroyItem(sess, p, potion.ObjectID, 0) // 0 代表全部
	if total(p, itemPotion) != 0 {
		t.Fatal("應全部銷毀")
	}
}

func TestProtectedItemsStayInInventory(t *testing.T) {
	for name, protect := range map[string]func(*world.State, *world.PlayerInfo, *world.InvItem){
		"裝備中": func(_ *world.State, _ *world.PlayerInfo, it *world.InvItem) { it.Equipped = true },
		"封印":  func(_ *world.State, _ *world.PlayerInfo, it *world.InvItem) { it.Bless = 128 },
		"寵物外出中": func(ws *world.State, p *world.PlayerInfo, it *world.InvItem) {
			ws.AddPet(&world.PetInfo{ID: 9001, OwnerCharID: p.CharID, ItemObjID: it.ObjectID})
		},
		"娃娃使用中": func(ws *world.State, p *world.PlayerInfo, it *world.InvItem) {
			ws.AddDoll(&world.DollInfo{ID: 9002, OwnerCharID: p.CharID, ItemObjID: it.ObjectID})
		},
	} {
		t.Run(name, func(t *testing.T) {
			deps := newFlowDeps(t)
			s := NewItemGroundSystem(deps)
			p, sess := newFlowPlayer(t, deps, 1, "甲")
			item := give(t, deps, p, itemDagger, 1)
			protect(deps.World, p, item)

			s.DropItem(sess, p, item.ObjectID, 1)
			s.DestroyItem(sess, p, item.ObjectID, 1)
			if total(p, itemDagger) != 1 {
				t.Fatal("道具不應離開背包")
			}
		})
	}
}

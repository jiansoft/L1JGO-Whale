package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// 近戰與遠程的邊界：太遠打不到、沒箭不能射、非攻城期間打不到守護塔與投石車、裝飾物不受傷。
func TestAttackEdgeCases(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	c := w.combat
	mob := func(impl string, dx int32) *world.NpcInfo {
		n := w.npc(t, 45005, p.X+dx, p.Y)
		n.Impl, n.HP, n.MaxHP = impl, 100000, 100000
		return n
	}
	melee := func(n *world.NpcInfo) { c.processMeleeAttack(p.SessionID, n.ID); w.drain() }
	ranged := func(n *world.NpcInfo) { c.processRangedAttackForPlayer(p, n.ID); w.drain() }
	untouched := func(n *world.NpcInfo, why string) {
		t.Helper()
		if n.HP != n.MaxHP {
			t.Errorf("%s 不應受傷（HP=%d）", why, n.HP)
		}
	}

	bow := give(t, w.deps, p, findWearable(t, w.deps.Items, "bow").ItemID, 1)
	p.Equip.Set(world.SlotWeapon, bow)
	bow.Equipped = true

	far := mob("L1Monster", 20)
	melee(far)
	ranged(far)
	untouched(far, "太遠的怪")

	noArrow := mob("L1Monster", 3)
	ranged(noArrow)
	untouched(noArrow, "沒有箭")

	decor := mob("L1FieldObject", 1)
	melee(decor)
	ranged(decor)
	untouched(decor, "裝飾物")

	merchant := mob("L1Merchant", 1)
	melee(merchant)
	ranged(merchant)
	untouched(merchant, "商人")

	other := mob("L1Monster", 1)
	other.ShowID = 5
	melee(other)
	ranged(other)
	untouched(other, "其他副本的怪")

	give(t, w.deps, p, 40743, 50)
	for _, impl := range []string{"L1Tower", "L1Catapult"} {
		tower := mob(impl, 1)
		p.Equip.Set(world.SlotWeapon, bow)
		ranged(tower)
		melee(tower)
		untouched(tower, impl)
	}
	// 沙哈之弓沒有箭也能射出魔法箭
	p.Inv.RemoveItem(p.Inv.FindByItemID(40743).ObjectID, 0)
	sayha := give(t, w.deps, p, 190, 1)
	p.Equip.Set(world.SlotWeapon, sayha)
	sayha.Equipped = true
	p.HitMod, p.BowHitMod, p.BowDmgMod = 100, 100, 50
	target := mob("L1Monster", 4)
	for range 20 {
		ranged(target)
	}
	if target.HP == target.MaxHP {
		t.Error("沙哈之弓無箭時應能射出魔法箭")
	}

	// 鬼屋終點的鬼火：觸碰就到達終點
	goal := mob("L1FieldObject", 1)
	goal.NpcID = 81171
	w.deps.HauntedHouse = &fakeGoal{}
	melee(goal)
	if !w.deps.HauntedHouse.(*fakeGoal).reached {
		t.Error("碰到終點鬼火應回報到達")
	}
	p.Paralyzed = true
	ranged(target)
	p.Paralyzed = false
}

type fakeGoal struct {
	handler.HauntedHouseManager
	reached bool
}

func (f *fakeGoal) OnGoalReached(_ *net.Session, _ *world.PlayerInfo) { f.reached = true }

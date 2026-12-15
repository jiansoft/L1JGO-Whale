package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 攻擊魔法打怪：極光雷電打一整排、範圍魔法打周圍、三重矢射三箭、指定武器才能傷害的怪不受傷。
func TestAttackSkillsOnNpcs(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	readyCaster(t, w, p, 3, []int32{17, 25, 132})
	mob := func(dx, dy int32) *world.NpcInfo {
		n := w.npc(t, 45005, p.X+dx, p.Y+dy)
		n.Impl, n.HP, n.MaxHP, n.MR = "L1Monster", 100000, 100000, 0
		return n
	}
	cast := func(skillID int32, target *world.NpcInfo, times int) {
		for range times {
			p.SkillDelayUntil, p.MP = time.Time{}, p.MaxMP
			w.skill.QueueSkill(handler.SkillRequest{SessionID: p.SessionID, SkillID: skillID, TargetID: target.ID, TargetX: target.X, TargetY: target.Y})
			w.skill.Update(200 * time.Millisecond)
		}
		w.drain()
	}
	hurt := func(n *world.NpcInfo) bool { return n.HP < n.MaxHP }

	// 極光雷電：同一直線上的怪都會受傷
	first, second := mob(2, 0), mob(4, 0)
	cast(17, second, 5)
	if !hurt(first) || !hurt(second) {
		t.Errorf("極光雷電應打中直線上的兩隻：%v %v", hurt(first), hurt(second))
	}
	w.deps.World.RemoveNpc(first.ID)
	w.deps.World.RemoveNpc(second.ID)

	// 燃燒的火球：目標周圍的怪也受傷
	center, side, far := mob(3, 0), mob(3, 1), mob(3, 6)
	cast(25, center, 5)
	if !hurt(center) || !hurt(side) || hurt(far) {
		t.Errorf("火球範圍：中心=%v 旁邊=%v 遠處=%v", hurt(center), hurt(side), hurt(far))
	}

	// 指定武器才能傷害的怪
	picky := mob(2, -2)
	picky.WeaponRequired = 850
	cast(25, picky, 3)
	if hurt(picky) {
		t.Error("沒拿指定武器時魔法也不應造成傷害")
	}

	// 三重矢：拿弓有箭時射出三箭並扣箭
	bow := give(t, w.deps, p, findWearable(t, w.deps.Items, "bow").ItemID, 1)
	p.Equip.Set(world.SlotWeapon, bow)
	bow.Equipped, p.CurrentWeapon = true, 20 // 20 = 弓
	give(t, w.deps, p, 40743, 100)
	target := mob(4, 2)
	cast(132, target, 1)
	if got := p.Inv.FindByItemID(40743).Count; got != 97 {
		t.Errorf("三重矢應用掉 3 支箭，剩 %d", got)
	}
}

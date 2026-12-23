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

	// 三重矢：拿弓或單手弓、有箭時射出三箭並扣箭；鐵手甲不是弓，不能施放
	arrows := give(t, w.deps, p, 40743, 100)
	target := mob(4, 2)
	for _, tt := range []struct {
		typ    string
		itemID int32
		want   int32 // 用掉的箭
	}{{"bow", 172, 3}, {"singlebow", 179, 3}, {"gauntlet", 193, 0}} {
		info := w.deps.Items.Get(tt.itemID)
		if info.Type != tt.typ {
			t.Fatalf("道具 %d 的類型是 %s，不是 %s", tt.itemID, info.Type, tt.typ)
		}
		weapon := give(t, w.deps, p, tt.itemID, 1)
		p.Equip.Set(world.SlotWeapon, weapon)
		weapon.Equipped, p.CurrentWeapon = true, world.WeaponVisualID(info.Type)
		before := arrows.Count
		cast(132, target, 1)
		if used := before - arrows.Count; used != tt.want {
			t.Errorf("%s：三重矢用掉 %d 支箭，應為 %d", tt.typ, used, tt.want)
		}
	}
}

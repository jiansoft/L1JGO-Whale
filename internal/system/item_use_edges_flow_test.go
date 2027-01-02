package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// 復活卷軸只在目標真的死亡時消耗；格子被佔住時消耗但不復活。
func TestResurrectionScrollTargets(t *testing.T) {
	w := newFullWorld(t)
	sys := w.deps.ItemUse.(*ItemUseSystem)
	p := w.player(t, 1, "施救者")
	ally := w.player(t, 2, "倒地者")
	blocker := w.player(t, 3, "站位者")
	w.inField(t, p)
	w.deps.World.UpdatePosition(ally.SessionID, p.X+2, p.Y, p.MapID, 0)
	w.deps.World.UpdatePosition(blocker.SessionID, p.X+5, p.Y, p.MapID, 0)
	scroll := give(t, w.deps, p, 40089, 20)
	use := func(target int32) (bool, int32) {
		before := scroll.Count
		ok := sys.UseResurrectionScroll(p.Session, p, scroll, target)
		return ok, before - scroll.Count
	}
	for name, target := range map[string]int32{"無目標": 0, "自己": p.CharID, "活著的人": ally.CharID, "不存在": 999999} {
		if ok, used := use(target); ok || used != 0 {
			t.Errorf("%s：ok=%v 消耗=%d", name, ok, used)
		}
	}
	ally.Dead, ally.HP = true, 0
	if ok, used := use(ally.CharID); !ok || used != 1 || ally.PendingResCaster != p.CharID || ally.PendingResGres {
		t.Fatalf("復活詢問：ok=%v 消耗=%d caster=%d", ok, used, ally.PendingResCaster)
	}
	ally.PendingResCaster = 0
	w.deps.World.UpdatePosition(blocker.SessionID, ally.X, ally.Y, ally.MapID, 0)
	if ok, used := use(ally.CharID); !ok || used != 1 || ally.PendingResCaster != 0 {
		t.Errorf("屍體上有人：ok=%v 消耗=%d caster=%d", ok, used, ally.PendingResCaster)
	}

	mob := w.npc(t, 45005, p.X+1, p.Y)
	if ok, used := use(mob.ID); ok || used != 0 {
		t.Errorf("活怪物：ok=%v 消耗=%d", ok, used)
	}
	mob.Dead, mob.HP = true, 0
	if ok, used := use(mob.ID); !ok || used != 1 {
		t.Errorf("死怪物：ok=%v 消耗=%d", ok, used)
	}
}

// 溶解劑與磨刀石：無效目標不消耗；成功時道具換成結晶。
func TestDissolutionAndWhetstoneEdges(t *testing.T) {
	w := newFullWorld(t)
	sys := w.deps.ItemUse.(*ItemUseSystem)
	p := w.player(t, 1, "工匠")
	w.inField(t, p)
	resolvent := give(t, w.deps, p, 41245, 10)

	var meltable int32
	for id := int32(1); id < 100000 && meltable == 0; id++ {
		if info := w.deps.Items.Get(id); info != nil && info.Category == data.CategoryWeapon && w.deps.Resolvents.CrystalCount(id) > 0 {
			meltable = id
		}
	}
	if meltable == 0 {
		t.Fatal("找不到可溶解的武器")
	}
	if sys.UseDissolutionWithRoll(p.Session, p, resolvent, 0, 50) || sys.UseDissolutionWithRoll(p.Session, nil, resolvent, 0, 50) {
		t.Fatal("無目標應失敗")
	}
	gone := p.Inv.AddItemWithID(799999, 999999999, 1, "已刪除的道具", 0, 0, false, 1)
	if sys.UseDissolutionWithRoll(p.Session, p, resolvent, gone.ObjectID, 50) || resolvent.Count != 10 {
		t.Fatal("道具表裡沒有的道具不可溶解")
	}
	sword := give(t, w.deps, p, meltable, 1)
	sword.EnchantLvl = 7
	if sys.UseDissolutionWithRoll(p.Session, p, resolvent, sword.ObjectID, 50) || resolvent.Count != 10 {
		t.Fatal("衝裝過的武器不可溶解")
	}
	sword.EnchantLvl = 0
	base := w.deps.Resolvents.CrystalCount(meltable)
	var want int32
	for _, roll := range []int{1, 50, 90, 100} {
		n := calcDissolutionCrystalCount(int32(base), roll)
		before := total(p, 41246)
		item := give(t, w.deps, p, meltable, 1)
		used := resolvent.Count
		ok := sys.UseDissolutionWithRoll(p.Session, p, resolvent, item.ObjectID, roll)
		if ok != (n > 0) || total(p, 41246)-before != n {
			t.Fatalf("roll=%d ok=%v 結晶=%d 應為 %d", roll, ok, total(p, 41246)-before, n)
		}
		if ok && (p.Inv.FindByObjectID(item.ObjectID) != nil || resolvent.Count != used-1) {
			t.Fatalf("roll=%d 應消耗道具與溶解劑", roll)
		}
		want += n
	}
	if want == 0 {
		t.Fatal("至少要溶出一次")
	}

	stone := give(t, w.deps, p, 40317, 5)
	if sys.UseWhetstone(p.Session, nil, stone, 1) || sys.UseWhetstone(p.Session, p, stone, 0) {
		t.Fatal("無目標應失敗")
	}
	sword.Durability = 1
	sys.UseWhetstone(p.Session, p, stone, sword.ObjectID)
	if sword.Durability != 0 || stone.Count != 4 {
		t.Fatalf("耐久=%d 磨刀石=%d", sword.Durability, stone.Count)
	}
	sys.UseWhetstone(p.Session, p, stone, sword.ObjectID) // 沒有損壞：照樣消耗
	if stone.Count != 3 {
		t.Fatalf("磨刀石=%d", stone.Count)
	}
}

// 有冷卻時間的魔眼在冷卻中不可再用；污染之水讓治癒減半、藥水化毒反轉。
func TestDragonEyeCooldownAndHealingModifiers(t *testing.T) {
	w := newFullWorld(t)
	sys := w.deps.ItemUse.(*ItemUseSystem)
	p := w.player(t, 1, "龍眼")
	w.inField(t, p)
	eye := give(t, w.deps, p, 47017, 1)
	info := *w.deps.Items.Get(47017)
	info.DelayEffect = 600
	if !sys.useDragonEye(p.Session, p, eye, &info) || eye.LastUsedAt == 0 {
		t.Fatal("第一次使用應成功")
	}
	for _, delay := range []int{600, 30} {
		info.DelayEffect = delay
		eye.Name = ""
		if sys.useDragonEye(p.Session, p, eye, &info) {
			t.Fatalf("冷卻 %d 秒內不可再用", delay)
		}
	}
	if sys.useDragonEye(p.Session, nil, eye, &info) || sys.useDragonEye(p.Session, p, give(t, w.deps, p, 40010, 1), &info) {
		t.Fatal("非魔眼應失敗")
	}

	p.ActiveBuffs = map[int32]*world.ActiveBuff{skillPolluteWater: activeBuff(skillPolluteWater, 100)}
	if got := applyPlayerPotionHealingModifiersLikeJava(p, 100); got != 50 {
		t.Errorf("污濁之水：%d", got)
	}
	p.ActiveBuffs[mobSkillPolluteWater] = activeBuff(mobSkillPolluteWater, 100)
	p.ActiveBuffs[mobSkillPotionTurnToDamage] = activeBuff(mobSkillPotionTurnToDamage, 100)
	if got := applyPlayerPotionHealingModifiersLikeJava(p, 100); got != -25 {
		t.Errorf("兩層污染加藥水化毒：%d", got)
	}
}

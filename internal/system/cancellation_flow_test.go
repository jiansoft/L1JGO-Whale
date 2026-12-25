package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 魔法相消術清掉對方所有可解除的狀態；聖潔之光解開詛咒、麻痺與睡眠；魔法屏障可擋下一次。
func TestCancellationAndCures(t *testing.T) {
	fixStatusRoll(t, 0)
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	o := w.player(t, 2, "乙")
	w.deps.World.UpdatePosition(o.SessionID, p.X+2, p.Y, p.MapID, 0)
	readyCaster(t, w, p, 3, []int32{27, 31, 33, 37, 39, 44})
	cast := func(skillID int32, target *world.PlayerInfo) {
		p.SkillDelayUntil, p.MP = time.Time{}, p.MaxMP
		w.skill.QueueSkill(handler.SkillRequest{SessionID: p.SessionID, SkillID: skillID, TargetID: target.CharID})
		w.skill.Update(200 * time.Millisecond)
		w.drain()
	}

	str := o.Str
	o.AddBuff(&world.ActiveBuff{SkillID: 42, TicksLeft: 1000, DeltaStr: 5})
	o.Str += 5
	for _, id := range []int32{157, 192, statusFetter} { // 87 衝擊之暈與 208 骷髏毀壞不能被相消
		o.AddBuff(&world.ActiveBuff{SkillID: id, TicksLeft: 1000, SetParalyzed: true})
	}
	o.AddBuff(&world.ActiveBuff{SkillID: 62, TicksLeft: 1000, SetSleeped: true})
	o.AddBuff(&world.ActiveBuff{SkillID: 52, TicksLeft: 1000, SetBraveSpeed: 1})
	o.AddBuff(&world.ActiveBuff{SkillID: 43, TicksLeft: 1000, SetMoveSpeed: 1})
	o.AddBuff(&world.ActiveBuff{SkillID: 60, TicksLeft: 1000, SetInvisible: true})
	o.Paralyzed, o.Sleeped, o.BraveSpeed, o.MoveSpeed, o.Invisible = true, true, 1, 1, true
	o.PoisonType, o.PoisonTicksLeft = 1, 100
	p.Invisible = true
	p.AddBuff(&world.ActiveBuff{SkillID: 60, TicksLeft: 1000, SetInvisible: true})
	cast(44, o)
	if o.Str != str || o.Paralyzed || o.Sleeped || o.BraveSpeed != 0 || o.MoveSpeed != 0 || o.PoisonType != 0 {
		t.Fatalf("相消後：力量=%d 麻痺=%v 睡眠=%v 勇水=%d 加速=%d 毒=%d", o.Str, o.Paralyzed, o.Sleeped, o.BraveSpeed, o.MoveSpeed, o.PoisonType)
	}
	if p.Invisible {
		t.Error("施法者的隱身應解除")
	}

	// 魔法屏障擋下一次非豁免技能
	o.AddBuff(&world.ActiveBuff{SkillID: 31, TicksLeft: 1000})
	o.AddBuff(&world.ActiveBuff{SkillID: 42, TicksLeft: 1000, DeltaStr: 5})
	o.Str += 5
	cast(33, o)
	if o.CurseType != 0 || o.HasBuff(31) {
		t.Fatalf("魔法屏障應擋下木乃伊詛咒並消失：詛咒=%d", o.CurseType)
	}
	for i := 0; i < 30 && o.CurseType == 0; i++ {
		cast(33, o) // 有機率被抵抗
	}
	if o.CurseType != 1 {
		t.Fatal("木乃伊詛咒應生效")
	}
	o.Paralyzed, o.Sleeped = true, true
	cast(37, o)
	if o.CurseType != 0 || o.Paralyzed || o.Sleeped {
		t.Fatal("聖潔之光應解除詛咒、麻痺與睡眠")
	}

	// 魔力奪取
	o.MP, p.MP = 100, 0
	p.MaxMP = 5000
	w.skill.QueueSkill(handler.SkillRequest{SessionID: p.SessionID, SkillID: 39, TargetID: o.CharID})
	p.SkillDelayUntil = time.Time{}
	w.skill.Update(200 * time.Millisecond)

	// 壞物術：拿著武器的目標耐久下降
	sword := give(t, w.deps, o, 35, 1)
	o.Equip.Set(world.SlotWeapon, sword)
	sword.Equipped = true
	for range 5 {
		cast(27, o)
	}
	if sword.Durability == 0 {
		t.Error("壞物術應損壞武器")
	}
}

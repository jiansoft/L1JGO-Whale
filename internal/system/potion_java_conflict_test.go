package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 勇敢藥水照 Java Potion.buff_brave 解除互斥的加速：神聖疾走（52）、行走加速（101）、
// 風之疾走（150）、血之渴望（186）、超級加速（1026）；體魄強健術（42）不受影響。
func TestBravePotionConflictsLikeJava(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "騎士")
	p.ClassType = 1
	w.inField(t, p)
	for _, id := range []int32{42, 52, 101, 150, 186, 1026} {
		p.AddBuff(&world.ActiveBuff{SkillID: id, TicksLeft: 1000})
	}
	potion := give(t, w.deps, p, 40014, 1)
	handler.HandleUseItem(p.Session, reqBytes(potion.ObjectID), w.deps)
	w.drain()

	if !p.HasBuff(42) {
		t.Fatal("體魄強健術不是加速，不可被勇敢藥水移除")
	}
	for _, id := range []int32{52, 101, 150, 186, 1026} {
		if p.HasBuff(id) {
			t.Fatalf("勇敢藥水要移除技能 %d", id)
		}
	}
	if !p.HasBuff(handler.SkillStatusBrave) || p.BraveSpeed != 1 {
		t.Fatal("要套用勇敢狀態")
	}
}

// 解毒藥水照 Java 呼叫 curePoison：解除中毒，不可移除高級治癒術（35）。
func TestCurePoisonPotionLikeJava(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "中毒")
	w.inField(t, p)
	p.AddBuff(&world.ActiveBuff{SkillID: 35, TicksLeft: 1000})
	p.PoisonType, p.PoisonTicksLeft = 1, 100
	potion := give(t, w.deps, p, 40017, 1)
	handler.HandleUseItem(p.Session, reqBytes(potion.ObjectID), w.deps)
	w.drain()

	if p.PoisonType != 0 || p.PoisonTicksLeft != 0 {
		t.Fatalf("要解除中毒：type=%d ticks=%d", p.PoisonType, p.PoisonTicksLeft)
	}
	if !p.HasBuff(35) {
		t.Fatal("技能 35 是高級治癒術，不可被解毒藥水移除")
	}
	if total(p, 40017) != 0 {
		t.Fatal("解毒藥水要消耗")
	}
}

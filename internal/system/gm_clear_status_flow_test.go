package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// GM 清除狀態：所有 buff 拿掉、能力值回到原值、各種控制狀態解除並通知客戶端。
func TestGMClearAllStatuses(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	before := statsOf(p)
	sp := p.SP

	for _, b := range []*world.ActiveBuff{
		{SkillID: 43, SetMoveSpeed: 1, DeltaDex: 2, TicksLeft: 100},
		{SkillID: 1000, SetBraveSpeed: 1, TicksLeft: 100},
		{SkillID: 87, SetParalyzed: true, TicksLeft: 100},
		{SkillID: 157, SetParalyzed: true, TicksLeft: 100},
		{SkillID: 192, SetParalyzed: true, TicksLeft: 100},
		{SkillID: 33, SetParalyzed: true, TicksLeft: 100},
		{SkillID: 62, SetSleeped: true, TicksLeft: 100},
		{SkillID: 60, SetInvisible: true, TicksLeft: 100},
		{SkillID: handler.SkillShapeChange, TicksLeft: 100},
	} {
		w.skill.ApplyBuffStats(p, b)
		p.AddBuff(b)
	}
	p.MoveSpeed, p.BraveSpeed, p.Paralyzed, p.Sleeped, p.Invisible = 1, 1, true, true, true
	p.WisdomTicks, p.WisdomSP = 100, 3
	p.SP += 3
	p.PoisonType = 1

	w.skill.GMClearAllStatuses(p)
	w.drain()
	if len(p.ActiveBuffs) != 0 || p.MoveSpeed != 0 || p.BraveSpeed != 0 || p.WisdomTicks != 0 || p.SP != sp {
		t.Fatalf("buff=%d 速度=%d 勇水=%d 智慧=%d SP=%d", len(p.ActiveBuffs), p.MoveSpeed, p.BraveSpeed, p.WisdomTicks, p.SP)
	}
	if p.Paralyzed || p.Sleeped || p.Invisible {
		t.Fatal("控制狀態應全部解除")
	}
	after := statsOf(p)
	if after != before {
		t.Fatalf("能力值沒回到原值：%+v → %+v", before, after)
	}
}

// 施法前的檢查：未知魔法、冷卻中、HP 不夠（含集氣術 108）、材料不夠都不施放。
func TestSkillPreconditions(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	readyCaster(t, w, p, 3, []int32{36, 108})
	cast := func(id int32) {
		w.skill.QueueSkill(handler.SkillRequest{SessionID: p.SessionID, SkillID: id, TargetID: p.CharID})
		w.skill.Update(200 * time.Millisecond)
		w.drain()
	}

	cast(999999)
	p.SkillDelayUntil = time.Now().Add(time.Hour)
	mp := p.MP
	cast(36)
	if p.MP != mp {
		t.Fatal("冷卻中不應施放")
	}
	p.SkillDelayUntil = time.Time{}
	p.HP = 100
	cast(108)
	if p.MP != mp {
		t.Fatal("集氣術 HP 不到 100 不應施放")
	}
	skill := w.deps.Skills.Get(36)
	p.HP = int32(skill.HpConsume)
	cast(36)
	p.HP = p.MaxHP
	if skill.ItemConsumeID > 0 {
		if it := p.Inv.FindByItemID(int32(skill.ItemConsumeID)); it != nil {
			p.Inv.RemoveItem(it.ObjectID, 0)
		}
		give(t, w.deps, p, 40010, 12)
		cast(36)
	}
	if p.MP != mp {
		t.Fatal("HP 或材料不夠不應施放")
	}
}

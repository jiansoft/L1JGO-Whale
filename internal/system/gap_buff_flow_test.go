package system

// 速度類 buff 互相抵消，以及各種限制類 buff 到期時的收尾。

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func TestSpeedBuffsCancelEachOther(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	var hastes, slows []int32
	for id := int32(1); id < 300; id++ {
		skill := w.deps.Skills.Get(id)
		if skill == nil {
			continue
		}
		eff := w.deps.Scripting.GetBuffEffect(int(id), 50)
		if eff == nil {
			continue
		}
		switch eff.MoveSpeed {
		case 1:
			hastes = append(hastes, id)
		case 2:
			slows = append(slows, id)
		}
	}
	if len(hastes) == 0 || len(slows) == 0 {
		t.Fatal("資料中應有加速與緩速技能")
	}
	for _, first := range [][]int32{hastes, slows} {
		for _, a := range first {
			for _, b := range append(append([]int32{}, hastes...), slows...) {
				p.ActiveBuffs, p.MoveSpeed, p.HasteTicks = nil, 0, 0
				w.skill.applyBuffEffect(p, w.deps.Skills.Get(a))
				w.skill.applyBuffEffect(p, w.deps.Skills.Get(b))
				if p.MoveSpeed != 1 && p.MoveSpeed != 2 && p.MoveSpeed != 0 {
					t.Fatalf("%d 後 %d：速度=%d", a, b, p.MoveSpeed)
				}
			}
		}
		w.drain()
	}
}

func TestParalysisBuffsEndCleanly(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for _, id := range []int32{87, 508, 157, 50, 80, 30, 194, 192, 66, 20, 40, 4000, 4001, 11} {
		for _, flags := range []world.ActiveBuff{{SetParalyzed: true}, {SetSleeped: true}, {SetParalyzed: true, SetSleeped: true}} {
			buff := flags
			buff.SkillID, buff.TicksLeft = id, 1
			p.ActiveBuffs = map[int32]*world.ActiveBuff{id: &buff}
			p.Paralyzed, p.Sleeped = buff.SetParalyzed, buff.SetSleeped
			w.skill.tickPlayerBuffs(p)
			w.skill.tickPlayerBuffs(p)
			if p.HasBuff(id) || p.Paralyzed && buff.SetParalyzed && len(p.ActiveBuffs) == 0 {
				t.Fatalf("技能 %d 到期後狀態未清除（麻痺=%v 睡眠=%v）", id, p.Paralyzed, p.Sleeped)
			}
		}
		w.drain()
	}
	p.ActiveBuffs = map[int32]*world.ActiveBuff{0: {SkillID: 0, TicksLeft: 1}}
	p.WisdomSP, p.WisdomTicks = 5, 1
	p.ActiveBuffs[handler.SkillStatusWisdomPotion] = &world.ActiveBuff{SkillID: handler.SkillStatusWisdomPotion, TicksLeft: 1}
	w.skill.tickPlayerBuffs(p)
	w.skill.tickPlayerBuffs(p)
	if p.WisdomSP != 0 {
		t.Fatal("慎重藥水到期應清除加成")
	}
}

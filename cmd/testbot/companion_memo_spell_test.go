package main

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
)

func TestSpellEstimates(t *testing.T) {
	b := fighter(t, 30, 200)
	mate := fighter(t, 30, 200)
	mate.crew = b.crew
	foe := &data.NpcTemplate{NpcID: 45000, HP: 100}
	bolt := &data.SkillInfo{SkillID: 4, SkillLevel: 1, DamageValue: 5, DamageDice: 20, DamageDiceCount: 2}
	first := b.spellHurt(bolt, foe, 18, 0, 0)
	if got := mate.spellHurt(bolt, foe, 18, 0, 0); got != first {
		t.Errorf("能力一樣的人應該用同一份估值：%v %v", first, got)
	}

	// 心靈破壞看精神，不能拿別人的
	mind := &data.SkillInfo{SkillID: mindBreakID, SkillLevel: 10}
	rich := &data.NpcTemplate{NpcID: 45001, HP: 100, MP: 50}
	b.wis, mate.wis = 10, 20
	if low, high := b.spellHurt(mind, rich, 18, 0, 0), mate.spellHurt(mind, rich, 18, 0, 0); high <= low {
		t.Errorf("精神高的應該打得比較痛：%v %v", low, high)
	}

	// 歡愉看損失的血量，血一變答案就要跟著變
	joy := &data.SkillInfo{SkillID: joyOfPainID}
	b.hp, b.maxHP = 200, 200
	full := b.spellHurt(joy, foe, 18, 0, 0)
	b.hp = 100
	if hurt := b.spellHurt(joy, foe, 18, 0, 0); full != 0 || hurt != 20 {
		t.Errorf("歡愉的傷害應該是損失血量的五分之一：%v %v", full, hurt)
	}
}

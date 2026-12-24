package scripting

import (
	"math/rand"
	"testing"

	"go.uber.org/zap"
)

func newStatCombatTestEngine(t *testing.T) *Engine {
	t.Helper()
	engine := NewEngine(zap.NewNop())
	return engine
}

// 魔法命中抵銷目標的抗魔，只看創角智力，與目前的智力無關。
func TestMagicHitOffsetsResistance(t *testing.T) {
	engine := newStatCombatTestEngine(t)
	ctx := SkillDamageContext{
		SkillID:          10,
		DamageValue:      100,
		DamageDice:       0,
		DamageDiceCount:  0,
		SkillLevel:       7,
		AttackerINT:      23,
		AttackerMagicHit: 20,
		TargetMR:         80,
	}

	got := engine.CalcSkillDamage(ctx)
	if got.Damage != 142 { // 203 × (100−30)%
		t.Fatalf("魔法命中 20 對抗魔 80 的傷害 %d，應為 142", got.Damage)
	}
}

func TestMagicDamageRollsOnlyItsOwnDice(t *testing.T) {
	engine := newStatCombatTestEngine(t)
	ctx := SkillDamageContext{
		SkillID:         10,
		DamageValue:     100,
		DamageDice:      10,
		DamageDiceCount: 0,
		SkillLevel:      7,
		AttackerINT:     18,
		TargetMR:        0,
	}

	rand.Seed(17)
	got := engine.CalcSkillDamage(ctx)

	if got.Damage != 156 { // 骰子數 0 就不擲骰
		t.Fatalf("攻擊魔法只擲 DamageDiceCount 顆骰子，got=%d want=156", got.Damage)
	}
}

func TestMagicDamageUsesIntAndExtraSPLikeYiwei(t *testing.T) {
	engine := newStatCombatTestEngine(t)
	ctx := SkillDamageContext{
		SkillID:         10,
		DamageValue:     100,
		DamageDice:      10,
		DamageDiceCount: 0,
		SkillLevel:      7,
		AttackerINT:     12,
		AttackerSP:      0,
		TargetMR:        0,
	}

	low := engine.CalcSkillDamage(ctx)

	ctx.AttackerINT = 18
	highInt := engine.CalcSkillDamage(ctx)
	if highInt.Damage <= low.Damage {
		t.Fatalf("yiwei 攻擊魔法傷害應吃 INT 係數，low=%d highInt=%d", low.Damage, highInt.Damage)
	}

	ctx.AttackerINT = 12
	ctx.AttackerSP = 3
	extraSP := engine.CalcSkillDamage(ctx)
	if extraSP.Damage <= low.Damage {
		t.Fatalf("yiwei 攻擊魔法傷害應吃額外 SP 係數，low=%d extraSP=%d", low.Damage, extraSP.Damage)
	}
}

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

func TestMagicDamageMrDefenseUsesIntMagicHitLikeYiwei(t *testing.T) {
	engine := newStatCombatTestEngine(t)
	ctx := SkillDamageContext{
		SkillID:         10,
		DamageValue:     100,
		DamageDice:      0,
		DamageDiceCount: 0,
		SkillLevel:      7,
		AttackerINT:     23,
		AttackerBaseINT: 23,
		TargetMR:        80,
	}

	got := engine.CalcSkillDamage(ctx)
	if got.Damage != 123 {
		t.Fatalf("yiwei calcMrDefense 會用 INT_MAGIC_HIT 抵銷 MR：INT23/MR80 got=%d want=123", got.Damage)
	}
}

func TestMagicDamageMrDefenseUsesOriginalMagicHitLikeYiwei(t *testing.T) {
	engine := newStatCombatTestEngine(t)
	ctx := SkillDamageContext{
		SkillID:                  10,
		DamageValue:              100,
		DamageDice:               0,
		DamageDiceCount:          0,
		SkillLevel:               7,
		AttackerINT:              23,
		AttackerBaseINT:          23,
		AttackerOriginalMagicHit: 20,
		TargetMR:                 80,
	}

	got := engine.CalcSkillDamage(ctx)
	if got.Damage != 144 {
		t.Fatalf("yiwei calcMrDefense 會用 OriginalMagicHit 抵銷 MR：INT23+Original20/MR80 got=%d want=144", got.Damage)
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

func TestMagicDamageUsesBaseIntDamageBonusLikeYiwei(t *testing.T) {
	engine := newStatCombatTestEngine(t)
	ctx := SkillDamageContext{
		SkillID:         10,
		DamageValue:     100,
		DamageDice:      10,
		DamageDiceCount: 0,
		SkillLevel:      7,
		AttackerINT:     25,
		AttackerBaseINT: 24,
		TargetMR:        0,
	}

	base24 := engine.CalcSkillDamage(ctx)
	ctx.AttackerBaseINT = 25
	base25 := engine.CalcSkillDamage(ctx)
	if base25.Damage <= base24.Damage {
		t.Fatalf("yiwei 攻擊魔法傷害應吃 Base INT 25+ 純能力加成，base24=%d base25=%d", base24.Damage, base25.Damage)
	}
}

package scripting

import (
	"math/rand"
	"testing"

	"go.uber.org/zap"
)

func TestCalcSkillDamageDisintegrateCanMagicCriticalLikeJava(t *testing.T) {
	engine := NewEngine(zap.NewNop())

	ctx := SkillDamageContext{
		SkillID:     77,
		DamageValue: 100,
		SkillLevel:  10,
		AttackerINT: 12,
		TargetMR:    0,
	}
	rand.Seed(1)
	normal := engine.CalcSkillDamage(ctx)

	ctx.AttackerMagicCrit = 100
	rand.Seed(1)
	critical := engine.CalcSkillDamage(ctx)

	if critical.Damage <= normal.Damage {
		t.Fatalf("Java DISINTEGRATE 即使是 10 級魔法仍可依魔法爆擊加成觸發 1.5 倍傷害，normal=%d critical=%d", normal.Damage, critical.Damage)
	}
}

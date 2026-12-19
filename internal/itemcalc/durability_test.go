package itemcalc

import (
	"math/rand"
	"testing"
)

func TestDurabilityDamage(t *testing.T) {
	rand.Seed(3)
	if r := DurabilityDamage(DurabilityContext{EnchantLvl: -9, Bless: 1}); r.MaxDurability != 5 {
		t.Errorf("最大損壞程度至少 5：%+v", r)
	}
	if r := DurabilityDamage(DurabilityContext{EnchantLvl: 6, Bless: 1}); r.MaxDurability != 11 {
		t.Errorf("最大損壞程度 = 強化 + 5：%+v", r)
	}
	// 已到上限不再損壞
	for range 200 {
		if r := DurabilityDamage(DurabilityContext{EnchantLvl: 0, Bless: 1, CurrentDurability: 5}); r.ShouldDamage {
			t.Fatal("已達最大損壞程度")
		}
	}
	// 機率：一般 9%（擲 1~100 小於 10）、祝福 2%（小於 3）
	const n = 100000
	rate := func(bless int) float64 {
		hit := 0
		for range n {
			if DurabilityDamage(DurabilityContext{Bless: bless, CurrentDurability: 0}).ShouldDamage {
				hit++
			}
		}
		return float64(hit) / n
	}
	if r := rate(1); r < 0.08 || r > 0.10 {
		t.Errorf("一般武器損壞率 %.3f 應約 9%%", r)
	}
	if r := rate(2); r < 0.08 || r > 0.10 {
		t.Errorf("詛咒武器損壞率 %.3f 應約 9%%", r)
	}
	if r := rate(0); r < 0.015 || r > 0.025 {
		t.Errorf("祝福武器損壞率 %.3f 應約 2%%", r)
	}
}

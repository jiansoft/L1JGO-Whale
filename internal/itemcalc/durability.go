// Package itemcalc 是道具相關的數值公式：武器耐久、強化、藥水效果表
// （原 scripts/item/*.lua）。亂數規則同 combat 套件：math/rand 全域函式，與舊 Lua 的呼叫順序一致。
package itemcalc

import "math/rand"

// random 等同 Lua 的 math.random(min, max)。
func random(min, max int) int { return rand.Intn(max+1-min) + min }

// DurabilityContext 是武器耐久損耗判定所需資料。
type DurabilityContext struct {
	EnchantLvl        int
	Bless             int // 0=祝福 1=一般 2=詛咒
	CurrentDurability int
}

// DurabilityResult 是耐久損耗判定結果。
type DurabilityResult struct {
	ShouldDamage  bool
	MaxDurability int
}

// DurabilityDamage 判定武器這次是否損壞一點耐久。
// 最大損壞程度 = 強化等級 + 5（至少 5）；已到上限不再損壞；擲 1~100，祝福武器 < 3、其餘 < 10 才損壞。
func DurabilityDamage(ctx DurabilityContext) DurabilityResult {
	maxDur := max(ctx.EnchantLvl+5, 5)
	if ctx.CurrentDurability >= maxDur {
		return DurabilityResult{MaxDurability: maxDur}
	}
	threshold := 10
	if ctx.Bless == 0 {
		threshold = 3
	}
	return DurabilityResult{ShouldDamage: random(1, 100) < threshold, MaxDurability: maxDur}
}

package itemcalc

import "math"

// EnchantContext 是強化卷軸判定所需資料。
type EnchantContext struct {
	ScrollBless  int     // 0=祝福 1=一般 2=詛咒（對齊 Java／DB 慣例）
	EnchantLvl   int     // 目前強化等級
	SafeEnchant  int     // 道具的安全強化值
	Category     int     // 1=武器 2=防具
	WeaponChance float64 // 武器成功率設定（0.0~1.0）
	ArmorChance  float64 // 防具成功率設定（0.0~1.0）
}

// EnchantResult 是強化判定結果。
// Result：success 成功加 Amount 級；nochange 白光（+9 以上才有）；break 道具消失；minus 詛咒卷扣 Amount 級。
type EnchantResult struct {
	Result string
	Amount int
}

// floorDiv 等同 Lua 的 math.floor(a / b)（b > 0）。
func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && a < 0 {
		q--
	}
	return q
}

// randomELevel 是 Java RandomELevel：祝福卷軸在低強化等級可能一次 +1/+2/+3。
//
//	+0~2：31% +1、45% +2、24% +3；+3~5：50% +1、50% +2；+6 以上與一般卷軸：一律 +1。
func randomELevel(enchantLvl, scrollBless int) int {
	if scrollBless == 0 {
		switch {
		case enchantLvl <= 2:
			switch j := random(1, 100); {
			case j <= 31:
				return 1
			case j <= 76:
				return 2
			}
			return 3
		case enchantLvl >= 3 && enchantLvl <= 5:
			if random(1, 100) <= 50 {
				return 2
			}
			return 1
		}
	}
	return 1
}

// Enchant 判定一次強化（Java Enchant.java）。安全值為負代表不能強化，呼叫前就要擋下，否則防具的機率會除以零。
func Enchant(ctx EnchantContext) EnchantResult {
	// 詛咒卷軸：一律 -1，-7 以下再用會消失
	if ctx.ScrollBless == 2 {
		if ctx.EnchantLvl <= -7 {
			return EnchantResult{Result: "break"}
		}
		return EnchantResult{Result: "minus", Amount: 1}
	}

	// 安全強化值以下必成功
	if ctx.EnchantLvl < ctx.SafeEnchant {
		return EnchantResult{Result: "success", Amount: randomELevel(ctx.EnchantLvl, ctx.ScrollBless)}
	}

	rnd := random(1, 100)
	var chance int
	if ctx.Category == 1 {
		// 武器：機率固定，+8 以下 (100 + 3C) / 3，+9 以上 (100 + 3C) / 6（C = 設定值 × 100）
		wc := int(math.Floor(ctx.WeaponChance*100 + 0.5))
		if ctx.EnchantLvl >= 9 {
			chance = floorDiv(100+3*wc, 6)
		} else {
			chance = floorDiv(100+3*wc, 3)
		}
	} else {
		// 防具（Java Enchant.java）：骨／黑米索莉（安全值 0）強化等級 +2 補正
		ac := int(math.Floor(ctx.ArmorChance*100 + 0.5))
		eLvl := ctx.EnchantLvl
		if ctx.SafeEnchant == 0 {
			eLvl += 2
		}
		// 舊 Lua 這裡有 eLvl <= 0 的保護，但走到這裡時 eLvl 一定 >= 1（強化等級低於安全值已在前面必成功），故省略。
		if ctx.EnchantLvl >= 9 {
			chance = floorDiv(100+eLvl*ac, eLvl*2)
		} else {
			chance = floorDiv(100+eLvl*ac, eLvl)
		}
	}

	switch {
	case rnd < chance:
		return EnchantResult{Result: "success", Amount: randomELevel(ctx.EnchantLvl, ctx.ScrollBless)}
	case ctx.EnchantLvl >= 9 && rnd < chance*2:
		return EnchantResult{Result: "nochange"} // +9 以上才有白光
	}
	return EnchantResult{Result: "break"}
}

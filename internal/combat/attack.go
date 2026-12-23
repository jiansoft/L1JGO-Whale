package combat

// rollHit 是 d20 命中判定：fumble 必失敗、critical 必成功，其餘與防禦值比較。
// 每次判定固定消耗一次 random(1, 20)。
func rollHit(hitRate, ac int) bool {
	attackRoll := random(1, 20) + hitRate - 10
	defense := 10 - ac
	fumble := hitRate - 9
	critical := hitRate + 10
	switch {
	case attackRoll <= fumble:
		return false
	case attackRoll >= critical:
		return true
	default:
		return attackRoll > defense
	}
}

// MeleeAttack 是玩家近戰攻擊（原 calc_melee_attack）。
func MeleeAttack(ctx CombatContext) CombatResult {
	str := ctx.AttackerSTR
	baseStr := ctx.AttackerBaseSTR
	if baseStr <= 0 {
		baseStr = str
	}
	weaponDmg := ctx.AttackerWeapon
	if weaponDmg <= 0 {
		weaponDmg = 4
	}

	pureStr := pureStatBonus(baseStr)
	hitRate := ctx.AttackerLevel + lookup(&strHit, str) + pureStr + ctx.AttackerHitMod

	isHit := rollHit(hitRate, ctx.TargetAC)
	damage := 0
	var effect byte
	if isHit {
		base := random(1, weaponDmg)
		if ctx.MaxHitChance > 0 && random(1, 100) <= ctx.MaxHitChance {
			base = weaponDmg
		}
		critChance := lookup(&strCrit, str) // 近戰沒有額外暴擊率來源
		if baseStr >= 45 {
			critChance++
		}
		if critChance > 0 && random(0, 99) < critChance {
			base = weaponDmg * 2
		}
		if ctx.MaxHitChance > 0 && base >= weaponDmg { // 自然擲出最大值也算（同 Java）
			effect = EffectClaw
		}
		damage = base + lookup(&strDmg, str) + pureStr + ctx.AttackerDmgMod
		if ctx.DoubleHitChance > 0 && random(1, 100) <= ctx.DoubleHitChance {
			// 只有武器本身的傷害加倍，力量與其他裝備的加成不變
			damage += max(0, base+ctx.WeaponDmgMod)
			effect = EffectDoubleHit
		}
		if ctx.TargetClassType >= 0 {
			damage -= ACDefense(ctx.TargetClassType, ctx.TargetAC)
		}
		if damage < 1 {
			damage = 1
		}
	}
	return CombatResult{IsHit: isHit, Damage: damage, Effect: effect}
}

// RangedAttack 是玩家弓箭攻擊（原 calc_ranged_attack）。
func RangedAttack(ctx RangedCombatContext) CombatResult {
	dex := ctx.AttackerDEX
	baseDex := ctx.AttackerBaseDEX
	if baseDex <= 0 {
		baseDex = dex
	}
	arrowDmg := ctx.AttackerArrowDmg

	pureDex := pureStatBonus(baseDex)
	hitRate := ctx.AttackerLevel + lookup(&dexHit, dex) + pureDex + ctx.AttackerBowHitMod

	isHit := rollHit(hitRate, ctx.TargetAC)
	isHit = applyEREvasion(isHit, ctx.TargetDodge)

	damage := 0
	if isHit {
		// Java：弓的傷害骰歸零，傷害骰只有箭矢（add_dmg > 0 才擲）。
		base := 0
		if arrowDmg > 0 {
			base = random(1, arrowDmg)
		}
		critChance := lookup(&dexCrit, dex)
		if baseDex >= 45 {
			critChance++
		}
		if critChance > 0 && random(0, 99) < critChance {
			base = max(0, arrowDmg)
		}
		damage = base + lookup(&dexDmg, dex) + pureDex + ctx.AttackerBowDmgMod
		if ctx.TargetClassType >= 0 {
			damage -= ACDefense(ctx.TargetClassType, ctx.TargetAC)
		}
		if damage < 1 {
			damage = 1
		}
	}
	return CombatResult{IsHit: isHit, Damage: damage}
}

// NpcMelee 是怪物近戰攻擊（原 calc_npc_melee）。
func NpcMelee(ctx CombatContext) CombatResult {
	weaponDmg := ctx.AttackerWeapon
	if weaponDmg <= 0 {
		weaponDmg = 4
	}
	hitRate := ctx.AttackerLevel + lookup(&strHit, ctx.AttackerSTR) + lookup(&dexHit, ctx.AttackerDEX) + ctx.AttackerHitMod

	isHit := rollHit(hitRate, ctx.TargetAC)
	damage := 0
	if isHit {
		base := random(1, weaponDmg)
		damage = max(1, base+lookup(&strDmg, ctx.AttackerSTR)+ctx.AttackerDmgMod)
	}
	return CombatResult{IsHit: isHit, Damage: damage}
}

// NpcRanged 是怪物遠程攻擊（原 calc_npc_ranged）。
func NpcRanged(ctx CombatContext) CombatResult {
	weaponDmg := ctx.AttackerWeapon
	if weaponDmg <= 0 {
		weaponDmg = 4
	}
	hitRate := ctx.AttackerLevel + lookup(&dexHit, ctx.AttackerDEX) + ctx.AttackerHitMod

	isHit := rollHit(hitRate, ctx.TargetAC)
	isHit = applyEREvasion(isHit, ctx.TargetDodge)

	damage := 0
	if isHit {
		base := random(1, weaponDmg)
		damage = max(1, base+lookup(&dexDmg, ctx.AttackerDEX)+ctx.AttackerDmgMod)
	}
	return CombatResult{IsHit: isHit, Damage: damage}
}

package combat

import "math"

// SkillDamageContext 是技能傷害計算所需的已打包資料。
type SkillDamageContext struct {
	// 技能
	SkillID         int
	DamageValue     int
	DamageDice      int
	DamageDiceCount int
	SkillLevel      int
	Attr            int // 屬性：0=無, 1=地, 2=火, 4=水, 8=風, 16=光

	// 攻擊者
	AttackerLevel            int
	AttackerSTR              int
	AttackerBaseSTR          int
	AttackerDEX              int
	AttackerBaseDEX          int
	AttackerINT              int
	AttackerBaseINT          int
	AttackerWIS              int
	AttackerSP               int
	AttackerDmgMod           int
	AttackerHitMod           int
	AttackerWeapon           int // 武器最大傷害（0 = 空手）
	AttackerWeaponMagicDmg   int // 武器的魔法傷害加成，和骰子一起乘上智力係數
	AttackerHP               int
	AttackerMaxHP            int
	AttackerMagicCrit        int // 1～6 級魔法的爆擊率（%），怪物是 0
	AttackerOriginalMagicHit int

	// 目標
	TargetAC       int
	TargetLevel    int
	TargetMR       int
	TargetFireRes  int
	TargetWaterRes int
	TargetWindRes  int
	TargetEarthRes int
	TargetMP       int
}

// SkillDamageResult 是技能傷害計算結果。
type SkillDamageResult struct {
	Damage   int
	DrainMP  int // 從目標吸走的 MP（心靈破壞）
	HitCount int // 打擊次數（預設 1）
}

const (
	attrEarth = 1
	attrFire  = 2
	attrWater = 4
	attrWind  = 8

	skillMindBreak     = 207
	skillJoyOfPain     = 218
	skillCriticalBlow  = 108
	skillBoneBreak     = 208
	healLawfulDivisor  = 32768.0
	mindBreakWisFactor = 5
	mindBreakDrainMP   = 5
	joyOfPainDivisor   = 5
	magicCritMultipler = 1.5
	magicCritMaxLevel  = 6 // 這個等級以下的魔法才會爆擊
)

// SkillDamage 依技能分派傷害公式（原 calc_skill_damage）。
func SkillDamage(ctx SkillDamageContext) SkillDamageResult {
	switch {
	case ctx.SkillID == skillMindBreak:
		return mindBreak(ctx)
	case ctx.SkillID == skillJoyOfPain: // 疼痛的歡愉：施法者已經損失的血量的五分之一，不看抗魔
		return SkillDamageResult{Damage: max(0, ctx.AttackerMaxHP-ctx.AttackerHP) / joyOfPainDivisor, HitCount: 1}
	case ctx.DamageValue == 0 && ctx.DamageDice == 0:
		return physicalSkill(ctx)
	default:
		return MagicDamage(ctx)
	}
}

// MagicDamage 是魔法傷害（原 calc_magic_damage，對應 Java L1Magic.calcMagicDamage）。
func MagicDamage(ctx SkillDamageContext) SkillDamageResult {
	return SkillDamageResult{Damage: max(1, ApplyMRDefense(magicDiceDamage(ctx), ctx.TargetMR, magicHit(ctx))), HitCount: 1}
}

// baseInt 是不含裝備與狀態加成的智力，沒有提供時用目前的智力。
func (ctx SkillDamageContext) baseInt() int {
	if ctx.AttackerBaseINT > 0 {
		return ctx.AttackerBaseINT
	}
	return ctx.AttackerINT
}

// magicHit 是用來抵銷目標抗魔的魔法命中。
func magicHit(ctx SkillDamageContext) int {
	return lookup(&intMagicHit, ctx.AttackerINT) + ctx.AttackerOriginalMagicHit + pureStatBonus(ctx.baseInt())
}

// magicDiceDamage 是還沒扣掉抗魔的魔法傷害（Java: L1Magic.calcMagicDiceDamage）。
func magicDiceDamage(ctx SkillDamageContext) int {
	// 一、基礎傷害與骰子
	damage := ctx.DamageValue + ctx.AttackerWeaponMagicDmg
	if ctx.DamageDice > 0 && ctx.DamageDiceCount > 0 {
		for range ctx.DamageDiceCount {
			damage += random(1, ctx.DamageDice)
		}
	}

	// 二、INT + SP 係數
	charIntel := max(1, ctx.AttackerINT+ctx.AttackerSP-12)

	// 三、四：屬性抗性與係數 (1.0 - 屬性防禦 + INT*3/32)
	coefficient := 1.0 - AttrResistance(ctx.Attr, ctx) + float64(charIntel)*3.0/32.0
	if coefficient < 0 {
		coefficient = 0
	}
	damage = int(math.Floor(float64(damage) * coefficient))

	// 五、魔法爆擊
	if ctx.SkillLevel >= 1 && ctx.SkillLevel <= magicCritMaxLevel && random(1, 100) <= ctx.AttackerMagicCrit {
		damage = int(math.Floor(float64(damage) * magicCritMultipler))
	}
	return damage + pureStatBonus(ctx.baseInt())*2
}

// physicalSkill 是物理技能傷害（原 calc_physical_skill；108、208 等）。
func physicalSkill(ctx SkillDamageContext) SkillDamageResult {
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
	if !rollHit(hitRate, ctx.TargetAC) {
		return SkillDamageResult{HitCount: 1}
	}

	damage := random(1, weaponDmg) + lookup(&strDmg, str) + pureStr + ctx.AttackerDmgMod
	switch ctx.SkillID {
	case skillCriticalBlow: // 必定追加等級與 STR/3
		damage += ctx.AttackerLevel + floorDiv(str, 3)
	case skillBoneBreak:
		damage += floorDiv(ctx.AttackerLevel, 3)
	}
	return SkillDamageResult{Damage: max(1, damage), HitCount: 1}
}

// mindBreak 是心靈破壞（207）：目標還有 5 點魔力時扣掉，並加上施法者精神 5 倍的傷害，最後照抗魔減少
// （Java: L1Magic.calcPcMagicDamage、calcNpcMagicDamage）。
func mindBreak(ctx SkillDamageContext) SkillDamageResult {
	res := SkillDamageResult{HitCount: 1}
	damage := magicDiceDamage(ctx)
	if ctx.TargetMP >= mindBreakDrainMP {
		damage += ctx.AttackerWIS * mindBreakWisFactor
		res.DrainMP = mindBreakDrainMP
	}
	res.Damage = max(0, ApplyMRDefense(damage, ctx.TargetMR, magicHit(ctx)))
	return res
}

// AttrResistance 是魔法屬性減傷比例，大約是抗性的百分之一（l1j-tw L1Magic.calcAttrResistance）；
// 負抗性會增加傷害，無屬性或光屬性回傳 0。
//
// 舊 Lua 版是 |抗性| / 10：抗性 10 就幾乎免疫，負抗性也算減傷。
func AttrResistance(attr int, ctx SkillDamageContext) float64 {
	var resist int
	switch attr {
	case attrEarth:
		resist = ctx.TargetEarthRes
	case attrFire:
		resist = ctx.TargetFireRes
	case attrWater:
		resist = ctx.TargetWaterRes
	case attrWind:
		resist = ctx.TargetWindRes
	default:
		return 0
	}
	return resistRate(resist)
}

// resistRate 是屬性抗性換算成的減傷比例，負抗性回傳負值（傷害增加）。
func resistRate(resist int) float64 {
	return math.Trunc(0.32*float64(resist)) / 32
}

// AttrEnchantDamage 是武器屬性強化的額外傷害：1～3 階各為 1、3、5 點，再依目標的屬性抗性增減
// （l1j-tw L1Attack.calcAttrEnchantDmg）。
func AttrEnchantDamage(level, resist int) int {
	if level <= 0 {
		return 0
	}
	return max(0, int(float64(2*level-1)*(1-resistRate(resist))))
}

// ApplyMRDefense 套用目標 MR 減傷（Java L1MagicPc.calcMrDefense，玩家施法公式）。
func ApplyMRDefense(damage, mr, magicHit int) int {
	if mr <= 0 {
		return damage
	}
	// 係數以百分比整數計算（舊 Lua 用浮點，0.6 - 0.15 會得 0.4499…，100 點傷害少 1 點）。
	var pct int
	if mr < 100 {
		pct = 100 - floorDiv(mr-magicHit, 2)
	} else {
		pct = 60 - floorDiv(mr-magicHit, 10)
	}
	if pct < 0 {
		pct = 0
	}
	return floorDiv(damage*pct, 100)
}

// HealAmount 是治療量（原 calc_heal_amount）。
func HealAmount(damageValue, damageDice, damageDiceCount, intel, lawful, leverage int) int {
	_ = damageDiceCount // 舊公式只用 damage_value 加魔法加成當骰數
	if leverage <= 0 {
		leverage = 10
	}

	var magicBonus int
	switch {
	case intel <= 5:
		magicBonus = -2
	case intel <= 8:
		magicBonus = -1
	case intel <= 11:
		magicBonus = 0
	case intel <= 14:
		magicBonus = 1
	case intel <= 17:
		magicBonus = 2
	case intel <= 24:
		magicBonus = intel - 15
	default:
		magicBonus = 10 // 25 以上原表 10~13，一律封頂 10
	}
	magicBonus = min(magicBonus, 10)

	heal := 0
	diceCount := damageValue + magicBonus
	if damageDice > 0 && diceCount > 0 {
		for range diceCount {
			heal += random(1, damageDice)
		}
	}
	h := float64(heal)
	if lawful > 0 {
		h = math.Floor(h * (1.0 + float64(lawful)/healLawfulDivisor))
	}
	h = math.Floor(h * (float64(leverage) / 10.0))
	return max(0, int(h))
}

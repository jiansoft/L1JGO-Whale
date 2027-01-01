package combat

// PlayerStrike 是玩家用武器打一下所需的資料（l1j-tw L1Attack）。
type PlayerStrike struct {
	Class, Level, STR, DEX int

	Ranged bool // 弓或鐵手甲：傷害看敏捷與箭矢，不擲武器骰
	Fist   bool // 空手：傷害固定 1～2
	Sure   bool // 奇古獸：一定打中

	MaxDice        bool // 烈焰之魂：武器骰一定擲出最大值
	TargetIsPlayer bool // 玩家的負防禦是擲骰決定的，怪物是固定值
	Hit            int  // 武器、強化、裝備、狀態與負重的命中加成
	WeaponDice     int  // 武器傷害骰的面數
	AmmoDice       int  // 箭矢或飛刀傷害骰的面數
	WeaponBonus    int  // 武器本身固定加上的傷害：額外傷害、強化與材質；雙刀雙擊時一起加倍
	AttrBonus      int  // 屬性強化的傷害
	DmgMod         int  // 其他裝備與狀態的傷害加成

	// 黑妖武器的特殊機率（%），0 代表沒有。
	MaxHitChance      int // 鋼爪：打出武器最大傷害
	DoubleHitChance   int // 雙刀：武器傷害加倍
	DoubleBreakChance int // 雙重破壞：武器傷害再加倍

	TargetAC    int
	TargetDodge int // 近距離迴避，直接從攻擊骰扣掉
	TargetER    int // 遠距離迴避（%），打中後再判定一次；只有弓要看
}

// Attack 判定有沒有打中並擲出傷害，還沒扣掉目標的減傷。
func (s PlayerStrike) Attack() CombatResult {
	if !s.Sure && !s.hits() {
		return CombatResult{}
	}
	damage, effect := s.damage()
	if damage <= 0 {
		return CombatResult{}
	}
	return CombatResult{IsHit: true, Damage: damage, Effect: effect}
}

func (s PlayerStrike) hits() bool {
	rate := s.Level + lookup(&strHit, s.STR) + lookup(&dexHit, s.DEX) + classHitBonus(s.Class, s.Level) + s.Hit
	defense := 10 - s.TargetAC
	if s.TargetIsPlayer && s.TargetAC < 0 {
		defense = 10 + random(1, max(1, -s.TargetAC*3/2))
	}
	return RollHit(rate-10, defense, s.TargetDodge) && (s.TargetER <= 0 || s.TargetER < random(1, 100))
}

func (s PlayerStrike) damage() (int, byte) {
	if s.Fist {
		return random(4, 8) / 4, 0
	}
	weapon, effect := s.weaponDamage()
	damage := weapon + s.DmgMod + classDmgBonus(s.Class, s.Level, s.Ranged)
	if !s.Ranged {
		return damage + lookup(&strDmg, s.STR), effect
	}
	if s.AmmoDice > 0 {
		damage += random(1, s.AmmoDice)
	}
	return damage + lookup(&dexDmg, s.DEX), effect
}

// weaponDamage 是武器本身的傷害與攻擊特效。
func (s PlayerStrike) weaponDamage() (damage int, effect byte) {
	if !s.Ranged && s.WeaponDice > 0 {
		damage = random(1, s.WeaponDice)
		if s.MaxDice || chance(s.MaxHitChance) {
			damage = s.WeaponDice
		}
		if s.MaxHitChance > 0 && damage == s.WeaponDice { // 自然擲出最大值也有爪痕
			effect = EffectClaw
		}
	}
	damage += s.WeaponBonus
	if chance(s.DoubleHitChance) {
		damage, effect = damage*2, EffectDoubleHit
	}
	damage += s.AttrBonus
	if chance(s.DoubleBreakChance) {
		damage *= 2
	}
	return damage, effect
}

// RollHit 擲 d20 判定攻擊有沒有打中：扣掉迴避後 1 以下必定失手、20 以上必定命中，
// 其餘要讓攻擊值大於防禦值。
func RollHit(hit, defense, dodge int) bool {
	roll := random(1, 20) - dodge
	switch {
	case roll <= 1:
		return false
	case roll >= 20:
		return true
	}
	return roll+hit > defense
}

func chance(percent int) bool { return percent > 0 && random(1, 100) <= percent }

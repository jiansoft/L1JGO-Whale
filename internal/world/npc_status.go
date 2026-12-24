package world

import "slices"

// 會改變怪物能力的玩家技能，存在 NpcInfo.ActiveDebuffs。
const (
	statusWeakness      int32 = 47  // 弱化術
	statusDisease       int32 = 56  // 疾病術
	statusEraseMagic    int32 = 153 // 魔法消除
	statusGuardBrake    int32 = 183 // 護衛毀滅
	statusResistFear    int32 = 188 // 恐懼無助
	statusHorrorOfDeath int32 = 193 // 驚悚死神
	statusPanic         int32 = 217 // 恐慌
)

var (
	// NpcSlowSkills 是讓怪物緩速的技能：緩速術、集體緩速術、地面障礙。
	NpcSlowSkills = []int32{29, 76, 152}
	// NpcHasteSkills 是讓怪物、寵物與召喚獸加速的技能：加速術、強力加速術、加速藥水。
	NpcHasteSkills = []int32{43, 54, StatusHastePotion}
)

// StatusHastePotion 是喝了綠色藥水或加速藥水的狀態（Java: STATUS_HASTE）。
const StatusHastePotion int32 = 1001

// S_SkillHaste 與 S_PUT_OBJECT 使用的一段加速狀態。
const (
	NpcSpeedNormal byte = iota
	NpcSpeedHaste
	NpcSpeedSlow
)

// maxDrainedMana 是玩家用魔力奪取從一隻怪物身上最多能得到的魔力（Java: MANA_DRAIN_LIMIT_PER_NPC）。
const maxDrainedMana int32 = 40

// HasAnyDebuff 回報怪物身上是否有其中任何一種狀態。
func (n *NpcInfo) HasAnyDebuff(skillIDs []int32) bool {
	return slices.ContainsFunc(skillIDs, n.HasDebuff)
}

// SpeedState 是怪物目前的一段加速狀態。
func (n *NpcInfo) SpeedState() byte {
	switch {
	case n.HasAnyDebuff(NpcSlowSkills):
		return NpcSpeedSlow
	case n.HasAnyDebuff(NpcHasteSkills):
		return NpcSpeedHaste
	}
	return NpcSpeedNormal
}

// SpeedAdjusted 依加速、緩速調整一個動作的毫秒數（Java: calcSleepTime）。二段加速已經算在模板的速度裡。
func (n *NpcInfo) SpeedAdjusted(millis int) int {
	switch n.SpeedState() {
	case NpcSpeedSlow:
		return millis * 2
	case NpcSpeedHaste:
		return millis - millis/4
	}
	return millis
}

// statusSum 加總身上各狀態的數值。
func (n *NpcInfo) statusSum(values map[int32]int) (sum int) {
	for skillID, v := range values {
		if n.HasDebuff(skillID) {
			sum += v
		}
	}
	return sum
}

var (
	// 恐懼無助降低閃避，在命中判定裡等於防禦變差同樣的點數。
	statusAC  = map[int32]int{statusDisease: 12, statusGuardBrake: 15, statusResistFear: 5}
	statusSTR = map[int32]int{statusHorrorOfDeath: -5, statusPanic: -1}
	statusDEX = map[int32]int{statusPanic: -1}
	statusHit = map[int32]int{statusWeakness: -1}
	statusDmg = map[int32]int{statusWeakness: -5, statusDisease: -6}
)

// CurrentAC 是算進狀態後的防禦，越大越容易被打中。
func (n *NpcInfo) CurrentAC() int { return int(n.AC) + n.statusSum(statusAC) }

// CurrentMR 是算進狀態後的魔防；魔法消除期間只剩四分之一。
func (n *NpcInfo) CurrentMR() int {
	if n.HasDebuff(statusEraseMagic) {
		return int(n.MR) / 4
	}
	return int(n.MR)
}

// CurrentSTR 是算進狀態後的力量。
func (n *NpcInfo) CurrentSTR() int { return max(0, int(n.STR)+n.statusSum(statusSTR)) }

// CurrentDEX 是算進狀態後的敏捷。
func (n *NpcInfo) CurrentDEX() int { return max(0, int(n.DEX)+n.statusSum(statusDEX)) }

// CurrentHitBonus 是算進狀態後的普攻命中加成。
func (n *NpcInfo) CurrentHitBonus() int { return int(n.HitBonus) + n.statusSum(statusHit) }

// StatusDamage 是身上狀態對物理傷害的增減。
func (n *NpcInfo) StatusDamage() int { return n.statusSum(statusDmg) }

// CurrentDmgBonus 是算進狀態後的普攻傷害加成。
func (n *NpcInfo) CurrentDmgBonus() int { return int(n.DmgBonus) + n.StatusDamage() }

// DrainMana 扣掉怪物的魔力並回傳施法者得到多少：怪物照扣，但一隻怪物一生最多給出 maxDrainedMana。
func (n *NpcInfo) DrainMana(amount int32) (gained int32) {
	amount = max(0, min(amount, n.MP))
	n.MP -= amount
	gained = min(amount, maxDrainedMana-n.ManaDrained)
	n.ManaDrained += gained
	return gained
}

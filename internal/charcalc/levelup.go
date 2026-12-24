// Package charcalc 是角色數值公式：升級 HP/MP、建立角色的初始資料、HP/MP 自然回復
// （原 scripts/core/levelup.lua、scripts/character/*.lua）。
//
// 亂數一律走 math/rand 全域函式，呼叫順序與舊 Lua（gopher-lua 的 math.random）相同。
package charcalc

import "math/rand"

// random 等同 Lua 的 math.random(min, max)。
func random(min, max int) int { return rand.Intn(max+1-min) + min }

// 職業代碼：0=王族 1=騎士 2=精靈 3=法師 4=黑暗精靈 5=龍騎士 6=幻術師。
var (
	levelUpBaseHP = map[int]int{0: 11, 1: 17, 2: 10, 3: 7, 4: 10, 5: 13, 6: 9}
	// 升級 MP 的職業倍率（分子, 分母）：王族 ×1、騎士 ×2/3、精靈 ×3/2、法師 ×2、黑暗精靈 ×3/2、龍騎士 ×2/3、幻術師 ×5/3
	levelUpMPMult = map[int][2]int{0: {1, 1}, 1: {2, 3}, 2: {3, 2}, 3: {2, 1}, 4: {3, 2}, 5: {2, 3}, 6: {5, 3}}
)

// LevelUpResult 是一次升級增加的 HP 與 MP。
type LevelUpResult struct {
	HP int
	MP int
}

// maxVitals 是各職業靠升級能到的 HP/MP 上限，不含裝備與狀態的加成（l1j-tw charsettings.properties）。
var maxVitals = map[int]LevelUpResult{
	0: {1400, 800},
	1: {2000, 600},
	2: {1400, 900},
	3: {1000, 1200},
	4: {1400, 900},
	5: {1800, 600},
	6: {1100, 1100},
}

// LevelUpWithin 計算一次升級的增量，基礎值加上去不超過職業上限；已經超過的不再增加，也不扣回。
func LevelUpWithin(classType, con, wis, baseMaxHP, baseMaxMP int) LevelUpResult {
	gain := LevelUp(classType, con, wis)
	limit, ok := maxVitals[classType]
	if !ok {
		return gain
	}
	return LevelUpResult{
		HP: max(0, min(gain.HP, limit.HP-baseMaxHP)),
		MP: max(0, min(gain.MP, limit.MP-baseMaxMP)),
	}
}

// LevelUp 計算一次升級的 HP/MP 增量（Java CalcStat.calcStatHp / calcStatMp）。
// 先擲 HP 再擲 MP，順序與舊 Lua 的橋接相同。
func LevelUp(classType, con, wis int) LevelUpResult {
	return LevelUpResult{HP: levelUpHP(classType, con), MP: levelUpMP(classType, wis)}
}

func levelUpHP(classType, con int) int {
	base, ok := levelUpBaseHP[classType]
	if !ok {
		base = 10
	}
	hp := base + random(0, 1)
	if con > 15 {
		hp += con - 15
	}
	return max(0, hp)
}

// seedY 是 WIS 對應的 MP 隨機範圍。
func seedY(wis int) int {
	switch {
	case wis == 9 || (wis >= 12 && wis <= 17):
		return 3
	case (wis >= 18 && wis <= 23) || wis == 25 || wis == 26 || wis == 29 || wis == 30 || wis == 33 || wis == 34:
		return 4
	case wis == 24 || wis == 27 || wis == 28 || wis == 31 || wis == 32 || wis >= 35:
		return 5
	}
	return 2
}

// seedZ 是 WIS 對應的 MP 基本加成。
func seedZ(wis int) int {
	switch {
	case wis >= 33:
		return 6
	case wis >= 29:
		return 5
	case wis >= 25:
		return 4
	case wis >= 21:
		return 3
	case wis >= 15:
		return 2
	case wis >= 10:
		return 1
	}
	return 0
}

func levelUpMP(classType, wis int) int {
	mp := random(1, seedY(wis)) + seedZ(wis)
	if m, ok := levelUpMPMult[classType]; ok {
		mp = mp * m[0] / m[1] // 全為非負數，整數除法等同 math.floor
	}
	return max(0, mp)
}

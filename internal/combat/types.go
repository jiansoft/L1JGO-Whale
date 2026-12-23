// Package combat 是戰鬥數值公式的純 Go 實作（原本寫在 scripts/combat/*.lua）。
//
// 亂數一律走 math/rand 的全域函式，且呼叫順序與參數都和舊 Lua 版（gopher-lua 的
// math.random）相同，所以在同一個種子下結果逐位元一致；parity_test 以舊 Lua 為對照。
package combat

import "math/rand"

// CombatContext 是近戰／怪物攻擊所需的已打包資料。
type CombatContext struct {
	AttackerLevel   int
	AttackerSTR     int
	AttackerBaseSTR int
	AttackerDEX     int
	AttackerWeapon  int // 武器最大傷害（0 = 空手 = 4）
	AttackerHitMod  int // 裝備命中修正
	AttackerDmgMod  int // 裝備傷害修正
	TargetAC        int
	TargetLevel     int
	TargetMR        int
	TargetClassType int // 目標職業（-1=NPC, 0-7=玩家職業）— AC 防禦加成用
	TargetDodge     int // ER / 遠程閃避

	// 黑妖武器的特殊機率（%），0 = 沒有。只有近戰攻擊使用。
	MaxHitChance    int // 鋼爪：打出武器最大傷害
	DoubleHitChance int // 雙刀：武器傷害加倍
	WeaponDmgMod    int // AttackerDmgMod 之中屬於武器本身的部分，雙刀加倍時一起加倍
}

// 攻擊封包最後一個位元組的特效（Java: S_AttackPacket）。
const (
	EffectClaw      byte = 2 // 鋼爪打出最大傷害的爪痕
	EffectDoubleHit byte = 4 // 雙刀雙擊
)

// RangedCombatContext 是弓箭攻擊所需的已打包資料。
type RangedCombatContext struct {
	AttackerLevel     int
	AttackerSTR       int
	AttackerDEX       int
	AttackerBaseDEX   int
	AttackerArrowDmg  int // 箭矢傷害上限（Java calLongRageDamage 的 add_dmg）：箭的小型或大型傷害，堅硬怪減半；沙哈之弓無箭 15；弓本身不算傷害
	AttackerBowHitMod int // 弓命中修正（裝備＋buff）
	AttackerBowDmgMod int // 弓傷害修正（裝備＋buff）
	TargetAC          int
	TargetLevel       int
	TargetMR          int
	TargetClassType   int // 目標職業（-1=NPC, 0-7=玩家職業）
	TargetDodge       int // ER / 遠程閃避
}

// CombatResult 是一次攻擊判定的結果。
type CombatResult struct {
	IsHit  bool
	Damage int
	Effect byte // 0 = 沒有特效
}

// random 等同 Lua 的 math.random(min, max)：回傳 [min, max] 的整數。
// 刻意與 gopher-lua 的實作使用同一個全域亂數與同樣的呼叫形式（rand.Intn(max+1-min)+min），
// 在同一個種子下產生相同序列。
func random(min, max int) int {
	return rand.Intn(max+1-min) + min
}

// floorDiv 等同 Lua 的 math.floor(a / b)（b > 0）：負數向下取整。
func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && a < 0 {
		q--
	}
	return q
}

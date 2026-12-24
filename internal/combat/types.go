// Package combat 是戰鬥數值公式的純 Go 實作。物理攻擊照 l1j-tw 的 L1Attack；
// 其餘公式從 scripts/combat/*.lua 搬來，parity_*_test 以舊 Lua 為對照。
//
// 亂數一律走 math/rand 的全域函式，呼叫形式和 gopher-lua 的 math.random 相同，
// 所以搬來的公式在同一個種子下結果逐位元一致。
package combat

import "math/rand"

// 攻擊封包最後一個位元組的特效（Java: S_AttackPacket）。
const (
	EffectClaw      byte = 2 // 鋼爪打出最大傷害的爪痕
	EffectDoubleHit byte = 4 // 雙刀雙擊
)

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

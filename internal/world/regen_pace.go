package world

// 每秒累積的回復點數（l1j-tw L1PcInstance REGENSTATE_*）：走路時減半，攻擊時剩四分之一。
const (
	RegenIdle      = 4
	RegenMoving    = 2
	RegenAttacking = 1
)

// SlowRegen 記下這一秒做的動作；做了好幾種時以最慢的為準。
func (p *PlayerInfo) SlowRegen(points int) {
	p.RegenPace = min(p.RegenPoints(), points)
}

// RegenPoints 是這一秒累積的回復點數。
func (p *PlayerInfo) RegenPoints() int {
	if p.RegenPace == 0 {
		return RegenIdle
	}
	return p.RegenPace
}

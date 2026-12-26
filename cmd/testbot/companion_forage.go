package main

import "time"

// ============================================================
// 分頭打怪：以前隊員只打隊長選的那一隻，隊長在找怪時四個人都在乾等。
// 現在隊長那邊不缺人手時，就近打自己一個人應付得來的怪物；經驗整隊一起分。
// ============================================================

const (
	forageNear  = 10               // 離隊長幾格內的怪物才自己去打
	forageHale  = 70               // 血量幾 % 以上才去；一個人打受的傷比較重，低於這個就跟著隊長慢慢回
	forageHurt  = 0.1              // 一場架受的傷不能超過滿血的幾成
	forageFor   = 10 * time.Second // 幾秒內打得完才去，隊長有事時很快就能過去
	forageDone  = 4 * time.Second  // 隊友幾秒內就能打倒的，不用再過去幫忙
	forageAgain = time.Second      // 附近沒有適合的，隔多久再看一次
)

// forage 讓隊員挑一隻怪物來打：隊長那邊不缺人手時打自己的，附近沒有適合的才去幫忙。
func (b *companion) forage(now time.Time) (int32, bool) {
	p, ok := b.captainPost(now)
	if !ok || b.peaceful(now) || p.mapID != b.mapID || b.at.distance(p.at) > squadSoon {
		return 0, false
	}
	if !p.mentor && !p.homing && !p.rushing && b.hp*100 >= b.maxHP*forageHale && now.After(b.nextForage) {
		if id, ok := b.preyWhere(p.at, forageNear, b.handy, now); ok {
			b.ownPrey = id
			return id, true
		}
		b.nextForage = now.Add(forageAgain)
	}
	if id, ok := b.orders(now); ok && b.catchable(id, now) {
		return id, true
	}
	return 0, false
}

// handy 判斷這群怪物自己一個人是不是很快、很輕鬆就打得完。
func (b *companion) handy(group []actor) bool {
	seconds, damage, _ := b.brawl(group)
	return seconds <= forageFor.Seconds() && damage*b.caution() <= float64(b.maxHP)*forageHurt && b.survives(group, b.hp, 0)
}

// covered 判斷隊友在打的怪物是不是不缺人手：他自己挑的，或已經在打的人幾秒內就能打倒。
func (b *companion) covered(id int32) bool {
	a, ok := b.actors[id]
	if !ok || a.foe == nil {
		return false
	}
	power := 0.0
	for _, p := range b.squad(followFar) {
		switch {
		case p.target != id:
			continue
		case p.hp < forageHale: // 打得不輕鬆，過去幫忙
			return false
		case p.alone:
			return true
		}
		power += b.strength(p)
	}
	seconds, _ := b.outcome(a)
	return power > 0 && seconds < forageDone.Seconds()*power
}

// rushing 判斷是不是正在趕去很遠的地方，路上不停下來打怪。
func (b *companion) rushing() bool { return b.trip.why == whyHunt && b.trip.far }

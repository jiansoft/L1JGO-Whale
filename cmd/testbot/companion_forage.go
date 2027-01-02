package main

import "time"

// ============================================================
// 全隊一起找怪：以前只有隊長在挑怪物，其他人貼著他走，等他動手。
// 現在隊員也會挑：看到打得贏的就叫大家來；很弱的自己處理，不用整隊圍著一隻打。
// 試過讓耐打的人往兩側散開，沒有比較快，倒下的還變多，所以大家還是走在一起。
// ============================================================

const (
	forageNear  = 10               // 隊長在打架時，離他幾格內的怪物才自己去打
	forageWide  = 20               // 隊長在找怪時，可以遠一點
	forageHale  = 70               // 血量幾 % 以上才去；一個人打受的傷比較重
	forageHurt  = 0.2              // 自己打一場受的傷不能超過滿血的幾成
	forageFor   = 15 * time.Second // 自己幾秒內打得完才去，隊長有事時很快就能過去
	forageDone  = 4 * time.Second  // 隊友幾秒內就能打倒的，不用再過去幫忙
	forageAgain = time.Second      // 附近沒有適合的，隔多久再看一次
)

// forage 讓隊員挑一隻怪物來打：很弱的自己打，隊長沒有目標時看到打得贏的就叫大家來；都沒有才去幫忙。
func (b *companion) forage(now time.Time) (int32, bool) {
	p, ok := b.captainPost(now)
	if !ok || b.peaceful(now) || p.mapID != b.mapID || b.at.distance(p.at) > squadSoon {
		return 0, false
	}
	if !p.mentor && !p.homing && !p.rushing && b.hp*100 >= b.maxHP*forageHale && now.After(b.nextForage) {
		leash := int32(forageNear)
		if p.seeking {
			leash = forageWide
		}
		if id, ok := b.preyWhere(p.at, leash, b.handy, now); ok {
			b.ownPrey, b.called = id, 0
			return id, true
		}
		if p.seeking && !b.squadBusy() {
			if id, ok := b.preyNear(p.at, leash, now); ok {
				b.ownPrey, b.called = 0, id
				return id, true
			}
		}
		b.nextForage = now.Add(forageAgain)
	}
	if id, ok := b.orders(now); ok && b.catchable(id, now) {
		return id, true
	}
	return 0, false
}

// squadBusy 判斷隊裡有沒有人在打不是自己包辦的怪物；一次只叫大家打一隻。
func (b *companion) squadBusy() bool {
	for _, p := range b.beside(squadStray) {
		if p.target != 0 && !p.alone {
			return true
		}
	}
	return false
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
	for _, p := range b.beside(followFar) {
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

// seeking 判斷隊長是不是正在附近邊走邊找怪。
func (b *companion) seeking() bool {
	return b.captain == "" && b.trip.why == whyHunt && !b.trip.far && b.target == 0 && b.restUntil.IsZero()
}

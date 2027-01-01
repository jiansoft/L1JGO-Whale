package main

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 困在大洞穴的人：那裡沒有商店，水喝完就只能等著倒下，倒下又回到洞裡的村莊，再走出去再倒下一次。
// 所以該離開時先在村莊把血養滿，湊滿幾個人、喝了加速藥水再一起去東邊的洞口。身邊有同伴就合力清掉附近的怪物，
// 只剩一個人時不停下來打；再幾秒就要倒在路上時，用卷軸回村莊重來。沒有水的人先等同血盟的王族叫他出去，見 companion_hail.go。
// ============================================================

const (
	whyLeave    = "離開大洞穴"
	cavernPass  = 401             // 大洞穴東邊的通道，穿過去就是有傳送師的歐姆地監
	blockedFor  = 2 * time.Second // 幾秒沒有前進就是被圍住了
	leaveWater  = 20              // 水剩這麼多就該走了，留著在路上喝
	exodusCrew  = 5               // 沒什麼水的湊滿幾個人再一起跑：一個人跑，沿路的怪物都盯著他
	exodusWait  = 10 * time.Minute
	exodusGrace = 3 * time.Second // 有人出發以後，幾秒內準備好的也跟上
	sweepCrew   = 2               // 身邊有幾個一起離開的人，就先合力清掉附近的怪物再往前走
	sweepRange  = 6
)

// cavebound 判斷是不是該離開大洞穴了：基地在大陸，或是水快喝完了。攻城時另外安排。
// 高手在這裡倒下太多次會掉到四十五級以下，更需要出來；其他等級不夠的是別人帶進來的，跟著他走。
func (b *companion) cavebound() bool {
	home := camps[b.camp]
	grown := b.level >= strongFrom && home.from >= strongFrom || b.level < strongFrom && b.elite()
	return grown && b.squadding() && !b.sieging && b.crew.book != nil && b.crew.maps != nil &&
		(b.mapID == cavernMap || b.mapID == cavernPass) && (!slices.Contains(deepWilds, home.mapID) || b.potions() <= leaveWater)
}

// evacuate 讓困在大洞穴的人出來；ok 是 false 代表不用，或找不到路。
func (b *companion) evacuate(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.camp == 0 && b.nextEnlist.IsZero() && b.mapID == cavernMap && b.squadding() { // 剛上線還沒安排基地，不知道自己該離開：血養滿才輪得到，會晚很多才請人來叫
		b.nextEnlist, b.camp = now.Add(enlistEvery), b.crew.settle(b.charName, now)
	}
	if !b.cavebound() {
		return nil, 0, false
	}
	was := b.target
	b.target = 0
	if b.trip.why != whyLeave {
		calm, village := len(b.attackers(now)) == 0, b.mapID == cavernMap && b.crew.maps.IsSafetyZone(b.mapID, b.at.x, b.at.y)
		if village && calm && b.potions() <= fewWater && b.awaitCall(now) { // 等盟友來叫，不要自己跑
			pkt, wait = b.idle(now)
			return pkt, wait, true
		}
		if village && calm && b.hp*10 < b.maxHP*healedPart && b.regen() > 0 { // 先把血養滿
			pkt, wait = b.idle(now)
			return pkt, wait, true
		}
		if village && calm && b.potions() <= fewWater && !b.crew.exodus.join(b.charName, now) {
			pkt, wait = b.idle(now)
			return pkt, wait, true
		}
		if b.mapID == cavernMap && !village { // 還在外面，先回村莊
			if scroll := b.wayBack(now); scroll != nil {
				return scroll, 2 * time.Second, true
			}
		}
		if !village && calm && b.hp*2 < b.maxHP { // 沒有卷軸：找地方坐下來，血多一點再走
			return nil, 0, false
		}
		to := camps[b.camp].place
		if slices.Contains(deepWilds, to.mapID) { // 只是要買水，去最近的村莊
			to = camps[slices.IndexFunc(camps, func(k camp) bool { return k.from >= strongFrom && k.mapID == rally.mapID })].place
		}
		trip, found := b.tripTo(to, townNear, whyLeave, now)
		if !found || len(trip.legs) == 0 {
			return nil, 0, false
		}
		trip.apart, trip.far = true, true
		b.trip, b.ran = trip, lap{b.at, now}
	}
	if b.at != b.ran.at {
		b.ran = lap{b.at, now}
	}
	if b.failing(now) {
		if scroll := b.wayBack(now); scroll != nil {
			b.trip = journey{}
			return scroll, 2 * time.Second, true
		}
	}
	if pkt, wait, ok = b.clear(b.sweep(was, now), now); ok {
		b.trip.by = latest(b.trip.by, now.Add(time.Minute))
		return pkt, wait, true
	}
	exit := b.trip.legs
	pkt, wait, ok = b.travel(now)
	if !ok && len(exit) > 0 { // 一路打怪、繞來繞去才會逾時，不是走不到；下次還走這個洞口，另一邊的怪物多好幾倍
		delete(b.noWay, place{exit[0].mapID, exit[0].at})
	}
	if ok && pkt == nil { // 窄路上站了怪物，打開一條路
		if hit, pause, fighting := b.clear(b.blocker(), now); fighting {
			return hit, pause, true
		}
	}
	return pkt, wait, ok
}

// clear 打擋路的怪物 id；是 0 或打不到時 ok 是 false。
func (b *companion) clear(id int32, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if id == 0 {
		return nil, 0, false
	}
	b.engage(id, false)
	if pkt, wait, ok = b.fight(now); !ok {
		b.target = 0
	}
	return pkt, wait, ok
}

// sweep 是一起離開的人要合力清掉的怪物：附近會主動打人的裡面，血最少的先打，was 是剛剛在打的。
// 身邊沒什麼人時是 0：一個人打不完，直接跑過去。
func (b *companion) sweep(was int32, now time.Time) int32 {
	if b.crew.leaving(b.charName, place{b.mapID, b.at}, now) < sweepCrew {
		return 0
	}
	best, least := int32(0), int32(math.MaxInt32)
	for id, a := range b.actors {
		d := b.at.distance(a.at)
		if !a.monster || a.foe == nil || !a.foe.Agro || a.hidden || d > sweepRange || !b.seesAt(a.at) {
			continue
		}
		rank := a.hp*10 + d
		if id == was { // 差不多時不要換來換去
			rank -= 50
		}
		if rank < least {
			best, least = id, rank
		}
	}
	return best
}

// leaving 數一數 at 附近還有幾個人也正要離開大洞穴，不算 name 自己。
func (c *crew) leaving(name string, at place, now time.Time) (n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for who, p := range c.posts {
		if who != name && p.leaving && p.mapID == at.mapID && p.at.distance(at.at) <= sweepRange && now.Sub(p.when) < squadFresh {
			n++
		}
	}
	return n
}

// exodus 是等著一起離開大洞穴的人，零值就能用。
type exodus struct {
	mu    sync.Mutex
	ready map[string]wait // 養好血、在村莊裡等的人
	off   time.Time       // 上次什麼時候出發
}

// wait 是一個人從什麼時候開始等，上次說還在等是什麼時候。
type wait struct{ since, seen time.Time }

// join 說自己準備好了，回傳是不是該出發了：人夠了，剛剛有人出發，或是已經等很久而且至少有一個伴。
// 只有自己一個人時一直等：到洞口要走一百四十格，有人每次都在六十格左右倒下，一天倒了十次。
func (s *exodus) join(name string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ready == nil {
		s.ready = map[string]wait{}
	}
	maps.DeleteFunc(s.ready, func(_ string, w wait) bool { return now.Sub(w.seen) > exodusWait/10 }) // 走了或下線了
	me, waiting := s.ready[name]
	if !waiting {
		me.since = now
	}
	me.seen = now
	s.ready[name] = me
	late := !now.Before(s.off) && now.Sub(s.off) < exodusGrace
	if !late && (len(s.ready) < 2 || len(s.ready) < exodusCrew && now.Sub(me.since) < exodusWait) {
		return false
	}
	if !late {
		s.off = now
	}
	delete(s.ready, name)
	return true
}

// lap 是跑到哪裡、什麼時候到的。
type lap struct {
	at   point
	when time.Time
}

// failing 判斷再跑下去會倒在路上：再幾秒血就沒了，而且走不動，或撐不到洞口。
// 退回去只是多花幾分鐘養血，太早退反而一直出不去，所以到最後才退。
func (b *companion) failing(now time.Time) bool {
	legs, lost := b.trip.legs, b.bled(now)
	if len(legs) == 0 || legs[0].mapID != b.mapID || lost == 0 || b.hp > max(lost, b.maxHP/4) {
		return false
	}
	left := float64(b.at.distance(legs[0].at)) * b.stepEvery().Seconds()
	return now.Sub(b.ran.when) > blockedFor || float64(lost)/bleedFor.Seconds()*left >= float64(b.hp)
}

// blocker 是擋在下一步的怪物，沒有時是 0。
func (b *companion) blocker() int32 {
	if len(b.path.steps) == 0 {
		return 0
	}
	next := b.at.step(b.path.steps[0])
	for id, a := range b.actors {
		if a.monster && a.at == next {
			return id
		}
	}
	return 0
}

// wayBack 用卷軸回大洞穴的村莊；沒有卷軸或剛用過時是 nil。
func (b *companion) wayBack(now time.Time) *packet.Writer {
	scroll := cmp.Or(b.find(homeScrollID), b.find(ivoryHomeID))
	if scroll == 0 || now.Before(b.nextVanish) {
		return nil
	}
	b.nextVanish = now.Add(10 * time.Second)
	return useItem(scroll)
}

// ---------- 照實際掉血的速度判斷 ----------

const (
	bleedFor   = 5 * time.Second // 看最近幾秒掉了多少血
	nearlyDone = 2.0             // 再幾秒就全部打倒了，不用逃
)

// gash 是一次掉的血。
type gash struct {
	when time.Time
	lost int32
}

// feel 更新血量，並記下剛剛掉了多少。
func (b *companion) feel(hp, maxHP int32, now time.Time) {
	if lost := b.hp - hp; lost > 0 && maxHP == b.maxHP { // 上限變了是換裝備或輔助魔法結束，不是受傷
		b.gashes = append(slices.DeleteFunc(b.gashes, func(g gash) bool { return now.Sub(g.when) >= bleedFor }), gash{now, lost})
	}
	b.hp, b.maxHP = hp, maxHP
}

// doomed 判斷照剛剛掉血的速度，是不是再幾秒就要倒下。用怪物資料估計的傷害常常偏低：
// 放魔法的、從四面八方圍過來的都算不準，實際掉的血最可靠。
// 旁邊的隊友會一起打，撐得到怪物都倒下就不用走；倒下一次損失很大的人照舊早點走。
func (b *companion) doomed(now time.Time) bool {
	if b.bled(now) == 0 {
		return false
	}
	left := bleedFor.Seconds() * b.caution()
	if group := b.attackers(now); len(group) > 0 && b.level < strongFrom {
		seconds, _, _ := b.brawl(group)
		left = min(left, seconds/(1+b.backup(group[0].foe)))
	}
	return b.fading(left, now)
}

// bled 是最近幾秒掉了多少血。
func (b *companion) bled(now time.Time) int32 {
	lost := int32(0)
	for _, g := range b.gashes {
		if now.Sub(g.when) < bleedFor {
			lost += g.lost
		}
	}
	return lost
}

package main

import (
	"cmp"
	"errors"
	"fmt"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 護衛：很強的一群機器人（例如諸神殿堂）各自跟著一支其他血盟的隊伍，保護他們練功。
// 和帶隊不同：護衛不入隊，不分他們的經驗，也不搶他們打得贏的怪物；
// 只有怪物太強，或有人快倒下時才出手，平常幫旁邊的人補血和放輔助魔法。
// ============================================================

const (
	mostWardens = 400
	wardNear    = 3                // 跟在隊長幾格內
	wardGrace   = time.Minute      // 隊長多久沒有消息，才換別的隊伍；他可能只是去買東西
	wardStay    = 15 * time.Minute // 隔多久看一次有沒有更需要人的隊伍
	wardRetry   = 5 * time.Minute  // 去不了的隊伍，隔多久再考慮
	wardAbove   = 4                // 怪物比人高幾級以上就算很強，先打倒
	wardHurt    = 50               // 被怪物打到剩幾成血以下就出手幫忙（百分比）
	wardHeal    = 70               // 剩幾成血以下就補血（百分比）

	whyWard = "去保護隊伍"
)

// ward 是護衛負責的隊伍。
type ward struct {
	captain string
	since   time.Time // 什麼時候開始跟的
	seen    time.Time // 最近一次確認隊長還在
}

// assault 是怪物正在打某個人。
type assault struct {
	victim string
	seen   time.Time
}

func (c companionConfig) validateWardens() error {
	switch {
	case c.wardens < 0 || c.wardens > mostWardens:
		return fmt.Errorf("-wardens 要在 0 到 %d 之間", mostWardens)
	case c.wardens > 0 && (c.wardenPrefix == "" || c.wardenPrefix == c.prefix || c.mentors > 0 && c.wardenPrefix == c.mentorPrefix):
		return errors.New("-warden-prefix 不能是空的，也不能和 -prefix、-mentor-prefix 一樣")
	}
	return nil
}

// isWarden 判斷第 i 個是不是護衛：排在帶隊的人後面。
func (c companionConfig) isWarden(i int) bool { return i >= c.bots+c.mentors }

// needsWarden 判斷這個人是不是需要保護的隊長，或自己一個人練功的人。呼叫端要持有 mu。
func (c *crew) needsWarden(who string, now time.Time) bool {
	p, ok := c.posts[who]
	if !ok || p.mentor || !p.squad || c.members[who] == nil || p.hp <= 0 || now.Sub(p.when) >= squadFresh || camps[p.camp].mapID != rally.mapID {
		return false
	}
	_, follows := c.squads[who]
	return !follows
}

// guard 決定 name 保護哪一支隊伍，沒有隊伍需要人時是空的；avoid 是最近去不了的隊伍。
func (c *crew) guard(name string, avoid map[string]time.Time, now time.Time) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if mine, had := c.wards[name]; had {
		if m, follows := c.squads[mine.captain]; follows { // 隊長把位子讓給別人了
			mine.captain = m.captain
		}
		needed := c.needsWarden(mine.captain, now)
		if needed {
			mine.seen = now
		}
		if needed && now.Sub(mine.since) < wardStay || !needed && !c.posts[mine.captain].mentor && now.Sub(mine.seen) < wardGrace {
			c.wards[name] = mine
			return mine.captain
		}
		delete(c.wards, name)
	}

	guards := map[string]int{}
	for _, w := range c.wards {
		guards[w.captain]++
	}
	me := c.posts[name]
	// 沒有人保護的先，隊伍比一個人練功的先，再來是近的、人多的
	better := func(p, q string) bool {
		distance := func(who string) int32 {
			if at := c.posts[who]; at.mapID == me.mapID {
				return at.at.distance(me.at)
			}
			return 1 << 20
		}
		return cmp.Or(
			cmp.Compare(guards[p], guards[q]),
			-compareBool(len(c.bands[p]) > 0, len(c.bands[q]) > 0),
			cmp.Compare(distance(p)/squadStray, distance(q)/squadStray),
			-cmp.Compare(len(c.bands[p]), len(c.bands[q])),
			cmp.Compare(p, q),
		) < 0
	}
	best := ""
	for _, who := range c.count(now).leaders {
		if c.needsWarden(who, now) && !now.Before(avoid[who]) && (best == "" || better(who, best)) {
			best = who
		}
	}
	if best == "" {
		return ""
	}
	if c.wards == nil {
		c.wards = map[string]ward{}
	}
	c.wards[name] = ward{best, now, now}
	return best
}

// shield 讓護衛跟著自己負責的隊伍；ok 是 false 代表現在沒有隊伍要保護，先自己練功。
func (b *companion) shield(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if !b.warden || !b.squadding() || b.crew.book == nil {
		return nil, 0, false
	}
	if now.After(b.nextEnlist) {
		b.nextEnlist = now.Add(2 * time.Second)
		b.ward = b.crew.guard(b.charName, b.avoid, now)
	}
	if b.ward == "" {
		return nil, 0, false
	}
	p, known := b.crew.post(b.ward)
	if !known {
		pkt, wait = b.idle(now)
		return pkt, wait, true
	}
	b.camp = p.camp
	d := b.at.distance(p.at)
	if p.mapID == b.mapID && d <= wardNear {
		b.trip = journey{}
		pkt, wait = b.idle(now)
		return pkt, wait, true
	}
	if p.mapID == b.mapID && d <= rescueRange && !b.roundabout() {
		if pkt, wait, ok := b.walk(p.at, wardNear-1); ok {
			b.trip = journey{}
			return pkt, wait, true
		}
	}
	if pkt, wait, ok = b.goNear(place{p.mapID, p.at}, whyWard, now); !ok {
		b.cantReach(b.ward, now)
		b.ward, b.nextEnlist = "", time.Time{}
		b.crew.unguard(b.charName)
	}
	return pkt, wait, ok
}

// goNear 為了 why 去找在 to 附近走動的人；他走遠了就重新找路。ok 是 false 代表去不了。
func (b *companion) goNear(to place, why string, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.trip.why != why || b.trip.place.mapID != to.mapID || b.trip.place.at.distance(to.at) > followFar {
		trip, found := b.tripTo(to, wardNear, why, now)
		if !found || b.tooFar(trip, now) {
			return nil, 0, false
		}
		b.trip = trip
	}
	return b.travel(now)
}

// unguard 讓護衛放下現在的隊伍。
func (c *crew) unguard(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.wards, name)
}

// formidable 判斷這種怪物對這個人來說是不是太強了。
func formidable(foe *data.NpcTemplate, p post) bool {
	return foe != nil && int(foe.Level) >= int(p.level)+wardAbove
}

// menacing 是護衛現在該打的怪物：先救血最少的人，再清掉大家身邊會主動攻擊的強敵。
// 他們自己打得贏的不搶。
func (b *companion) menacing(now time.Time) (int32, bool) {
	watched := func(name string) (post, bool) {
		p := b.mate(name, huntRange+guardRange)
		if p == nil || p.mentor || p.hp <= 0 {
			return post{}, false
		}
		return *p, true
	}
	open := func(id int32, a actor) bool {
		return a.monster && !now.Before(b.skip[id]) && !now.Before(b.distant[id]) && b.at.distance(a.at) <= huntRange && b.winnable(id, now)
	}
	best, least := int32(0), int32(101)
	for id, m := range b.assaults {
		a, seen := b.actors[id]
		if !seen || now.Sub(m.seen) >= foeMemory {
			delete(b.assaults, id)
			continue
		}
		p, ok := watched(m.victim)
		if ok && p.hp < least && (p.hp < wardHurt || formidable(a.foe, p)) && open(id, a) {
			best, least = id, p.hp
		}
	}
	if best != 0 {
		return best, true
	}
	for id, a := range b.actors {
		if !a.monster || a.foe == nil || !a.foe.Agro {
			continue
		}
		for _, who := range b.actors {
			if p, ok := watched(who.name); who.player && ok && formidable(a.foe, p) && a.at.distance(who.at) <= guardRange && open(id, a) {
				return id, true
			}
		}
	}
	return 0, false
}

// wardReport 是現在有幾個護衛、保護幾支隊伍；沒有護衛時是空的。
func (c *crew) wardReport() string {
	if c.cfg.wardens == 0 || !c.cfg.escort {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	teams, people := map[string]bool{}, 0
	for _, w := range c.wards {
		if !teams[w.captain] {
			teams[w.captain] = true
			people += 1 + len(c.bands[w.captain])
		}
	}
	return fmt.Sprintf("◎ 護衛 %d／%d 人，保護 %d 支隊伍共 %d 個人", len(c.wards), c.cfg.wardens, len(teams), people)
}

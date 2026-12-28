package main

import (
	"fmt"
	"strconv"
	"time"

	"github.com/l1jgo/server/internal/expcalc"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 找回經驗：45 級以上倒下一次，扣掉的經驗要練好幾十個小時。付錢給贖罪的神女，可以拿回一部分。
// 伺服器不會說現在有沒有得找回，要走過去問才知道；剛上線時先當成有，問過以後，倒下了才再去。
// ============================================================

const (
	whyReclaim  = "去找回經驗"
	reclaimKeep = 20_000 // 付完至少要留多少錢買水
	reclaimRest = 10 * time.Minute
	reclaimSoon = 10 * time.Second // 付錢以後多久內多出來的經驗不是打怪得到的

	askReclaim   = 738 // 恢復經驗值需消耗%0金幣。想要恢復經驗值嗎?
	msgNoReclaim = 739 // 現在不能恢復經驗值。
)

// confessors 是收錢幫人找回經驗的 NPC。
var confessors = []int32{70530, 70611, 70658, 70701, 70757, 70781, 70801, 70823}

// plea 是走去找 NPC 問一件事的狀態。
type plea struct {
	next time.Time // 什麼時候以後再去
	at   time.Time // 什麼時候開口的；零值代表還沒問
}

// penance 是找回經驗的狀態。
type penance struct {
	plea
	absolved bool      // 問過了，現在沒有得找回
	price    int32     // 上次付不起時聽到的價錢；正義值是負的要付兩倍
	paidAt   time.Time // 什麼時候付錢的
}

// reclaim 讓倒下過的高手付錢找回經驗；ok 是 false 代表不用去，或去不了。
func (b *companion) reclaim(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	p := &b.penance
	if b.level < strongFrom || p.absolved || now.Before(p.next) || b.potions() <= potionsLow || b.bracing(now) || !b.affordsPenance() {
		p.at = time.Time{}
		b.dropTrip(whyReclaim)
		return nil, 0, false
	}
	return b.petition(&p.plea, confessors, "exp", whyReclaim, reclaimRest, now)
}

// affordsPenance 判斷錢夠不夠找回經驗：要留著買水，正在存錢買裝備的先買裝備。
func (b *companion) affordsPenance() bool {
	spare := int64(b.count(adenaID)) - reclaimKeep
	if b.desire.item != 0 {
		spare -= withTax(b.desire.price)
	}
	return spare >= int64(max(int32(expcalc.ResExpCost(int(b.level), 0)), b.penance.price))
}

// atone 聽到找回經驗要多少錢，回傳要不要付。
func (b *companion) atone(price string, now time.Time) bool {
	p := &b.penance
	p.at = time.Time{}
	cost, err := strconv.Atoi(price)
	if err != nil {
		p.next = now.Add(reclaimRest)
		return false
	}
	p.price = int32(cost)
	if !b.affordsPenance() {
		return false
	}
	fmt.Printf("♥ %s 付 %d 金幣找回經驗\n", b.charName, cost)
	p.absolved, p.price, p.paidAt = true, 0, now
	return true
}

// ---------- 走去找 NPC 問事情 ----------

// petition 走到 npcs 裡最近的一個旁邊，對他做 action，再等他回答；ok 是 false 代表去不了或沒有回答，rest 之後再試。
func (b *companion) petition(p *plea, npcs []int32, action, why string, rest time.Duration, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if !p.at.IsZero() {
		if now.Sub(p.at) < choreWait {
			return nil, thinkEvery, true
		}
		fmt.Printf("⚠ %s %s，沒有回答\n", b.charName, why)
		*p = plea{next: now.Add(rest)}
		return nil, 0, false
	}
	for _, npc := range npcs {
		s, found := b.standNear(npc, now)
		if !found || b.at.distance(b.whereis(s.nameID, s.at)) > dealRange {
			continue
		}
		if id := b.npcNear(s.nameID); id != 0 {
			b.trip, p.at = journey{}, now
			b.later(1500*time.Millisecond, npcAction(id, action))
			return talkTo(id), 2 * time.Second, true
		}
		b.noWay[s.place] = now.Add(noWayFor)
	}
	for b.trip.why != why || !b.trip.sure {
		if b.trip.why != why && !b.plot(npcs, why, now) {
			p.next = now.Add(rest)
			return nil, 0, false
		}
		gate, lost := b.gateway(now)
		if lost { // 換下一個
			b.noWay[b.trip.place], b.trip = now.Add(noWayFor), journey{}
			continue
		}
		if gate == nil {
			break
		}
		if pkt, wait, ok = b.unlatch(gate, now); ok {
			b.trip.by = latest(b.trip.by, now.Add(time.Minute)) // 等開門的時間不算
			return pkt, wait, true
		}
	}
	if pkt, wait, ok = b.travel(now); !ok {
		p.next = now.Add(rest)
	}
	return pkt, wait, ok
}

// plot 安排去 npcs 裡最近的一個旁邊；都去不了時是 false。
func (b *companion) plot(npcs []int32, why string, now time.Time) bool {
	reached := b.explore(farthest, int64(b.count(adenaID))/fareShare, now)
	best, from, least := stand{}, -1, float64(farthest)
	for _, npc := range npcs {
		for _, s := range b.crew.book.helpers[npc] {
			if i, cost := nearest(reached, s.place); i >= 0 && cost < least && now.After(b.noWay[s.place]) {
				best, from, least = s, i, cost
			}
		}
	}
	if from < 0 {
		return false
	}
	b.trip = b.tripFrom(reached, from, least, best.place, dealRange-1, why, now)
	b.trip.who, b.trip.apart = best.nameID, true
	return true
}

// gateway 在要去的地方就在附近時，確認真的走得到：路程是照直線估的，最近的守衛常常站在關著的城門裡面。
// gate 是要先請守門人打開的城門；lost 代表隔著城牆，也沒有人可以開門。
func (b *companion) gateway(now time.Time) (gate *bulwark, lost bool) {
	goal := b.trip.place
	if len(b.trip.legs) > 0 || b.mapID != goal.mapID || b.at.distance(goal.at) > keepStroll {
		return nil, false
	}
	if b.gate != nil {
		if !b.gate.open.Load() { // 正在請人開門
			return b.gate, false
		}
		b.unlatch(b.gate, now) // 打開了
	}
	if _, b.trip.sure = b.trek(goal.at); b.trip.sure {
		return nil, false
	}
	gate, shut := b.latched(goal.at)
	if !shut || b.keep == 0 {
		return nil, true
	}
	return gate, false
}

// dropTrip 取消為了 why 走的路，不去了。
func (b *companion) dropTrip(why string) {
	if b.trip.why == why {
		b.trip = journey{}
	}
}

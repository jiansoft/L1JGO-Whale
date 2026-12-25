package main

import (
	"math"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 主動去找主人：知道他在哪就過去；只知道他在線上時先問他，
// 沒有回答就大家分頭到各個村莊找，一個人找到，其他人都過去。
// ============================================================

const (
	whyLook = "去各個村莊找你"

	askPatience = 20 * time.Second // 問了主人在哪，等多久沒回答就自己找
	askAgain    = 5 * time.Minute
	lookAgain   = 10 * time.Minute // 一個村莊看過之後，多久才會再去看
	lookSpread  = 15               // 在村莊裡找人時，每個停留點至少隔幾格
	toldFor     = 30 * time.Minute // 主人說過自己在哪，多久內有效
)

// reunite 自由活動時主動去主人身邊；ok 是 false 代表不用去，或不知道去哪裡找。
func (b *companion) reunite(now time.Time) (*packet.Writer, time.Duration, bool) {
	if b.crew.book == nil || b.mode != modeFree || b.level < leaveLevel || !b.onOwn() || b.growing() || b.crew.free() {
		return nil, 0, false
	}
	if _, known := b.crew.whereabouts(now); known {
		b.dropPlans()
		b.mode, b.willing = modeFollow, true
		pkt, wait := b.follow(now)
		return pkt, wait, true
	}
	return b.patrol(now)
}

// free 判斷主人是不是說過要大家自由活動。
func (c *crew) free() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dismissed
}

// sought 判斷現在該不該去找：主人在線上，問過他在哪，也等過一陣子了。
func (c *crew) sought(now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.online && !c.askedAt.IsZero() && now.Sub(c.askedAt) > askPatience
}

// patrol 到還沒有人看過的村莊找主人；ok 是 false 代表現在不用找，或每個村莊都看過了。
func (b *companion) patrol(now time.Time) (*packet.Writer, time.Duration, bool) {
	if !b.crew.sought(now) {
		if b.trip.why == whyLook {
			b.trip, b.stops = journey{}, nil
		}
		return nil, 0, false
	}
	if b.trip.why == whyLook {
		if pkt, wait, ok := b.travel(now); ok {
			return pkt, wait, true
		}
	}
	for len(b.stops) > 0 { // 同一個村莊的下一個地方
		next := b.stops[0]
		b.stops = b.stops[1:]
		if trip, ok := b.tripTo(next, 3, whyLook, now); ok {
			b.trip = trip
			return nil, thinkEvery, true
		}
	}
	reached := b.survey(farthest, now)
	for {
		t, ok := b.crew.nextTown(reached, now)
		if !ok {
			return nil, 0, false
		}
		b.stops = t.corners(b.at)
		if trip, found := b.tripTo(b.stops[0], 3, whyLook, now); found {
			b.trip, b.stops = trip, b.stops[1:]
			b.trip.far = true
			if b.crew.claimFor("patrol", 1, now, askAgain) {
				b.say(0, "我們分頭去各個村莊找"+b.crew.cfg.owner)
			}
			return nil, thinkEvery, true
		}
		b.stops = nil
	}
}

// nextTown 認領離自己最近、最近還沒有人去看過的村莊。
func (c *crew) nextTown(reached []arrival, now time.Time) (best town, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	bestCost := math.Inf(1)
	for _, t := range c.book.towns {
		if now.Sub(c.looked[t.Name]) < lookAgain {
			continue
		}
		if i, cost := nearest(reached, t.place()); i >= 0 && cost < bestCost {
			best, bestCost, ok = t, cost, true
		}
	}
	if ok {
		if c.looked == nil {
			c.looked = map[string]time.Time{}
		}
		c.looked[best.Name] = now
	}
	return best, ok
}

// corners 是在村莊裡找人時要停留的幾個地方，走完就看過整個村莊了；從離 from 近的開始。
func (t town) corners(from point) []place {
	var stops []place
	for len(stops) < 4 {
		best, bestGap := point{}, int32(math.MaxInt32)
		for _, p := range t.Back {
			at := point{p[0], p[1]}
			spread := true
			for _, s := range stops {
				spread = spread && s.at.distance(at) >= lookSpread
			}
			if gap := at.distance(from); spread && gap < bestGap {
				best, bestGap = at, gap
			}
		}
		if bestGap == math.MaxInt32 {
			break
		}
		stops, from = append(stops, place{t.MapID, best}), best
	}
	return stops
}

// expect 記下主人說他在哪裡；還沒看到他之前，路上花多久都算數。
func (c *crew) expect(at place, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ownerAt, c.ownerSeen, c.toldAt, c.toldBy = at, now, at, now.Add(toldFor)
}

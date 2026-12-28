package main

import (
	"sync"
	"time"
)

// ============================================================
// 路程平常照直線估計，中間隔著山壁時就會看走眼：銀騎士村到綠洲那邊的巨蟻洞穴直線只有五十格，
// 實際要繞一千多步。所以選好路以後，先確認每一段真的走得到，走不到就換別條，例如請傳送師送過去。
// ============================================================

const (
	trailBlock  = 8                // 幾格見方當成同一個地方，確認過的大家共用
	trailFresh  = 10 * time.Minute // 確認過的結果多久內有效；城門會開關
	trailMost   = 20000            // 最多記幾段
	trailChoice = 8                // 一次最多換幾條路
)

// stretch 是要自己走的一段路：從 place 走到同一張地圖的 to。
type stretch struct {
	place
	to point
}

// verdict 是一段路走不走得到。
type verdict struct {
	open  bool
	until time.Time
}

// trails 記得哪些路走得到，零值就能用。
type trails struct {
	mu    sync.Mutex
	known map[stretch]verdict
}

func (t *trails) recall(s stretch, now time.Time) (open, known bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	v, ok := t.known[s]
	return v.open, ok && now.Before(v.until)
}

func (t *trails) learn(s stretch, open bool, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.known == nil || len(t.known) >= trailMost {
		t.known = map[stretch]verdict{}
	}
	t.known[s] = verdict{open, now.Add(trailFresh)}
}

// walkable 判斷一段路是不是真的走得到 reach 格以內；要繞太遠的也算走不到。
func (b *companion) walkable(s stretch, reach int32, now time.Time) bool {
	if b.crew.maps == nil || b.crew.maps.GetInfo(s.mapID) == nil {
		return true
	}
	block := func(p point) point { return point{p.x / trailBlock, p.y / trailBlock} }
	key := stretch{place{s.mapID, block(s.at)}, block(s.to)}
	if open, known := b.crew.trails.recall(key, now); known {
		return open
	}
	way := b.openingOn(s.mapID, s.to, nil)
	arrives := func(steps []byte) bool { return walked(s.at, steps).distance(s.to) <= reach }
	open := arrives(findPath(s.at, s.to, reach, way, noToll)) ||
		b.crew.borders(s) && arrives(findPathWithin(s.at, s.to, reach, padMax, way, noToll))
	b.crew.trails.learn(key, open, now)
	return open
}

// borders 判斷起點和終點在不在同一塊陸地。洞口那一格常常標成不能走，所以終點看旁邊的格子。
func (c *crew) borders(s stretch) bool {
	if c.lands.joined(c.maps, s.mapID, s.at, s.to) {
		return true
	}
	for h := range byte(8) {
		if side := s.to.step(h); c.maps.IsPassablePoint(s.mapID, side.x, side.y) && c.lands.joined(c.maps, s.mapID, s.at, side) {
			return true
		}
	}
	return false
}

// broken 找出去 to 的路上走不到的那一段：reached 的第 i 個地方是最後一次搭門之後會到的地方。
func (b *companion) broken(reached []arrival, i int, to point, now time.Time) (stretch, bool) {
	reach := int32(dealRange)
	for {
		s := stretch{reached[i].place, to}
		if !b.walkable(s, reach, now) {
			return s, true
		}
		if reached[i].gate < 0 {
			return stretch{}, false
		}
		g := b.crew.book.gates[reached[i].gate]
		i, to, reach = reached[i].prev, g.at, g.within()
	}
}

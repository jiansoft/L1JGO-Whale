package main

import (
	"sync"

	"github.com/l1jgo/server/internal/data"
)

// ============================================================
// 路況：看直線距離挑練功的地方，會挑到牆的另一邊，實際上要繞一大圈，整群人就擠在牆邊；
// 窄橋上兩邊的隊伍對著走，誰也過不去，最後整座橋塞死。
// 所以出發前先確認不用繞遠路，走在窄路上時一律靠右；只有一格寬的地方靠右也沒用，就不去對面練功。
// ============================================================

const (
	roadNear  = 100 // 幾格以內的路記得比較細
	roadFine  = 10  // 附近的起點與終點各切成幾格見方來記
	roadRough = 40  // 遠處的
	roadMore  = 60  // 比直線多走這麼多步以內不算繞路
	roadTimes = 1.6 // 或是直線的幾倍以內

	laneWide = 5   // 幾格寬以內算窄路
	laneCost = 100 // 窄路上沒有靠右時，每偏一格多幾分，相當於多繞十步

	tightCost = 1000 // 寧可多繞一百步，也不走只有一格寬的地方
	tightNear = 8    // 剛出發這幾步不算：可能就站在屋子裡，總要走出門口
)

// toll 是往 heading 走進 at 這一格，除了走一步以外多付的代價。
type toll func(at point, heading byte) int32

func noToll(point, byte) int32 { return 0 }

// ---------- 好不好走 ----------

type roadKey struct {
	mapID    int16
	from, to point
}

// roads 記得哪裡到哪裡好走；零值就能用。
type roads struct{ known sync.Map } // roadKey → bool

// direct 判斷從 from 走到 to 好不好走：不用繞遠路，在大陸上也不用穿過只有一格寬的地方，兩支隊伍在那裡碰到就塞住了。
// 沒有這張地圖的資料時當成好走。
func (c *crew) direct(mapID int16, from, to point) bool {
	if c.maps.GetInfo(mapID) == nil {
		return true
	}
	gap := from.distance(to)
	grid := int32(roadRough)
	if gap <= roadNear {
		grid = roadFine
	}
	cell := func(p point) point { return point{p.x / grid, p.y / grid} }
	key := roadKey{mapID, cell(from), cell(to)}
	if known, ok := c.roads.known.Load(key); ok {
		return known.(bool)
	}
	var portals map[point]bool
	if c.book != nil {
		portals = c.book.portals[mapID]
	}
	tight := func(point, byte) bool { return false }
	if mapID == rally.mapID {
		tight = c.lanes.of(c.maps, mapID).tight
	}
	way := findPath(from, to, 2, func(at point, h byte) bool {
		return !portals[at.step(h)] && c.maps.IsPassableIgnoreOccupant(mapID, at.x, at.y, int(h))
	}, func(at point, h byte) int32 {
		if tight(at, h) {
			return tightCost
		}
		return 0
	})
	most := max(int(float64(gap)*roadTimes), int(gap)+roadMore)
	good, at := len(way) <= most, from
	for i, h := range way {
		at = at.step(h)
		good = good && (i < tightNear || !tight(at, h))
	}
	good = good && at.distance(to) <= 2
	c.roads.known.Store(key, good)
	return good
}

// ---------- 窄路靠右 ----------

// lanes 是用到時才算的各張地圖的窄路；零值就能用。
type lanes struct {
	mu   sync.Mutex
	maps sync.Map // 地圖編號 → *lane
}

// lane 是一張地圖的每一格，往四條軸線的兩邊各還有幾格能走：高四位是 0～3 的方向，低四位是對面。
type lane struct {
	x, y, width, height int32
	room                [4][]byte
}

const wide = 0xff // 這條軸線很寬，不用分邊

// of 是這張地圖的窄路；沒有地圖資料時是 nil。
func (l *lanes) of(maps *data.MapDataTable, mapID int16) *lane {
	if known, ok := l.maps.Load(mapID); ok {
		return known.(*lane)
	}
	info := maps.GetInfo(mapID)
	if info == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if known, ok := l.maps.Load(mapID); ok {
		return known.(*lane)
	}
	known := &lane{x: info.StartX, y: info.StartY, width: info.EndX - info.StartX + 1, height: info.EndY - info.StartY + 1}
	known.measure(func(p point, h byte) bool { return maps.IsPassableIgnoreOccupant(mapID, p.x, p.y, int(h)) })
	l.maps.Store(mapID, known)
	return known
}

// measure 量每一格的兩邊各還有幾格能走。
func (l *lane) measure(open func(from point, heading byte) bool) {
	for axis := range l.room {
		l.room[axis] = make([]byte, l.width*l.height)
	}
	reach := func(p point, h byte, most int) (n int) {
		for n < most && open(p, h) {
			p, n = p.step(h), n+1
		}
		return n
	}
	for i := range l.width * l.height {
		p := point{l.x + i%l.width, l.y + i/l.width}
		for axis := range byte(4) {
			l.room[axis][i] = wide
			one := reach(p, axis, laneWide)
			if other := reach(p, axis+4, laneWide-one); one+other < laneWide {
				l.room[axis][i] = byte(one<<4 | other)
			}
		}
	}
}

// at 是往 heading 走到 p 時，右手邊和左手邊各還有幾格能走；narrow 是 false 代表不是窄路。
func (l *lane) at(p point, heading byte) (right, left int32, narrow bool) {
	x, y := p.x-l.x, p.y-l.y
	if x < 0 || y < 0 || x >= l.width || y >= l.height {
		return 0, 0, false
	}
	toward := (heading + 2) % 8
	room := l.room[toward%4][y*l.width+x]
	if right, left = int32(room>>4), int32(room&0xf); toward >= 4 {
		right, left = left, right
	}
	return right, left, room != wide
}

// tight 判斷往 heading 走到 p 時，是不是只有一格寬。
func (l *lane) tight(p point, heading byte) bool {
	right, left, narrow := l.at(p, heading)
	return narrow && right == 0 && left == 0
}

// sidestep 是在窄路上往 heading 走時被擋住，又沒有靠右，該往哪個方向讓一步；不用讓或右邊也有人時 ok 是 false。
// 超車的人走到對面的車道，碰到迎面來的人時，不讓就會兩個人都等對方先走。
func (b *companion) sidestep(heading byte, taken map[point]bool) (byte, bool) {
	l := b.crew.lanes.of(b.crew.maps, b.mapID)
	if l == nil {
		return 0, false
	}
	if right, _, narrow := l.at(b.at, heading); !narrow || right == 0 {
		return 0, false
	}
	open := b.opening(point{}, taken)
	for _, h := range []byte{(heading + 1) % 8, (heading + 2) % 8} {
		if open(b.at, h) {
			return h, true
		}
	}
	return 0, false
}

// tolls 是趕路時多付的代價：繞開危險的地方，窄路上靠右。
func (b *companion) tolls(threats []point) toll {
	danger := avoiding(threats)
	l := b.crew.lanes.of(b.crew.maps, b.mapID)
	if l == nil {
		return danger
	}
	return func(at point, heading byte) int32 {
		cost := danger(at, heading)
		if right, _, narrow := l.at(at, heading); narrow {
			cost += laneCost * right
		}
		return cost
	}
}

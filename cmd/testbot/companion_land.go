package main

import (
	"slices"
	"sync"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/parallel"
)

// ============================================================
// 陸地：海音水邊這種地方有很多走不過去的小塊陸地。
// 先把每張地圖連在一起的格子編成同一號，出發前就知道走不走得到。
// 只算走過去還走得回來的路：奇岩的賽狗跑道四面是牆，牆角卻有一格斜著走得進去，進去就出不來。
// 隊長困在裡面，隊員又一個個跟進去，最多的時候將近五百人。
// ============================================================

// land 是一張地圖的地形；nil 代表沒有這張地圖的資料，哪裡都不能走。
type land struct {
	x, y, width, height int32
	ways                []byte  // 每一格的第 h 個位元是 1，代表往 h 走得過去，也走得回來
	piece               []int32 // 每一格屬於哪一塊陸地；0 是不能站的格子
}

// index 是 p 在表裡的位置；在地圖外面時是 -1。
func (l *land) index(p point) int32 {
	if l == nil {
		return -1
	}
	x, y := p.x-l.x, p.y-l.y
	if x < 0 || y < 0 || x >= l.width || y >= l.height {
		return -1
	}
	return y*l.width + x
}

// cell 是表裡第 i 個位置的格子。
func (l *land) cell(i int32) point { return point{l.x + i%l.width, l.y + i/l.width} }

// at 是 p 屬於哪一塊陸地；0 是不能站的格子。
func (l *land) at(p point) int32 {
	i := l.index(p)
	if i < 0 {
		return 0
	}
	return l.piece[i]
}

// open 判斷從 p 往 h 走不走得通。
func (l *land) open(p point, h byte) bool {
	i := l.index(p)
	return i >= 0 && l.ways[i]>>h&1 != 0
}

// near 判斷走在第 piece 塊陸地上，到不到得了離 p 不超過 reach 格的地方。洞口那一格常常標成不能站，所以至少看旁邊一格。
func (l *land) near(p point, reach, piece int32) bool {
	reach = max(reach, 1)
	for y := p.y - reach; y <= p.y+reach; y++ {
		for x := p.x - reach; x <= p.x+reach; x++ {
			if l.at(point{x, y}) == piece {
				return true
			}
		}
	}
	return false
}

// shores 是從 p 出發會走在哪一塊陸地；站在洞口上或牆裡時，是旁邊的那幾塊。
func (l *land) shores(p point) []int32 {
	if here := l.at(p); here != 0 {
		return []int32{here}
	}
	var around []int32
	for h := range byte(8) {
		if piece := l.at(p.step(h)); piece != 0 && !slices.Contains(around, piece) {
			around = append(around, piece)
		}
	}
	return around
}

// joins 判斷從 shores 的任何一塊，到不到得了離 to 不超過 reach 格的地方；不知道自己在哪一塊時當成走得到。
func (l *land) joins(shores []int32, to point, reach int32) bool {
	return len(shores) == 0 || slices.ContainsFunc(shores, func(piece int32) bool { return l.near(to, reach, piece) })
}

// survey 量出每一格往哪幾個方向走得通，再把連在一起的格子編成同一號。
// step 回答照地圖資料能不能從 from 往 heading 走一步。
func (l *land) survey(step func(from point, heading byte) bool) {
	size := l.width * l.height
	bare := make([]byte, size) // 還不管走不走得回來
	l.each(func(i int32, p point) {
		for h := range byte(8) {
			if step(p, h) {
				bare[i] |= 1 << h
			}
		}
	})
	enters := func(p point, side byte) bool { // 從 side 那邊的格子走得進 p
		i := l.index(p.step(side))
		return i >= 0 && bare[i]>>((side+4)%8)&1 != 0
	}
	stands := func(p point) bool { return enters(p, 0) || enters(p, 2) || enters(p, 4) || enters(p, 6) }
	l.ways, l.piece = make([]byte, size), make([]int32, size)
	l.each(func(i int32, p point) {
		wall := !stands(p)
		for h := range byte(8) {
			if bare[i]>>h&1 != 0 && (wall || enters(p, h)) { // 從牆裡走出來，不用管回不回得去
				l.ways[i] |= 1 << h
			}
		}
	})
	pieces := int32(0)
	var queue []int32
	for start := range size {
		if l.piece[start] != 0 || !stands(l.cell(start)) {
			continue
		}
		pieces++
		l.piece[start] = pieces
		queue = append(queue[:0], start)
		for len(queue) > 0 {
			i := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			p := l.cell(i)
			for h := range byte(8) {
				if to := l.index(p.step(h)); to >= 0 && l.piece[to] == 0 && l.ways[i]>>h&1 != 0 {
					l.piece[to] = pieces
					queue = append(queue, to)
				}
			}
		}
	}
}

// each 對每一格做一次 work，分給多個核心同時做：大陸有兩百多萬格。
func (l *land) each(work func(i int32, p point)) {
	const rows = 64
	parallel.Do(int(l.height), rows, func(_, _, from, to int) {
		for i := int32(from) * l.width; i < int32(to)*l.width; i++ {
			work(i, l.cell(i))
		}
	})
}

// lands 是用到時才算的各張地圖；零值就能用。
type lands struct {
	mu     sync.Mutex
	maps   sync.Map // 地圖編號 → *land
	closed sync.Map // isle → 是不是走不出去，見 enclosed
}

// of 是這張地圖的地形；沒有地圖資料時是 nil。
func (l *lands) of(maps *data.MapDataTable, mapID int16) *land {
	if known, ok := l.maps.Load(mapID); ok {
		return known.(*land)
	}
	if maps == nil {
		return nil
	}
	info := maps.GetInfo(mapID)
	if info == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if known, ok := l.maps.Load(mapID); ok {
		return known.(*land)
	}
	known := &land{x: info.StartX, y: info.StartY, width: info.EndX - info.StartX + 1, height: info.EndY - info.StartY + 1}
	known.survey(func(p point, h byte) bool { return maps.IsPassableIgnoreOccupant(mapID, p.x, p.y, int(h)) })
	l.maps.Store(mapID, known)
	return known
}

// isle 是某張地圖上的一塊陸地。
type isle struct {
	mapID int16
	piece int32
}

// enclosed 判斷這塊陸地是不是走不出去：到不了有村莊的地方，同一張地圖的別塊卻可以。
// 整張地圖都要用卷軸才離得開的不算，例如隱藏之谷的地監。
func (c *crew) enclosed(at isle) bool {
	if known, ok := c.lands.closed.Load(at); ok {
		return known.(bool)
	}
	var exits []point // 這張地圖上的洞口、傳送師與村莊
	for _, i := range c.book.gatesOn[at.mapID] {
		exits = append(exits, c.book.gates[i].at)
	}
	for _, t := range c.book.towns {
		if p := t.place(); p.mapID == at.mapID {
			exits = append(exits, p.at)
		}
	}
	ground := c.lands.of(c.maps, at.mapID)
	closed := !c.homeward(at) && slices.ContainsFunc(exits, func(p point) bool {
		return slices.ContainsFunc(ground.shores(p), func(piece int32) bool { return c.homeward(isle{at.mapID, piece}) })
	})
	c.lands.closed.Store(at, closed)
	return closed
}

// homeward 判斷從這塊陸地出發，用走的、搭門或請傳送師，到不到得了有村莊的地方。
func (c *crew) homeward(from isle) bool {
	seen, queue := map[isle]bool{from: true}, []isle{from}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		ground := c.lands.of(c.maps, at.mapID)
		if slices.ContainsFunc(c.book.towns, func(t town) bool { p := t.place(); return p.mapID == at.mapID && ground.near(p.at, 0, at.piece) }) {
			return true
		}
		for _, i := range c.book.gatesOn[at.mapID] {
			g := &c.book.gates[i]
			if !ground.near(g.at, g.within(), at.piece) {
				continue
			}
			for _, piece := range c.lands.of(c.maps, g.toMap).shores(g.to) {
				if to := (isle{g.toMap, piece}); !seen[to] {
					seen[to] = true
					queue = append(queue, to)
				}
			}
		}
	}
	return false
}

// joined 判斷從 from 走不走得到 to；沒有這張地圖的資料時當成走得到。
func (l *lands) joined(maps *data.MapDataTable, mapID int16, from, to point) bool {
	known := l.of(maps, mapID)
	here := known.at(from)
	return here == 0 || here == known.at(to) // 自己站的格子不算能走時（例如門口），不要攔
}

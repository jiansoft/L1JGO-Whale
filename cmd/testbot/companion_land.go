package main

import (
	"sync"

	"github.com/l1jgo/server/internal/data"
)

// ============================================================
// 陸地：海音水邊這種地方有很多走不過去的小塊陸地。
// 先把每張地圖連在一起的格子編成同一號，出發前就知道走不走得到。
// ============================================================

// land 是一張地圖上每一格屬於哪一塊陸地；0 是不能走的格子。
type land struct {
	x, y, width, height int32
	piece               []int32
}

func (l *land) at(p point) int32 {
	x, y := p.x-l.x, p.y-l.y
	if x < 0 || y < 0 || x >= l.width || y >= l.height {
		return 0
	}
	return l.piece[y*l.width+x]
}

// lands 是用到時才算的各張地圖；零值就能用。
type lands struct {
	mu   sync.Mutex
	maps map[int16]*land
}

// joined 判斷從 from 走不走得到 to；沒有這張地圖的資料時當成走得到。
func (l *lands) joined(maps *data.MapDataTable, mapID int16, from, to point) bool {
	info := maps.GetInfo(mapID)
	if info == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	known := l.maps[mapID]
	if known == nil {
		known = &land{x: info.StartX, y: info.StartY, width: info.EndX - info.StartX + 1, height: info.EndY - info.StartY + 1}
		known.divide(func(p point, h byte) bool { return maps.IsPassableIgnoreOccupant(mapID, p.x, p.y, int(h)) })
		if l.maps == nil {
			l.maps = map[int16]*land{}
		}
		l.maps[mapID] = known
	}
	a, b := known.at(from), known.at(to)
	return a == 0 || a == b // 自己站的格子不算能走時（例如門口），不要攔
}

// divide 把走得通的格子編成一塊一塊。
func (l *land) divide(open func(from point, heading byte) bool) {
	l.piece = make([]int32, l.width*l.height)
	pieces := int32(0)
	var queue []point
	for i := range l.piece {
		if l.piece[i] != 0 {
			continue
		}
		pieces++
		l.piece[i] = pieces
		queue = append(queue[:0], point{l.x + int32(i)%l.width, l.y + int32(i)/l.width})
		for len(queue) > 0 {
			p := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			for h := range byte(8) {
				to := p.step(h)
				x, y := to.x-l.x, to.y-l.y
				if x < 0 || y < 0 || x >= l.width || y >= l.height || l.piece[y*l.width+x] != 0 || !open(p, h) {
					continue
				}
				l.piece[y*l.width+x] = pieces
				queue = append(queue, to)
			}
		}
	}
}

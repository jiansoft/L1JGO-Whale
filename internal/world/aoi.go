package world

import "slices"

// cellSize 是一格的邊長，和畫面看得到的距離一樣，所以找一個畫面只要看周圍 3×3 格。
const cellSize = 20

// ViewRange 是畫面看得到的距離（取橫向與直向較大的）。
const ViewRange = 20

type cellKey struct {
	mapID int16
	cx    int32
	cy    int32
}

func toCellCoord(v int32) int32 {
	if v < 0 {
		return (v - cellSize + 1) / cellSize
	}
	return v / cellSize
}

func cellAt(x, y int32, mapID int16) cellKey {
	return cellKey{mapID: mapID, cx: toCellCoord(x), cy: toCellCoord(y)}
}

// inView 判斷兩個座標是不是在同一個畫面內。
func inView(x1, y1, x2, y2 int32) bool {
	return chebyshevDistance32(x1, y1, x2, y2) <= ViewRange
}

// AOIGrid 把地圖切成格子，記錄每一格裡有哪些東西，找附近時只要看周圍幾格。
// 只在遊戲迴圈使用，沒有上鎖。
type AOIGrid[T comparable] struct {
	cells map[cellKey][]T // 用連續的清單：找附近時逐一查看，比雜湊表快很多
	home  map[T]cellKey   // 每個東西目前在哪一格
	count map[int16]int   // 每張地圖有幾個，沒有東西的地圖不用找
	near  map[cellKey]int // 周圍 3×3 格共有幾個；大部分怪物附近都沒有人，查一次就知道
}

func NewAOIGrid[T comparable]() *AOIGrid[T] {
	return &AOIGrid[T]{cells: map[cellKey][]T{}, home: map[T]cellKey{}, count: map[int16]int{}, near: map[cellKey]int{}}
}

// CountOnMap 回傳指定地圖上有幾個。
func (g *AOIGrid[T]) CountOnMap(mapID int16) int {
	return g.count[mapID]
}

// Put 把東西放在這個座標；已經在別的格子就搬過來。
func (g *AOIGrid[T]) Put(item T, x, y int32, mapID int16) {
	k := cellAt(x, y, mapID)
	if old, ok := g.home[item]; ok {
		if old == k {
			return
		}
		g.Remove(item)
	}
	g.cells[k] = append(g.cells[k], item)
	g.home[item] = k
	g.count[mapID]++
	g.crowd(k, 1)
}

// crowd 更新周圍 3×3 格的個數。
func (g *AOIGrid[T]) crowd(k cellKey, n int) {
	for cx := k.cx - 1; cx <= k.cx+1; cx++ {
		for cy := k.cy - 1; cy <= k.cy+1; cy++ {
			c := cellKey{mapID: k.mapID, cx: cx, cy: cy}
			if g.near[c] += n; g.near[c] == 0 {
				delete(g.near, c)
			}
		}
	}
}

// Remove 移除東西；不在裡面就不做事。
func (g *AOIGrid[T]) Remove(item T) {
	k, ok := g.home[item]
	if !ok {
		return
	}
	delete(g.home, item)
	if g.count[k.mapID]--; g.count[k.mapID] == 0 {
		delete(g.count, k.mapID)
	}
	g.crowd(k, -1)
	cell := g.cells[k]
	last := len(cell) - 1
	if last == 0 {
		delete(g.cells, k)
		return
	}
	var none T
	cell[slices.Index(cell, item)], cell[last] = cell[last], none
	g.cells[k] = cell[:last]
}

// AppendNear 把 radius 內可能有的東西接在 buf 後面，呼叫端還要自己比對實際距離。
func (g *AOIGrid[T]) AppendNear(buf []T, x, y int32, mapID int16, radius int32) []T {
	if g.count[mapID] == 0 {
		return buf
	}
	if radius = max(radius, 0); radius <= cellSize && g.near[cellAt(x, y, mapID)] == 0 {
		return buf
	}
	from, to := cellAt(x-radius, y-radius, mapID), cellAt(x+radius, y+radius, mapID)
	for cx := from.cx; cx <= to.cx; cx++ {
		for cy := from.cy; cy <= to.cy; cy++ {
			buf = append(buf, g.cells[cellKey{mapID: mapID, cx: cx, cy: cy}]...)
		}
	}
	return buf
}

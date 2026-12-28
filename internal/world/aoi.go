package world

import "slices"

// cellSize 是一格的邊長，和畫面看得到的距離一樣，所以找一個畫面只要看周圍 3×3 格。
const cellSize = 20

// ViewRange 是畫面看得到的距離（取橫向與直向較大的）。
const ViewRange = 20

func toCellCoord(v int32) int32 {
	if v < 0 {
		return (v - cellSize + 1) / cellSize
	}
	return v / cellSize
}

// spot 把地圖與座標（或第幾格）併成一個整數；用整數查表比用結構快很多。座標各留 24 位元。
func spot(mapID int16, x, y int32) uint64 {
	return uint64(uint16(mapID))<<48 | uint64(uint32(x)&0xffffff)<<24 | uint64(uint32(y)&0xffffff)
}

// cellAt 是這個座標在哪一格。
func cellAt(x, y int32, mapID int16) uint64 {
	return spot(mapID, toCellCoord(x), toCellCoord(y))
}

// inView 判斷兩個座標是不是在同一個畫面內。
func inView(x1, y1, x2, y2 int32) bool {
	return chebyshevDistance32(x1, y1, x2, y2) <= ViewRange
}

// onScreen 回報站在 (px, py) 的人，畫面上是不是真的看得到 (x, y)。客戶端的畫面是斜的，要看橫差加直差，
// 只有 inView 的四成大；剛好 19 格時只有畫面的左右兩邊看得到（Java: Point.isInScreen）。
func onScreen(x, y, px, py int32) bool {
	dx, dy := px-x, py-y
	if far := max(dx, -dx) + max(dy, -dy); far != 19 {
		return far < 19
	}
	corner := max(dx+18, -dx-18) + max(dy+18, -dy-18)
	return 19 <= corner && corner <= 52
}

// AOIGrid 把地圖切成格子，記錄每一格裡有哪些東西，找附近時只要看周圍幾格。
// 只在遊戲迴圈使用，沒有上鎖；沒有人在改的時候，可以分給幾個核心一起找。
type AOIGrid[T comparable] struct {
	cells map[uint64]*cell[T] // 放過東西的格子和它們的鄰居，建好就一直留著，最多就是地圖那麼大
	home  map[T]*cell[T]      // 每個東西目前在哪一格
}

// cell 是地圖上的一格。它直接記著周圍的格子，找一個畫面只要查一次表，不用九格各查一次。
type cell[T comparable] struct {
	items  []T
	near   int         // 周圍 3×3 格共有幾個；大部分怪物附近都沒有人，看一眼就知道
	echoes []echo      // 還沒分給大家的動作，只有玩家的格子會用到，見 Echo
	around [9]*cell[T] // 周圍 3×3 格，中間是自己；還沒建立的是 nil，裡面一定沒有東西
}

func NewAOIGrid[T comparable]() *AOIGrid[T] {
	return &AOIGrid[T]{cells: map[uint64]*cell[T]{}, home: map[T]*cell[T]{}}
}

// open 回傳第 (cx, cy) 格；還沒有就建立，並和已經有的鄰居互相記住。
func (g *AOIGrid[T]) open(cx, cy int32, mapID int16) *cell[T] {
	k := spot(mapID, cx, cy)
	if c := g.cells[k]; c != nil {
		return c
	}
	c := &cell[T]{}
	g.cells[k] = c
	for i := range int32(9) {
		if other := g.cells[spot(mapID, cx+i/3-1, cy+i%3-1)]; other != nil {
			c.around[i], other.around[8-i] = other, c
		}
	}
	return c
}

// Put 把東西放在這個座標；已經在別的格子就搬過來。
func (g *AOIGrid[T]) Put(item T, x, y int32, mapID int16) {
	cx, cy := toCellCoord(x), toCellCoord(y)
	c := g.open(cx, cy, mapID)
	if old := g.home[item]; old != nil {
		if old == c {
			return
		}
		g.Remove(item)
	}
	g.home[item] = c
	c.items = append(c.items, item)
	for i := range int32(9) {
		if c.around[i] == nil {
			g.open(cx+i/3-1, cy+i%3-1, mapID)
		}
		c.around[i].near++
	}
}

// Remove 移除東西；不在裡面就不做事。
func (g *AOIGrid[T]) Remove(item T) {
	c := g.home[item]
	if c == nil {
		return
	}
	delete(g.home, item)
	for _, other := range c.around {
		other.near--
	}
	var none T
	last := len(c.items) - 1
	c.items[slices.Index(c.items, item)], c.items[last] = c.items[last], none
	c.items = c.items[:last]
}

// around 回傳這個座標周圍的 3×3 格與裡面共有幾個，畫面內的東西都在裡面。都沒有東西時回傳 nil，其中幾格也可能是 nil。
func (g *AOIGrid[T]) around(x, y int32, mapID int16) (cells []*cell[T], n int) {
	c := g.cells[cellAt(x, y, mapID)]
	if c == nil || c.near == 0 {
		return nil, 0
	}
	return c.around[:], c.near
}

// AppendNear 把 radius 內可能有的東西接在 buf 後面，呼叫端還要自己比對實際距離。
func (g *AOIGrid[T]) AppendNear(buf []T, x, y int32, mapID int16, radius int32) []T {
	if radius == ViewRange {
		cells, _ := g.around(x, y, mapID)
		for _, c := range cells {
			if c != nil {
				buf = append(buf, c.items...)
			}
		}
		return buf
	}
	radius = max(radius, 0)
	for cx := toCellCoord(x - radius); cx <= toCellCoord(x+radius); cx++ {
		for cy := toCellCoord(y - radius); cy <= toCellCoord(y+radius); cy++ {
			if c := g.cells[spot(mapID, cx, cy)]; c != nil {
				buf = append(buf, c.items...)
			}
		}
	}
	return buf
}

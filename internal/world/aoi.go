package world

// AOIGrid implements a cell-based Area of Interest system.
// Cell size is chosen so that a 3x3 neighbourhood of cells fully covers
// the visibility range (Chebyshev distance 20).
// Accessed only from the game loop goroutine — no locks.

const cellSize = 20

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

// AOIGrid tracks which sessions are in which cells.
type AOIGrid struct {
	cells    map[cellKey]map[uint64]struct{} // cellKey → set of sessionIDs
	mapCount map[int16]int                   // mapID → 該地圖上的玩家數（快速跳過無人地圖的 9 格查詢）
}

func NewAOIGrid() *AOIGrid {
	return &AOIGrid{
		cells:    make(map[cellKey]map[uint64]struct{}),
		mapCount: make(map[int16]int),
	}
}

// CountOnMap 回傳指定地圖上目前的玩家數量。
func (g *AOIGrid) CountOnMap(mapID int16) int {
	return g.mapCount[mapID]
}

func (g *AOIGrid) key(x, y int32, mapID int16) cellKey {
	return cellKey{mapID: mapID, cx: toCellCoord(x), cy: toCellCoord(y)}
}

// Add places a session into the grid.
func (g *AOIGrid) Add(sessionID uint64, x, y int32, mapID int16) {
	k := g.key(x, y, mapID)
	cell := g.cells[k]
	if cell == nil {
		cell = make(map[uint64]struct{})
		g.cells[k] = cell
	}
	if _, exists := cell[sessionID]; !exists {
		cell[sessionID] = struct{}{}
		g.mapCount[mapID]++
	}
}

// Remove takes a session out of the grid.
func (g *AOIGrid) Remove(sessionID uint64, x, y int32, mapID int16) {
	k := g.key(x, y, mapID)
	cell := g.cells[k]
	if cell != nil {
		if _, exists := cell[sessionID]; exists {
			delete(cell, sessionID)
			if g.mapCount[mapID] <= 1 {
				delete(g.mapCount, mapID)
			} else {
				g.mapCount[mapID]--
			}
		}
		if len(cell) == 0 {
			delete(g.cells, k)
		}
	}
}

// Move updates a session's cell when its position changes.
func (g *AOIGrid) Move(sessionID uint64, oldX, oldY int32, oldMap int16, newX, newY int32, newMap int16) {
	oldK := g.key(oldX, oldY, oldMap)
	newK := g.key(newX, newY, newMap)
	if oldK == newK {
		return
	}
	g.Remove(sessionID, oldX, oldY, oldMap)
	g.Add(sessionID, newX, newY, newMap)
}

// GetNearby returns all session IDs in a 3x3 neighbourhood of cells
// around the given position. Caller does fine-grained distance filtering.
func (g *AOIGrid) GetNearby(x, y int32, mapID int16) []uint64 {
	if g.mapCount[mapID] == 0 {
		return nil
	}
	cx := toCellCoord(x)
	cy := toCellCoord(y)
	var result []uint64
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			k := cellKey{mapID: mapID, cx: cx + dx, cy: cy + dy}
			for sid := range g.cells[k] {
				result = append(result, sid)
			}
		}
	}
	return result
}

// GetNearbyInto 同 GetNearby，但將結果寫入呼叫方提供的 buffer 以避免分配。
// 遊戲迴圈為單線程，可安全重用 buffer。
func (g *AOIGrid) GetNearbyInto(x, y int32, mapID int16, buf []uint64) []uint64 {
	buf = buf[:0]
	if g.mapCount[mapID] == 0 {
		return buf
	}
	cx := toCellCoord(x)
	cy := toCellCoord(y)
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			k := cellKey{mapID: mapID, cx: cx + dx, cy: cy + dy}
			for sid := range g.cells[k] {
				buf = append(buf, sid)
			}
		}
	}
	return buf
}

// GetNearbyIntoRange returns all session IDs in cells intersecting a tile radius.
// Caller still performs exact distance filtering.
func (g *AOIGrid) GetNearbyIntoRange(x, y int32, mapID int16, radius int32, buf []uint64) []uint64 {
	buf = buf[:0]
	if g.mapCount[mapID] == 0 {
		return buf
	}
	if radius < 0 {
		radius = 0
	}
	minCX := toCellCoord(x - radius)
	maxCX := toCellCoord(x + radius)
	minCY := toCellCoord(y - radius)
	maxCY := toCellCoord(y + radius)
	for cx := minCX; cx <= maxCX; cx++ {
		for cy := minCY; cy <= maxCY; cy++ {
			k := cellKey{mapID: mapID, cx: cx, cy: cy}
			for sid := range g.cells[k] {
				buf = append(buf, sid)
			}
		}
	}
	return buf
}

// NpcAOIGrid tracks which NPCs are in which cells.
// Same logic as AOIGrid but keyed by int32 NPC object IDs instead of uint64 session IDs.
// Separate type to avoid type assertions on the hot path.
type NpcAOIGrid struct {
	cells map[cellKey]map[int32]struct{}
}

func NewNpcAOIGrid() *NpcAOIGrid {
	return &NpcAOIGrid{
		cells: make(map[cellKey]map[int32]struct{}),
	}
}

func (g *NpcAOIGrid) key(x, y int32, mapID int16) cellKey {
	return cellKey{mapID: mapID, cx: toCellCoord(x), cy: toCellCoord(y)}
}

// Add places an NPC into the grid.
func (g *NpcAOIGrid) Add(npcID int32, x, y int32, mapID int16) {
	k := g.key(x, y, mapID)
	cell := g.cells[k]
	if cell == nil {
		cell = make(map[int32]struct{})
		g.cells[k] = cell
	}
	cell[npcID] = struct{}{}
}

// Remove takes an NPC out of the grid.
func (g *NpcAOIGrid) Remove(npcID int32, x, y int32, mapID int16) {
	k := g.key(x, y, mapID)
	cell := g.cells[k]
	if cell != nil {
		delete(cell, npcID)
		if len(cell) == 0 {
			delete(g.cells, k)
		}
	}
}

// Move updates an NPC's cell when its position changes.
func (g *NpcAOIGrid) Move(npcID int32, oldX, oldY int32, oldMap int16, newX, newY int32, newMap int16) {
	oldK := g.key(oldX, oldY, oldMap)
	newK := g.key(newX, newY, newMap)
	if oldK == newK {
		return
	}
	g.Remove(npcID, oldX, oldY, oldMap)
	g.Add(npcID, newX, newY, newMap)
}

// GetNearby returns all NPC IDs in a 3x3 neighbourhood of cells.
func (g *NpcAOIGrid) GetNearby(x, y int32, mapID int16) []int32 {
	cx := toCellCoord(x)
	cy := toCellCoord(y)
	var result []int32
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			k := cellKey{mapID: mapID, cx: cx + dx, cy: cy + dy}
			for nid := range g.cells[k] {
				result = append(result, nid)
			}
		}
	}
	return result
}

// GetNearbyInto 同 GetNearby，但將結果寫入呼叫方提供的 buffer 以避免分配。
func (g *NpcAOIGrid) GetNearbyInto(x, y int32, mapID int16, buf []int32) []int32 {
	buf = buf[:0]
	cx := toCellCoord(x)
	cy := toCellCoord(y)
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			k := cellKey{mapID: mapID, cx: cx + dx, cy: cy + dy}
			for nid := range g.cells[k] {
				buf = append(buf, nid)
			}
		}
	}
	return buf
}

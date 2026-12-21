package world

// --- NPC methods ---

// AddNpc registers an NPC in the world.
func (s *State) AddNpc(npc *NpcInfo) {
	s.npcs[npc.ID] = npc
	s.npcList = append(s.npcList, npc)
	s.npcAoi.Add(npc.ID, npc.X, npc.Y, npc.MapID)
	s.entity.Occupy(npc.MapID, npc.X, npc.Y, npc.ID)
}

// GetNpc returns an NPC by its object ID.
func (s *State) GetNpc(id int32) *NpcInfo {
	return s.npcs[id]
}

// GetNearbyNpcs returns all alive NPCs visible from the given position (Chebyshev <= 20).
// Uses NPC AOI grid for O(cells) lookup instead of O(N) full scan.
func (s *State) GetNearbyNpcs(x, y int32, mapID int16) []*NpcInfo {
	s.npcAoiBuf = s.npcAoi.GetNearbyInto(x, y, mapID, s.npcAoiBuf)
	nearbyIDs := s.npcAoiBuf
	result := make([]*NpcInfo, 0, len(nearbyIDs))
	for _, nid := range nearbyIDs {
		npc := s.npcs[nid]
		if npc == nil || npc.Dead {
			continue
		}
		dx := npc.X - x
		dy := npc.Y - y
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		dist := dx
		if dy > dist {
			dist = dy
		}
		if dist <= 20 {
			result = append(result, npc)
		}
	}
	return result
}

// GetNearbyNpcsInShow 同 GetNearbyNpcs，但額外用 ShowID 過濾。
// 用於副本系統（MISS-P0-003）：相同 ShowID 才互相可見。
// viewerShowID=0 代表主世界視角，只看得到 ShowID=0 的 NPC；副本內視角同理只看自己副本的 NPC。
func (s *State) GetNearbyNpcsInShow(x, y int32, mapID int16, viewerShowID int32) []*NpcInfo {
	s.npcAoiBuf = s.npcAoi.GetNearbyInto(x, y, mapID, s.npcAoiBuf)
	nearbyIDs := s.npcAoiBuf
	result := make([]*NpcInfo, 0, len(nearbyIDs))
	for _, nid := range nearbyIDs {
		npc := s.npcs[nid]
		if npc == nil || npc.Dead {
			continue
		}
		if npc.ShowID != viewerShowID {
			continue
		}
		dx := npc.X - x
		dy := npc.Y - y
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		dist := dx
		if dy > dist {
			dist = dy
		}
		if dist <= 20 {
			result = append(result, npc)
		}
	}
	return result
}

// GetNpcsAlongLine 回傳從 (x1,y1) 到 (x2,y2) 直線上的所有存活 NPC（Bresenham 演算法）。
// 用於極光雷電（skill 17）的直線目標判定（Java: getVisibleLineObjects）。
func (s *State) GetNpcsAlongLine(x1, y1, x2, y2 int32, mapID int16) []*NpcInfo {
	// 收集直線經過的所有格子座標
	tiles := bresenhamLine(x1, y1, x2, y2)

	// 取附近所有 NPC 建立座標索引
	s.npcAoiBuf = s.npcAoi.GetNearbyInto(x1, y1, mapID, s.npcAoiBuf)
	nearbyIDs := s.npcAoiBuf

	var result []*NpcInfo
	for _, nid := range nearbyIDs {
		npc := s.npcs[nid]
		if npc == nil || npc.Dead || npc.MapID != mapID {
			continue
		}
		for _, t := range tiles {
			if npc.X == t[0] && npc.Y == t[1] {
				result = append(result, npc)
				break
			}
		}
	}
	return result
}

// bresenhamLine 回傳從 (x1,y1) 到 (x2,y2) 的 Bresenham 直線格子座標。
func bresenhamLine(x1, y1, x2, y2 int32) [][2]int32 {
	dx := x2 - x1
	dy := y2 - y1
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}

	sx := int32(1)
	if x1 > x2 {
		sx = -1
	}
	sy := int32(1)
	if y1 > y2 {
		sy = -1
	}

	var tiles [][2]int32
	if dx >= dy {
		err := dx / 2
		y := y1
		for x := x1; x != x2+sx; x += sx {
			tiles = append(tiles, [2]int32{x, y})
			err -= dy
			if err < 0 {
				y += sy
				err += dx
			}
		}
	} else {
		err := dy / 2
		x := x1
		for y := y1; y != y2+sy; y += sy {
			tiles = append(tiles, [2]int32{x, y})
			err -= dx
			if err < 0 {
				x += sx
				err += dy
			}
		}
	}
	return tiles
}

// GetNearbyNpcsForVis 回傳附近可見 NPC（含屍體）供 VisibilitySystem 使用。
// 活著的 NPC + 死亡但 DeleteTimer > 0 的 NPC（屍體仍需顯示在客戶端）。
func (s *State) GetNearbyNpcsForVis(x, y int32, mapID int16) []*NpcInfo {
	s.npcAoiBuf = s.npcAoi.GetNearbyInto(x, y, mapID, s.npcAoiBuf)
	nearbyIDs := s.npcAoiBuf
	result := make([]*NpcInfo, 0, len(nearbyIDs))
	for _, nid := range nearbyIDs {
		npc := s.npcs[nid]
		if npc == nil {
			continue
		}
		// 跳過已完成刪除階段的死亡 NPC（DeleteTimer 已歸零）
		if npc.Dead && npc.DeleteTimer <= 0 {
			continue
		}
		dx := npc.X - x
		dy := npc.Y - y
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		dist := dx
		if dy > dist {
			dist = dy
		}
		if dist <= 20 {
			result = append(result, npc)
		}
	}
	return result
}

func (s *State) GetNearbyNpcsForVisInShow(x, y int32, mapID int16, showID int32) []*NpcInfo {
	s.npcAoiBuf = s.npcAoi.GetNearbyInto(x, y, mapID, s.npcAoiBuf)
	nearbyIDs := s.npcAoiBuf
	result := make([]*NpcInfo, 0, len(nearbyIDs))
	for _, nid := range nearbyIDs {
		npc := s.npcs[nid]
		if npc == nil || npc.ShowID != showID {
			continue
		}
		// 跳過已完成刪除階段的死亡 NPC（DeleteTimer 已歸零）
		if npc.Dead && npc.DeleteTimer <= 0 {
			continue
		}
		dx := npc.X - x
		dy := npc.Y - y
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		dist := dx
		if dy > dist {
			dist = dy
		}
		if dist <= 20 {
			result = append(result, npc)
		}
	}
	return result
}

// UpdateNpcPosition moves an NPC and updates NPC AOI grid + entity grid.
// All NPC position changes MUST go through this method to keep indices consistent.
func (s *State) UpdateNpcPosition(npcID int32, newX, newY int32, heading int16) {
	npc := s.npcs[npcID]
	if npc == nil {
		return
	}
	oldX, oldY := npc.X, npc.Y
	npc.X = newX
	npc.Y = newY
	npc.Heading = heading
	s.npcAoi.Move(npcID, oldX, oldY, npc.MapID, newX, newY, npc.MapID)
	s.entity.Move(npc.MapID, oldX, oldY, newX, newY, npcID)
}

// RemoveNpc permanently removes an NPC from the world (used for taming, conversion).
// Unlike NpcDied, this also deletes the NPC from the internal maps.
func (s *State) RemoveNpc(npcID int32) *NpcInfo {
	npc, ok := s.npcs[npcID]
	if !ok {
		return nil
	}
	if !npc.Dead {
		s.npcAoi.Remove(npc.ID, npc.X, npc.Y, npc.MapID)
		s.entity.Vacate(npc.MapID, npc.X, npc.Y, npc.ID)
	}
	delete(s.npcs, npcID)
	// Remove from npcList (swap-delete for O(1))
	for i, n := range s.npcList {
		if n.ID == npcID {
			s.npcList[i] = s.npcList[len(s.npcList)-1]
			s.npcList = s.npcList[:len(s.npcList)-1]
			break
		}
	}
	return npc
}

// NpcDied 處理 NPC 死亡：釋放格子碰撞但保留 AOI（屍體需持續可見）。
// AOI 移除由 NpcCorpseCleanup 在 DeleteTimer 歸零後處理。
func (s *State) NpcDied(npc *NpcInfo) {
	s.entity.Vacate(npc.MapID, npc.X, npc.Y, npc.ID)
}

// NpcCorpseCleanup 從 NPC AOI 網格移除死亡 NPC（屍體消失階段）。
// 由 NpcRespawnSystem 在 DeleteTimer 歸零後呼叫。
func (s *State) NpcCorpseCleanup(npc *NpcInfo) {
	s.npcAoi.Remove(npc.ID, npc.X, npc.Y, npc.MapID)
}

// NpcRespawn re-adds a respawned NPC to the NPC AOI grid and entity grid.
// Call this after resetting the NPC's position and clearing Dead flag.
func (s *State) NpcRespawn(npc *NpcInfo) {
	s.npcAoi.Add(npc.ID, npc.X, npc.Y, npc.MapID)
	s.entity.Occupy(npc.MapID, npc.X, npc.Y, npc.ID)
}

// NpcList returns the full NPC list for tick iteration (spawn/respawn system).
func (s *State) NpcList() []*NpcInfo {
	return s.npcList
}

// NpcCount returns total NPC count.
func (s *State) NpcCount() int {
	return len(s.npcs)
}

// GetNearbyPlayersAt returns all players near a position (for NPC broadcasting).
func (s *State) GetNearbyPlayersAt(x, y int32, mapID int16) []*PlayerInfo {
	return s.GetNearbyPlayers(x, y, mapID, 0) // 0 = no exclude
}

// IsPlayerAt returns true if any alive player occupies the exact tile (excluding excludeSession).
func (s *State) IsPlayerAt(x, y int32, mapID int16, excludeSession uint64) bool {
	s.aoiBuf = s.aoi.GetNearbyInto(x, y, mapID, s.aoiBuf)
	nearbyIDs := s.aoiBuf
	for _, sid := range nearbyIDs {
		if sid == excludeSession {
			continue
		}
		p := s.bySession[sid]
		if p != nil && p.X == x && p.Y == y && p.MapID == mapID && !p.Dead {
			return true
		}
	}
	return false
}

// IsNpcAt returns true if any alive NPC occupies the exact tile.
// Uses NPC AOI grid for O(cells) lookup instead of O(N) full scan.
func (s *State) IsNpcAt(x, y int32, mapID int16) bool {
	s.npcAoiBuf = s.npcAoi.GetNearbyInto(x, y, mapID, s.npcAoiBuf)
	nearbyIDs := s.npcAoiBuf
	for _, nid := range nearbyIDs {
		npc := s.npcs[nid]
		if npc != nil && npc.X == x && npc.Y == y && !npc.Dead {
			return true
		}
	}
	return false
}

// IsOccupied returns true if any alive entity (player or NPC) occupies the tile,
// excluding the given entity ID. O(1) lookup via EntityGrid.
func (s *State) IsOccupied(x, y int32, mapID int16, excludeID int32) bool {
	return s.entity.IsOccupied(mapID, x, y, excludeID)
}

// OccupantAt returns the first occupant entity ID at the tile, or 0 if empty.
func (s *State) OccupantAt(x, y int32, mapID int16) int32 {
	return s.entity.OccupantAt(mapID, x, y)
}

// VacateEntity removes an entity from the entity grid (for death, disconnect, etc.)
func (s *State) VacateEntity(mapID int16, x, y int32, entityID int32) {
	s.entity.Vacate(mapID, x, y, entityID)
}

// OccupyEntity adds an entity to the entity grid (for respawn, login, etc.)
func (s *State) OccupyEntity(mapID int16, x, y int32, entityID int32) {
	s.entity.Occupy(mapID, x, y, entityID)
}

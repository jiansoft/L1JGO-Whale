package main

import (
	"context"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

func loadAlliances(ctx context.Context, mgr *handler.AllianceManager, repo *persist.AllianceRepo) (int, error) {
	rows, err := repo.LoadAll(ctx)
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		mgr.AddAlliance(&handler.AllianceInfo{
			OrderID: r.OrderID,
			ClanIDs: r.ClanIDs,
		})
	}
	return len(rows), nil
}

func loadClans(ctx context.Context, ws *world.State, clanRepo *persist.ClanRepo) (int, error) {
	clans, members, err := clanRepo.LoadAll(ctx)
	if err != nil {
		return 0, err
	}

	// Build clan map
	clanMap := make(map[int32]*world.ClanInfo, len(clans))
	for _, c := range clans {
		clanMap[c.ClanID] = &world.ClanInfo{
			ClanID:       c.ClanID,
			ClanName:     c.ClanName,
			LeaderID:     c.LeaderID,
			LeaderName:   c.LeaderName,
			FoundDate:    c.FoundDate,
			HasCastle:    c.HasCastle,
			HasHouse:     c.HasHouse,
			Announcement: c.Announcement,
			EmblemID:     c.EmblemID,
			EmblemStatus: c.EmblemStatus,
			Members:      make(map[int32]*world.ClanMember),
		}
	}

	// Assign members
	for _, m := range members {
		clan, ok := clanMap[m.ClanID]
		if !ok {
			continue
		}
		clan.Members[m.CharID] = &world.ClanMember{
			CharID:   m.CharID,
			CharName: m.CharName,
			Rank:     m.Rank,
			Notes:    m.Notes,
		}
	}

	// Register all clans
	for _, clan := range clanMap {
		ws.Clans.AddClan(clan)
	}

	return len(clans), nil
}

// loadInnRooms 載入旅館房間資料。若 NPC 沒有房間記錄，自動建立 16 間。
// Java: InnTable — 啟動時從 房間資料數據 載入。
func loadInnRooms(ctx context.Context, innRepo *persist.InnRepo) (map[int32]map[int32]*persist.InnRoom, error) {
	// 9 個旅館 NPC
	innNpcIDs := []int32{70012, 70019, 70031, 70065, 70070, 70075, 70084, 70054, 70096}

	// 確保所有旅館 NPC 都有 16 間房間記錄
	for _, npcID := range innNpcIDs {
		if err := innRepo.EnsureRooms(ctx, npcID); err != nil {
			return nil, err
		}
	}

	// 載入所有房間
	rooms, err := innRepo.LoadAll(ctx)
	if err != nil {
		return nil, err
	}

	// 建立 npcID → roomNumber → room 對照表
	result := make(map[int32]map[int32]*persist.InnRoom)
	for _, room := range rooms {
		if result[room.NpcID] == nil {
			result[room.NpcID] = make(map[int32]*persist.InnRoom)
		}
		result[room.NpcID][room.RoomNumber] = room
	}
	return result, nil
}

// createNpcFromTemplate 從模板建立會在 respawnDelay 秒後重生的 NPC。
func createNpcFromTemplate(tmpl *data.NpcTemplate, x, y int32, mapID, heading int16, respawnDelay int, sprTable *data.SprTable) *world.NpcInfo {
	npc := world.NewNpc(tmpl, x, y, mapID, heading, sprTable)
	npc.RespawnDelay = respawnDelay
	return npc
}

// spawnDoors creates door instances from door spawn data and adds them to world state.
func spawnDoors(ws *world.State, doorTable *data.DoorTable) int {
	total := 0
	for _, spawn := range doorTable.Spawns() {
		gfx := doorTable.GetGfx(spawn.GfxID)
		if gfx == nil {
			continue
		}

		// Calculate absolute edge locations from base position + offset
		var baseLoc int32
		if gfx.Direction == 0 {
			baseLoc = spawn.X
		} else {
			baseLoc = spawn.Y
		}

		door := &world.DoorInfo{
			ID:        world.NextDoorID(),
			DoorID:    spawn.ID,
			GfxID:     spawn.GfxID,
			X:         spawn.X,
			Y:         spawn.Y,
			MapID:     spawn.MapID,
			MaxHP:     spawn.HP,
			HP:        spawn.HP,
			KeeperID:  spawn.Keeper,
			Direction: gfx.Direction,
			LeftEdge:  baseLoc + int32(gfx.LeftEdgeOffset),
			RightEdge: baseLoc + int32(gfx.RightEdgeOffset),
		}

		if spawn.IsOpening {
			door.OpenStatus = world.DoorActionOpen
		} else {
			door.OpenStatus = world.DoorActionClose
		}

		ws.AddDoor(door)
		total++
	}
	return total
}

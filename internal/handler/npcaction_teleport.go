package handler

import (
	"fmt"
	"strings"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// handleTeleportURLGeneric shows the NPC's teleport page with data values (prices).
// Handles teleportURL, teleportURLA, teleportURLB, etc.
func handleTeleportURLGeneric(sess *net.Session, npcID, objID int32, action string, deps *Deps) {
	// Look up HTML data (contains htmlID + data values for price display)
	htmlData := deps.TeleportHtml.Get(npcID, action)
	if htmlData != nil {
		sendHypertextWithData(sess, objID, htmlData.HtmlID, htmlData.Data)
		return
	}

	// Fallback: try NpcAction table for teleport_url / teleport_urla
	npcAction := deps.NpcActions.Get(npcID)
	if npcAction == nil {
		return
	}
	lowerAction := strings.ToLower(action)
	switch lowerAction {
	case "teleporturl":
		if npcAction.TeleportURL != "" {
			sendHypertext(sess, objID, npcAction.TeleportURL)
		}
	case "teleporturla":
		if npcAction.TeleportURLA != "" {
			sendHypertext(sess, objID, npcAction.TeleportURLA)
		}
	}
}

// sendHypertext sends S_HYPERTEXT (opcode 39) to show an HTML dialog (no data values).
func sendHypertext(sess *net.Session, objID int32, htmlID string) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_HYPERTEXT)
	w.WriteD(objID)
	w.WriteS(htmlID)
	w.WriteH(0x00)
	w.WriteH(0)
	sess.Send(w.Bytes())
}

// SendHypertext 開啟 HTML 對話框。Exported for system package usage.
func SendHypertext(sess *net.Session, objID int32, htmlID string) {
	sendHypertext(sess, objID, htmlID)
}

// sendHypertextWithData sends S_HYPERTEXT with data values injected into the HTML template.
// Data values replace %0, %1, %2... placeholders in the client's built-in HTML.
func sendHypertextWithData(sess *net.Session, objID int32, htmlID string, data []string) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_HYPERTEXT)
	w.WriteD(objID)
	w.WriteS(htmlID)
	if len(data) > 0 {
		w.WriteH(0x01) // has data flag
		w.WriteH(uint16(len(data)))
		for _, val := range data {
			w.WriteS(val)
		}
	} else {
		w.WriteH(0x00)
		w.WriteH(0)
	}
	sess.Send(w.Bytes())
}

// SendHypertextWithData 匯出 sendHypertextWithData — 供 system 套件傳送帶資料的 HTML。
func SendHypertextWithData(sess *net.Session, objID int32, htmlID string, data []string) {
	sendHypertextWithData(sess, objID, htmlID, data)
}

// sendNoSell sends S_HYPERTEXT with "nosell" HTML to indicate NPC doesn't trade.
func sendNoSell(sess *net.Session, objID int32) {
	sendHypertext(sess, objID, "nosell")
}

// handleTeleport processes a "teleport xxx" action from the NPC dialog.
// Looks up the destination, checks adena cost, and teleports the player.
func handleTeleport(sess *net.Session, player *world.PlayerInfo, npcID int32, action string, deps *Deps) {
	dest := deps.Teleports.Get(npcID, action)
	if dest == nil {
		deps.Log.Debug("teleport destination not found",
			zap.String("action", action),
			zap.Int32("npc_id", npcID),
		)
		return
	}

	// 委派給 NpcServiceSystem 處理扣費 + 傳送
	if deps.NpcSvc != nil {
		deps.NpcSvc.NpcTeleportWithCost(sess, player, dest, 0)
	}

	deps.Log.Debug(fmt.Sprintf("玩家傳送  角色=%s  動作=%s  x=%d  y=%d  地圖=%d  花費=%d", player.Name, action, dest.X, dest.Y, dest.MapID, dest.Price))
}

// teleportPlayer moves a player to a new location with full AOI updates.
// Used by NPC teleport, death restart, GM commands, etc.
//
// Packet sequence matches Java Teleportation.actionTeleportation() exactly:
//  1. Remove from old location (broadcast S_REMOVE_OBJECT to old nearby)
//  2. Update world position
//  3. S_MapID — client loads new map
//  4. Broadcast S_OtherCharPacks to new nearby (they see us arrive)
//  5. S_OwnCharPack — self character at new position (live player data)
//  6. updateObject equivalent — send nearby players, NPCs, ground items to self
//  7. S_CharVisualUpdate — weapon/poly visual fix (LAST per Java)
//
// TeleportPlayer 處理完整傳送流程。Exported for system package usage.
// MapTakesPets 回報能不能帶寵物與召喚獸進入地圖（Java: L1Map.isTakePets），查不到資料時可以。
func MapTakesPets(mapID int16, deps *Deps) bool {
	if deps.MapData == nil {
		return true
	}
	m := deps.MapData.GetInfo(mapID)
	return m == nil || m.TakePets
}

func TeleportPlayer(sess *net.Session, player *world.PlayerInfo, x, y int32, mapID, heading int16, deps *Deps) {
	teleportPlayer(sess, player, x, y, mapID, heading, deps)
}

func teleportPlayer(sess *net.Session, player *world.PlayerInfo, x, y int32, mapID, heading int16, deps *Deps) {
	teleportInto(sess, player, x, y, mapID, heading, SceneOn(player, mapID, deps), deps)
}

// teleportInto 傳送玩家並把他放進 showID 指定的副本或旅館房間。
func teleportInto(sess *net.Session, player *world.PlayerInfo, x, y int32, mapID, heading int16, showID int32, deps *Deps) {
	// 傳送時釋放血盟倉庫鎖定（Java: Teleportation.java 行 122-123）
	if player.ClanID != 0 {
		if clan := deps.World.Clans.GetClan(player.ClanID); clan != nil {
			if clan.WarehouseUsingCharID == player.CharID {
				clan.WarehouseUsingCharID = 0
			}
		}
	}

	// Reset move speed timer (teleport resets speed validation)
	player.LastMoveTime = 0

	// Clear old tile (for NPC pathfinding)
	if deps.MapData != nil {
		deps.MapData.SetImpassable(player.MapID, player.X, player.Y, false)
	}

	// ── 收集玩家擁有的同伴（傳送前）──
	ownedPets := deps.World.GetPetsByOwner(player.CharID)
	ownedSummons := deps.World.GetSummonsByOwner(player.CharID)
	if !MapTakesPets(mapID, deps) {
		ownedPets, ownedSummons = nil, nil // 留在原地等主人回來
	}
	ownedDolls := deps.World.GetDollsByOwner(player.CharID)
	ownedFollower := deps.World.GetFollowerByOwner(player.CharID)
	ownedHierarch := deps.World.GetHierarchByOwner(player.CharID)

	// 從舊位置附近玩家視野中移除同伴（Java: Teleportation.java removeKnownObject）
	for _, pet := range ownedPets {
		if pet.Dead {
			continue
		}
		oldViewers := deps.World.GetNearbyPlayersInShow(pet.X, pet.Y, pet.MapID, 0, pet.ShowID)
		removeData := BuildRemoveObject(pet.ID)
		for _, v := range oldViewers {
			if v.CharID != player.CharID {
				v.Session.Send(removeData)
			}
		}
	}
	for _, sum := range ownedSummons {
		if sum.Dead {
			continue
		}
		oldViewers := deps.World.GetNearbyPlayersInShow(sum.X, sum.Y, sum.MapID, 0, sum.ShowID)
		removeData := BuildRemoveObject(sum.ID)
		for _, v := range oldViewers {
			if v.CharID != player.CharID {
				v.Session.Send(removeData)
			}
		}
	}
	for _, doll := range ownedDolls {
		oldViewers := deps.World.GetNearbyPlayersInShow(doll.X, doll.Y, doll.MapID, 0, doll.ShowID)
		removeData := BuildRemoveObject(doll.ID)
		for _, v := range oldViewers {
			if v.CharID != player.CharID {
				v.Session.Send(removeData)
			}
		}
	}
	if ownedFollower != nil && !ownedFollower.Dead {
		oldViewers := deps.World.GetNearbyPlayersInShow(ownedFollower.X, ownedFollower.Y, ownedFollower.MapID, 0, ownedFollower.ShowID)
		removeData := BuildRemoveObject(ownedFollower.ID)
		for _, v := range oldViewers {
			if v.CharID != player.CharID {
				v.Session.Send(removeData)
			}
		}
	}
	if ownedHierarch != nil {
		oldViewers := deps.World.GetNearbyPlayersInShow(ownedHierarch.X, ownedHierarch.Y, ownedHierarch.MapID, 0, ownedHierarch.ShowID)
		removeData := BuildRemoveObject(ownedHierarch.ID)
		for _, v := range oldViewers {
			if v.CharID != player.CharID {
				v.Session.Send(removeData)
			}
		}
	}

	// 1. 舊位置附近玩家：移除我 + 解鎖我的格子
	oldNearby := deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, sess.ID, player.ShowID)
	for _, other := range oldNearby {
		SendRemoveObject(other.Session, player.CharID)
	}

	// 2. 更新世界狀態位置（Java: moveVisibleObject + setLocation）
	player.ShowID = showID
	deps.World.UpdatePosition(sess.ID, x, y, mapID, heading)

	// 標記新格子不可通行（NPC 尋路用）
	if deps.MapData != nil {
		deps.MapData.SetImpassable(mapID, x, y, true)
	}

	// ── 傳送同伴到新位置（Java: Teleportation.java 寵物跟隨移動）──
	// 方向偏移：將同伴分散在玩家周圍（避免疊在同一格）
	offsets := [4][2]int32{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	oi := 0
	for _, pet := range ownedPets {
		if pet.Dead {
			continue
		}
		ox, oy := offsets[oi%4][0], offsets[oi%4][1]
		oi++
		pet.ShowID = showID
		deps.World.TeleportPet(pet.ID, x+ox, y+oy, mapID, heading)
	}
	for _, sum := range ownedSummons {
		if sum.Dead {
			continue
		}
		ox, oy := offsets[oi%4][0], offsets[oi%4][1]
		oi++
		sum.ShowID = showID
		deps.World.TeleportSummon(sum.ID, x+ox, y+oy, mapID, heading)
	}
	for _, doll := range ownedDolls {
		ox, oy := offsets[oi%4][0], offsets[oi%4][1]
		oi++
		doll.ShowID = showID
		deps.World.TeleportDoll(doll.ID, x+ox, y+oy, mapID, heading)
	}
	if ownedFollower != nil && !ownedFollower.Dead {
		ox, oy := offsets[oi%4][0], offsets[oi%4][1]
		ownedFollower.ShowID = showID
		deps.World.TeleportFollower(ownedFollower.ID, x+ox, y+oy, mapID, heading)
	}
	if ownedHierarch != nil {
		ox, oy := offsets[oi%4][0], offsets[oi%4][1]
		ownedHierarch.ShowID = showID
		deps.World.TeleportHierarch(ownedHierarch.ID, x+ox, y+oy, mapID, heading)
	}

	// 3. S_MapID（即使同地圖也要發——客戶端傳送需要；依目標地圖 underwater 設定送水的旗標）
	sendMapIDForPlayer(sess, player, int16(mapID), deps)

	// 重置 Known 集合（傳送 = 完全切換場景）
	if player.Known == nil {
		player.Known = world.NewKnownEntities()
	} else {
		player.Known.Reset()
	}

	// 4. 目的地附近玩家：顯示我 + 封鎖我的格子 + 填入 Known
	newNearby := deps.World.GetNearbyPlayersInShow(x, y, mapID, sess.ID, player.ShowID)
	for _, other := range newNearby {
		if other.CanSee(player) {
			ShowPlayer(other, player, deps.World)
		}
	}

	// 5. S_OwnCharPack
	sendOwnCharPackPlayer(sess, player)

	// 6. 發送附近實體給自己 + 封鎖格子 + 填入 Known
	for _, other := range newNearby {
		if player.CanSee(other) {
			ShowPlayer(player, other, deps.World)
			player.Known.Players[other.CharID] = world.KnownPos{X: other.X, Y: other.Y}
		}
	}

	nearbyNpcs := deps.World.GetNearbyNpcsInShow(x, y, mapID, player.ShowID)
	for _, npc := range nearbyNpcs {
		SendNpcPack(sess, npc)
		player.Known.Npcs[npc.ID] = world.KnownPos{X: npc.X, Y: npc.Y}
	}

	nearbyGnd := deps.World.GetNearbyGroundItemsInShow(x, y, mapID, player.ShowID)
	for _, g := range nearbyGnd {
		SendDropItem(sess, g)
		player.Known.GroundItems[g.ID] = world.KnownPos{X: g.X, Y: g.Y}
	}

	nearbyDoors := deps.World.GetNearbyDoors(x, y, mapID)
	for _, d := range nearbyDoors {
		SendDoorPerceive(sess, d)
		player.Known.Doors[d.ID] = world.KnownPos{X: d.X, Y: d.Y}
	}

	// 發送同伴 + 附近其他人的同伴（同伴已傳送到新位置，GetNearby* 會包含它們）
	nearbySum := deps.World.GetNearbySummonsInShow(x, y, mapID, player.ShowID)
	for _, sum := range nearbySum {
		isOwner := sum.OwnerCharID == player.CharID
		masterName := ""
		if m := deps.World.GetByCharID(sum.OwnerCharID); m != nil {
			masterName = m.Name
		}
		SendSummonPack(sess, sum, isOwner, masterName)
		player.Known.Summons[sum.ID] = world.KnownPos{X: sum.X, Y: sum.Y}
		// 也發送給新位置附近的其他玩家（讓他們看到傳送過來的召喚獸）
		if isOwner {
			for _, other := range newNearby {
				SendSummonPack(other.Session, sum, false, player.Name)
			}
		}
	}
	nearbyDolls := deps.World.GetNearbyDollsInShow(x, y, mapID, player.ShowID)
	for _, doll := range nearbyDolls {
		masterName := ""
		if m := deps.World.GetByCharID(doll.OwnerCharID); m != nil {
			masterName = m.Name
		}
		SendDollPack(sess, doll, masterName)
		player.Known.Dolls[doll.ID] = world.KnownPos{X: doll.X, Y: doll.Y}
		if doll.OwnerCharID == player.CharID {
			for _, other := range newNearby {
				SendDollPack(other.Session, doll, player.Name)
			}
		}
	}
	nearbyHierarchs := deps.World.GetNearbyHierarchsInShow(x, y, mapID, player.ShowID)
	for _, h := range nearbyHierarchs {
		masterName := ""
		if m := deps.World.GetByCharID(h.OwnerCharID); m != nil {
			masterName = m.Name
		}
		SendHierarchPack(sess, h, masterName)
		player.Known.Hierarchs[h.ID] = world.KnownPos{X: h.X, Y: h.Y}
		if h.OwnerCharID == player.CharID {
			for _, other := range newNearby {
				SendHierarchPack(other.Session, h, player.Name)
			}
		}
	}
	nearbyFollowers := deps.World.GetNearbyFollowersInShow(x, y, mapID, player.ShowID)
	for _, f := range nearbyFollowers {
		SendFollowerPack(sess, f)
		player.Known.Followers[f.ID] = world.KnownPos{X: f.X, Y: f.Y}
		if f.OwnerCharID == player.CharID {
			for _, other := range newNearby {
				SendFollowerPack(other.Session, f)
			}
		}
	}
	nearbyPets := deps.World.GetNearbyPetsInShow(x, y, mapID, player.ShowID)
	for _, pet := range nearbyPets {
		isOwner := pet.OwnerCharID == player.CharID
		masterName := ""
		if m := deps.World.GetByCharID(pet.OwnerCharID); m != nil {
			masterName = m.Name
		}
		SendPetPack(sess, pet, isOwner, masterName)
		player.Known.Pets[pet.ID] = world.KnownPos{X: pet.X, Y: pet.Y}
		if isOwner {
			for _, other := range newNearby {
				SendPetPack(other.Session, pet, false, player.Name)
			}
		}
	}

	// 限時地圖偵測（Java: Teleportation.teleportation() 中的 isTimingMap 檢查）
	OnEnterTimedMap(sess, player, mapID, deps)

	// Release client teleport lock (Java: S_Paralysis always sent in finally block).
	sendTeleportUnlock(sess)
}

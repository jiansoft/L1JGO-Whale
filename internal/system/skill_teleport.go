package system

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// executeTeleportSpell 處理傳送技能（5: 瞬間移動, 69: 集體瞬間移動）。
func (s *SkillSystem) executeTeleportSpell(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, bookmarkID int32) {
	var destX, destY int32
	var destMapID int16
	var destHeading int16 = 5

	if skill.SkillID == 5 && player.HasBuff(4000) {
		handler.SendNormalChat(sess, 0, "\\fY已被束縛的效果無法瞬移")
		return
	}
	if skill.SkillID == 5 && player.HasBuff(192) {
		handler.SendNormalChat(sess, 0, "\\fY身上有奪命之雷的效果無法瞬移")
		handler.SendParalysis(sess, handler.TeleportUnlock)
		return
	}

	if bookmarkID != 0 {
		// --- 書籤傳送 ---
		if s.deps.MapData != nil {
			if mi := s.deps.MapData.GetInfo(player.MapID); mi != nil {
				if ok, msgID := checkBookmarkTeleportMapRule(skill.SkillID, mi, player); !ok {
					handler.SendServerMessage(sess, msgID)
					handler.SendParalysis(sess, handler.TeleportUnlock)
					return
				}
			}
		}

		var found *world.Bookmark
		for i := range player.Bookmarks {
			if player.Bookmarks[i].ID == bookmarkID {
				found = &player.Bookmarks[i]
				break
			}
		}
		if found == nil {
			handler.SendParalysis(sess, handler.TeleportUnlock)
			return
		}
		destX = found.X
		destY = found.Y
		destMapID = found.MapID
	} else {
		// --- 隨機傳送 ---
		if s.deps.MapData != nil {
			if mi := s.deps.MapData.GetInfo(player.MapID); mi != nil {
				if ok, msgID := checkRandomTeleportMapRule(skill.SkillID, mi, player); !ok {
					handler.SendServerMessage(sess, msgID)
					handler.SendParalysis(sess, handler.TeleportUnlock)
					return
				}
			}
		}

		destMapID = player.MapID
		destX, destY = randomTeleportPoint(s.deps, player)
	}

	// --- 驗證通過，消耗 MP ---
	if cost := adjustedSkillMPConsume(player, skill); cost > 0 {
		player.MP -= int32(cost)
		sendMpUpdate(sess, player)
	}

	nearby := s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID)
	handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(player.CharID, int32(skill.CastGfx)))

	// 傳送時取消交易
	handler.CancelTradeIfActive(player, s.deps)

	if skill.SkillID == 69 {
		massTeleport(s.deps, player, destX, destY, destMapID, destHeading)
		return
	}
	handler.TeleportPlayer(sess, player, destX, destY, destMapID, destHeading, s.deps)
}

// randomTeleportPoint 在玩家周圍 200 格內找一個能站的位置，避開城堡範圍與盟屋；找不到就留在原地
// （Java: L1Location.randomLocation(200, true)）。城牆裡有出不來的小空間，不避開會被困住。
func randomTeleportPoint(deps *handler.Deps, player *world.PlayerInfo) (x, y int32) {
	maps := deps.MapData
	if maps == nil {
		return player.X, player.Y
	}
	minX, maxX := player.X-200, player.X+200
	minY, maxY := player.Y-200, player.Y+200
	if mi := maps.GetInfo(player.MapID); mi != nil {
		minX, maxX = max(minX, mi.StartX), min(maxX, mi.EndX)
		minY, maxY = max(minY, mi.StartY), min(maxY, mi.EndY)
	}
	if maxX <= minX || maxY <= minY {
		return player.X, player.Y
	}
	for range 40 {
		x := minX + int32(world.RandInt(int(maxX-minX)+1))
		y := minY + int32(world.RandInt(int(maxY-minY)+1))
		if deps.Castles != nil && deps.Castles.GetCastleIDByArea(x, y, player.MapID) != 0 ||
			deps.Houses != nil && deps.Houses.FindHouseAt(x, y, player.MapID) != nil {
			continue
		}
		if maps.IsInMap(player.MapID, x, y) && maps.IsPassablePoint(player.MapID, x, y) {
			return x, y
		}
	}
	return player.X, player.Y
}

// massTeleport 把玩家與 3 格內的血盟成員傳送到同一個地點；沒有設定自動接受的成員會先跳出詢問視窗。
// 集體傳送術（69）與全體傳送術的卷軸（40086）共用。
func massTeleport(deps *handler.Deps, player *world.PlayerInfo, x, y int32, mapID, heading int16) {
	var members []*world.PlayerInfo
	if player.ClanID != 0 {
		for _, m := range deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID) {
			if m.CharID == player.CharID || m.ClanID != player.ClanID || m.PrivateShop ||
				chebyshevDist(player.X, player.Y, m.X, m.Y) > 3 {
				continue
			}
			if !m.NoAskMassTeleport {
				m.TeleportX, m.TeleportY, m.TeleportMapID, m.TeleportHeading = x, y, mapID, heading
				m.PendingYesNoType, m.PendingYesNoData = 748, player.CharID
				handler.SendYesNoDialog(m.Session, 748)
				continue
			}
			members = append(members, m)
		}
	}
	handler.TeleportPlayer(player.Session, player, x, y, mapID, heading, deps)
	for _, m := range members {
		handler.CancelTradeIfActive(m, deps)
		handler.TeleportPlayer(m.Session, m, x, y, mapID, heading, deps)
	}
}

func checkBookmarkTeleportMapRule(skillID int32, mi *data.MapInfo, player *world.PlayerInfo) (bool, uint16) {
	if mi == nil {
		return true, 0
	}
	if skillID == 69 {
		if !mi.Escapable {
			return false, 276
		}
		return true, 0
	}
	if isTowerFloor(mi.MapID) {
		if !hasTowerTeleportPermit(player, mi.MapID) {
			return false, 647
		}
	} else if !mi.Escapable {
		return false, 647
	}
	return true, 0
}

func checkRandomTeleportMapRule(skillID int32, mi *data.MapInfo, player *world.PlayerInfo) (bool, uint16) {
	if mi == nil || mi.Teleportable || (skillID == 5 && hasTowerTeleportPermit(player, mi.MapID)) {
		return true, 0
	}
	if skillID == 69 {
		return false, 276
	}
	return false, 647
}

// isTowerFloor 是要有通行證才能在樓層內傳送的傲慢之塔。
func isTowerFloor(mapID int16) bool { return mapID >= 3301 && mapID <= 3310 }

func hasTowerTeleportPermit(player *world.PlayerInfo, mapID int16) bool {
	if player == nil || player.Inv == nil || !isTowerFloor(mapID) {
		return false
	}
	if hasInventoryItem(player, 84071) {
		return true
	}
	itemID := int32(84040) + int32(mapID-3300)
	return hasInventoryItem(player, itemID)
}

func hasInventoryItem(player *world.PlayerInfo, itemID int32) bool {
	item := player.Inv.FindByItemID(itemID)
	return item != nil && item.Count > 0
}

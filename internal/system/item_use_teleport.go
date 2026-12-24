package system

import (
	"fmt"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

// ---------- 傳送卷軸 ----------

const itemMassTeleportScroll int32 = 40086 // 全體傳送術的卷軸：連同 3 格內的血盟成員一起傳送

// UseTeleportScroll 處理傳送卷軸使用。
// 封包接續: [H mapID][D bookmarkID]
// Java ref: C_ItemUSe.java lines 1572-1625, L1Teleport.teleport()
func (s *ItemUseSystem) UseTeleportScroll(sess *net.Session, r *packet.Reader, player *world.PlayerInfo, invItem *world.InvItem) {
	if isPlayerItemUseBlocked(sess, player) {
		return
	}

	_ = r.ReadH()           // mapID from client
	bookmarkID := r.ReadD() // bookmark ID (0 = 無書籤 → 隨機傳送)

	if player.Dead {
		return
	}

	// 查找書籤
	var target *world.Bookmark
	if bookmarkID != 0 {
		for i := range player.Bookmarks {
			if player.Bookmarks[i].ID == bookmarkID {
				target = &player.Bookmarks[i]
				break
			}
		}
	}

	// 地圖限制與傳送術相同，GM 不受限制；不能傳送時不消耗卷軸
	if s.deps.MapData != nil && player.AccessLevel < 200 {
		rule := checkRandomTeleportMapRule
		if target != nil {
			rule = checkBookmarkTeleportMapRule
		}
		if ok, msgID := rule(5, s.deps.MapData.GetInfo(player.MapID), player); !ok {
			handler.SendServerMessage(sess, msgID)
			handler.SendParalysis(sess, handler.TeleportUnlock)
			return
		}
	}

	// 取消交易
	if s.deps.Trade != nil {
		s.deps.Trade.CancelIfActive(player)
	}

	kind, mapID := "隨機傳送", player.MapID
	var x, y int32
	if target != nil {
		kind, x, y, mapID = "書籤傳送", target.X, target.Y, target.MapID
	} else {
		x, y = randomTeleportPoint(s.deps.MapData, player)
	}

	if player.Inv.RemoveItem(invItem.ObjectID, 1) {
		handler.SendRemoveInventoryItem(sess, invItem.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, invItem)
	}
	handler.SendWeightUpdate(sess, player)

	// 出發特效
	s.BroadcastEffect(sess, player, 169)

	if invItem.ItemID == itemMassTeleportScroll {
		massTeleport(s.deps, player, x, y, mapID, 5)
	} else {
		handler.TeleportPlayer(sess, player, x, y, mapID, 5, s.deps)
	}

	s.deps.Log.Info(fmt.Sprintf("%s  角色=%s  x=%d  y=%d  地圖=%d", kind, player.Name, x, y, mapID))
}

// UseHomeScroll 處理回家卷軸使用。
// Java ref: C_ItemUSe.java lines 1503-1511, L1Teleport.teleport()
func (s *ItemUseSystem) UseHomeScroll(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem) {
	if player.Dead {
		return
	}
	if !canEscape(s.deps, player) {
		handler.SendServerMessage(sess, 276) // 在此無法使用傳送
		return
	}

	// 取得回家目的地（依地圖和座標找最近城鎮，非死亡重生點）
	loc := s.deps.Scripting.GetHomeScrollLocation(int(player.MapID), int(player.X), int(player.Y))
	if loc == nil {
		loc = &scripting.RespawnLocation{X: 33089, Y: 33397, Map: 4}
	}

	// 取消交易
	if s.deps.Trade != nil {
		s.deps.Trade.CancelIfActive(player)
	}

	// 消耗卷軸
	removed := player.Inv.RemoveItem(invItem.ObjectID, 1)
	if removed {
		handler.SendRemoveInventoryItem(sess, invItem.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, invItem)
	}
	handler.SendWeightUpdate(sess, player)

	// 出發特效 + 延遲 2 tick（400ms）傳送，讓客戶端播完特效動畫
	// 特效在本 tick 末尾 flush 給客戶端，傳送在下一 tick 執行
	s.BroadcastEffect(sess, player, 169)
	player.ScrollTPTick = 2
	player.ScrollTPX = int32(loc.X)
	player.ScrollTPY = int32(loc.Y)
	player.ScrollTPMap = int16(loc.Map)

	s.deps.Log.Info(fmt.Sprintf("回家卷軸  角色=%s  目標=(%d,%d) 地圖=%d", player.Name, loc.X, loc.Y, loc.Map))
}

// UseFixedTeleportScroll 處理指定傳送卷軸使用。
// 這些物品在 etcitem YAML 中設定了 loc_x/loc_y/map_id。
func (s *ItemUseSystem) UseFixedTeleportScroll(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, itemInfo *data.ItemInfo) {
	if player.Dead {
		return
	}
	if !canEscape(s.deps, player) {
		handler.SendServerMessage(sess, 647) // 這附近的能量影響到瞬間移動
		return
	}

	// 取消交易
	if s.deps.Trade != nil {
		s.deps.Trade.CancelIfActive(player)
	}

	// 消耗卷軸
	removed := player.Inv.RemoveItem(invItem.ObjectID, 1)
	if removed {
		handler.SendRemoveInventoryItem(sess, invItem.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, invItem)
	}
	handler.SendWeightUpdate(sess, player)

	// 出發特效 + 延遲 2 tick（400ms）傳送，讓客戶端播完特效動畫
	s.BroadcastEffect(sess, player, 169)
	player.ScrollTPTick = 2
	player.ScrollTPX = itemInfo.LocX
	player.ScrollTPY = itemInfo.LocY
	player.ScrollTPMap = itemInfo.LocMapID

	s.deps.Log.Info(fmt.Sprintf("指定傳送  角色=%s  道具=%s  目標=(%d,%d) 地圖=%d",
		player.Name, itemInfo.Name, itemInfo.LocX, itemInfo.LocY, itemInfo.LocMapID))
}

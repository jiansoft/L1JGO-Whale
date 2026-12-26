package system

// item_ground.go — 物品地面操作系統（銷毀、掉落、撿取）。
// 業務邏輯由 handler/item.go 抽出，handler 只負責解封包 + 委派。

import (
	"fmt"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const msgCannotPlaceHere = 539 // 你無法將它放在這。

// ItemGroundSystem 實作 handler.ItemGroundManager。
type ItemGroundSystem struct {
	deps *handler.Deps
}

// NewItemGroundSystem 建立 ItemGroundSystem。
func NewItemGroundSystem(deps *handler.Deps) *ItemGroundSystem {
	return &ItemGroundSystem{deps: deps}
}

// refuseItemInUse 在道具正被寵物、魔法娃娃使用，或家具還擺著時，通知玩家並回傳 true。
// 這時移除道具會讓召喚出的同伴失去依附對象（Java: C_DropItem / C_TradeAddItem）。
func refuseItemInUse(ws *world.State, sess *net.Session, charID, objectID int32) bool {
	msgID := itemInUseMessage(ws, charID, objectID)
	if msgID != 0 {
		handler.SendServerMessage(sess, msgID)
	}
	return msgID != 0
}

// itemInUseMessage 回傳道具使用中的訊息編號，沒有在使用則回傳 0。
func itemInUseMessage(ws *world.State, charID, objectID int32) uint16 {
	if ws == nil {
		return 0
	}
	if ws.GetPetByItemObjID(objectID) != nil {
		return 1187 // 寵物項鍊正在使用中。
	}
	if ws.GetFurnitureNpc(objectID) != 0 {
		return 66 // 已經使用中。家具要先收回來
	}
	for _, doll := range ws.GetDollsByOwner(charID) {
		if doll.ItemObjID == objectID {
			return 1181 // 這個魔法娃娃目前正在使用中。
		}
	}
	return 0
}

// sendStackLimit 通知玩家這次操作會超過單疊數量上限（Java: L1PcInventory.checkAddItem）。
func sendStackLimit(sess *net.Session) {
	handler.SendServerMessageArgs(sess, 166, "所持有的道具", "超過了2,000,000,000上限。")
}

// DestroyItem 銷毀背包中的物品。
func (s *ItemGroundSystem) DestroyItem(sess *net.Session, player *world.PlayerInfo, objectID, count int32) {
	item := player.Inv.FindByObjectID(objectID)
	if item == nil {
		return
	}

	// 已裝備的物品不可銷毀
	if item.Equipped {
		return
	}
	if info := s.deps.Items.Get(item.ItemID); info != nil && info.CantDelete {
		handler.SendServerMessage(sess, 125) // 你不能夠放棄此樣物品
		return
	}
	// 封印道具不可銷毀（Java: C_DeleteInventoryItem）
	if item.Bless >= 128 {
		handler.SendServerMessageArgs(sess, 210, item.Name)
		return
	}
	if refuseItemInUse(s.deps.World, sess, player.CharID, objectID) {
		return
	}

	if count <= 0 {
		count = item.Count
	}
	if count > item.Count {
		count = item.Count
	}

	removed := player.Inv.RemoveItem(objectID, count)
	if removed {
		handler.SendRemoveInventoryItem(sess, objectID)
	} else {
		handler.SendItemCountUpdate(sess, item)
	}
	handler.SendWeightUpdate(sess, player)

	s.deps.Log.Debug("物品已銷毀",
		zap.String("player", player.Name),
		zap.Int32("item_id", item.ItemID),
		zap.Int32("count", count),
	)
}

// DropItem 將物品掉落至地面。
func (s *ItemGroundSystem) DropItem(sess *net.Session, player *world.PlayerInfo, objectID, count int32) {
	if player.MapID >= mapFirstInn && player.MapID <= mapLastInn {
		handler.SendServerMessage(sess, msgCannotPlaceHere)
		return
	}
	item := player.Inv.FindByObjectID(objectID)
	if item == nil {
		return
	}

	// 封印與不可交易的道具不可丟棄，否則撿起來就等於轉移（Java: C_DropItem）
	if info := s.deps.Items.Get(item.ItemID); item.Bless >= 128 || (info != nil && !info.Tradeable) {
		handler.SendServerMessageArgs(sess, 210, item.Name)
		return
	}

	// 已裝備的物品不可掉落
	if item.Equipped {
		return
	}
	if refuseItemInUse(s.deps.World, sess, player.CharID, objectID) {
		return
	}

	if count <= 0 {
		count = item.Count
	}
	if count > item.Count {
		count = item.Count
	}

	// 移除前先記錄物品資訊
	itemID := item.ItemID
	itemName := item.Name
	enchantLvl := item.EnchantLvl
	itemSnapshot := cloneInventoryItemForGround(item, count)

	removed := player.Inv.RemoveItem(objectID, count)
	// 道具落地、別人撿得到之前先存背包；存檔失敗就放回去（崩潰後以舊存檔重放會變成兩份）
	if err := saveInventoriesNow(s.deps, player); err != nil {
		if removed {
			player.Inv.Items = append(player.Inv.Items, item)
		} else {
			item.Count += count
		}
		s.deps.Log.Error("丟棄道具前存檔失敗，取消丟棄", zap.String("角色", player.Name), zap.Error(err))
		return
	}
	if removed {
		handler.SendRemoveInventoryItem(sess, objectID)
	} else {
		handler.SendItemCountUpdate(sess, item)
	}
	handler.SendWeightUpdate(sess, player)

	// 查詢地面圖示
	grdGfx := int32(0)
	itemInfo := s.deps.Items.Get(itemID)
	if itemInfo != nil {
		grdGfx = itemInfo.GrdGfx
	}

	// 建構顯示名稱
	displayName := itemName
	if enchantLvl > 0 {
		displayName = fmt.Sprintf("+%d %s", enchantLvl, displayName)
	} else if enchantLvl < 0 {
		displayName = fmt.Sprintf("%d %s", enchantLvl, displayName)
	}
	switch {
	case count > 1:
		displayName = fmt.Sprintf("%s (%d)", displayName, count)
	case itemID == handler.HorseHelmet && item.Identified:
		displayName = fmt.Sprintf("%s [%d]", displayName, item.ChargeCount)
	case handler.ShowsCharge(item, itemInfo) && item.ChargeCount != 0:
		displayName = fmt.Sprintf("%s (%d)", displayName, item.ChargeCount)
	}

	// 在玩家位置建立地面物品
	// Java: L1GroundInventory — 血盟小屋範圍內物品不自動消失
	inHouse := s.deps.Houses != nil && s.deps.Houses.FindHouseAt(player.X, player.Y, player.MapID) != nil
	gndItem := &world.GroundItem{
		ID:         world.NextGroundItemID(),
		ItemID:     itemID,
		Count:      count,
		EnchantLvl: enchantLvl,
		Item:       itemSnapshot,
		Name:       displayName,
		GrdGfx:     grdGfx,
		X:          player.X,
		Y:          player.Y,
		MapID:      player.MapID,
		ShowID:     player.ShowID,
		OwnerID:    player.CharID,
		TTL:        groundItemTTL(s.deps),
		NoExpire:   inHouse,
	}
	s.deps.World.AddGroundItem(gndItem)

	// 廣播給附近玩家（含自己）
	nearby := s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID)
	for _, viewer := range nearby {
		handler.SendDropItem(viewer.Session, gndItem)
	}

	s.deps.Log.Debug("物品掉落至地面",
		zap.String("player", player.Name),
		zap.Int32("item_id", itemID),
		zap.Int32("count", count),
		zap.Int32("ground_id", gndItem.ID),
	)
}

// PickupItem 從地面撿取物品。
func (s *ItemGroundSystem) PickupItem(sess *net.Session, player *world.PlayerInfo, objectID int32) {
	if player.Dead {
		return
	}

	gndItem := s.deps.World.GetGroundItem(objectID)
	if gndItem == nil {
		return
	}

	// 距離檢查（Chebyshev <= 3）
	dx := player.X - gndItem.X
	dy := player.Y - gndItem.Y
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
	if dist > 3 {
		return
	}

	// 地圖檢查
	if player.MapID != gndItem.MapID {
		return
	}

	if player.ShowID != gndItem.ShowID {
		return
	}

	// 背包空間檢查；身上已有同一種可堆疊的道具時不佔格子
	pickupInfo := s.deps.Items.Get(gndItem.ItemID)
	stackable := pickupInfo != nil && (pickupInfo.Stackable || gndItem.ItemID == world.AdenaItemID)
	if !player.Inv.HasRoom(gndItem.ItemID, stackable) {
		handler.SendServerMessage(sess, 263) // 背包已滿
		return
	}

	if !player.Inv.StackFits(gndItem.ItemID, int64(gndItem.Count)) {
		sendStackLimit(sess)
		return
	}

	// 負重檢查
	if pickupInfo != nil {
		addWeight := int64(pickupInfo.Weight) * int64(gndItem.Count)
		maxW := world.PlayerMaxWeight(player)
		if player.Inv.IsOverWeight(addWeight, maxW) {
			handler.SendServerMessage(sess, 82) // 此物品太重了，所以你無法攜帶。
			return
		}
	}

	// 從世界移除
	s.deps.World.RemoveGroundItem(objectID)

	// 廣播移除給附近玩家
	nearby := s.deps.World.GetNearbyPlayersInShow(gndItem.X, gndItem.Y, gndItem.MapID, 0, gndItem.ShowID)
	for _, viewer := range nearby {
		handler.SendRemoveObject(viewer.Session, gndItem.ID)
	}

	// 加入背包
	itemInfo := pickupInfo
	itemName := gndItem.Name
	invGfx := int32(0)
	weight := int32(0)
	if itemInfo != nil {
		itemName = itemInfo.Name
		invGfx = itemInfo.InvGfx
		weight = itemInfo.Weight
	}

	existing := player.Inv.FindByItemID(gndItem.ItemID)
	wasExisting := existing != nil && stackable

	bless := byte(0)
	if itemInfo != nil {
		bless = byte(itemInfo.Bless)
	}
	invItem := player.Inv.AddItem(gndItem.ItemID, gndItem.Count, itemName, invGfx, weight, stackable, bless)
	if gndItem.Item != nil {
		copyInventoryItemState(invItem, gndItem.Item)
	} else {
		invItem.EnchantLvl = gndItem.EnchantLvl
		applyItemTemplate(invItem, itemInfo)
	}

	from := "" // 撿起來會換成新的道具編號，記下原本的編號才能往回追
	if gndItem.Item != nil {
		from = fmt.Sprintf("原道具編號 %d", gndItem.Item.ObjectID)
	}
	s.deps.ItemFlow.Record(player, reasonPickup, from)

	if wasExisting {
		handler.SendItemCountUpdate(sess, invItem)
	} else {
		handler.SendAddItem(sess, invItem)
	}

	// 更新負重條
	handler.SendWeightUpdate(sess, player)

	s.deps.Log.Debug("撿取物品",
		zap.String("player", player.Name),
		zap.Int32("item_id", gndItem.ItemID),
		zap.Int32("count", gndItem.Count),
	)
}

// SendAddItem 需要的匯出確認 — 已有 handler.SendAddItem（預設不帶 itemInfo 時使用 item 內部資料）。
// 若未來需要自訂 itemInfo，可傳 optional 參數：handler.SendAddItem(sess, item, info)。

func cloneInventoryItemForGround(item *world.InvItem, count int32) *world.InvItem {
	if item == nil {
		return nil
	}
	clone := *item
	clone.Count = count
	clone.Equipped = false
	return &clone
}

func copyInventoryItemState(dst, src *world.InvItem) {
	if dst == nil || src == nil {
		return
	}
	objectID := dst.ObjectID
	count := dst.Count
	*dst = *src
	dst.ObjectID = objectID
	dst.Count = count
	dst.Equipped = false
}

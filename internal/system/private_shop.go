package system

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// PrivateShopSystem 處理個人商店交易邏輯。
// 實作 handler.PrivateShopManager 介面。
type PrivateShopSystem struct {
	deps *handler.Deps
}

// NewPrivateShopSystem 建立個人商店交易系統。
func NewPrivateShopSystem(deps *handler.Deps) *PrivateShopSystem {
	return &PrivateShopSystem{deps: deps}
}

// SetupShop 開設個人商店（設定出售/收購清單 + 廣播擺攤動作）。
func (s *PrivateShopSystem) SetupShop(player *world.PlayerInfo, sellList []*world.PrivateShopSell, buyList []*world.PrivateShopBuy, shopChat []byte) {
	player.PrivateShop = true
	player.ShopSellList = sellList
	player.ShopBuyList = buyList
	player.ShopChat = shopChat

	nearby := s.privateShopViewers(player)
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(player.CharID, 3)) // 先取消原有動作
	shopData := handler.BuildShopAction(player.CharID, shopChat)
	handler.BroadcastToPlayers(nearby, shopData)
	s.dressUp(player, shopShape(shopChat), nearby)
}

// shopShapes 是擺攤時可以選的攤販外型（Java: L1PolyMorph.doPolyPraivateShop）。
var shopShapes = [...]int32{11479, 11427, 10047, 9688, 11322, 10069, 10034, 10032}

// shopPose 是攤販站著顧攤的姿勢。
const shopPose byte = 0x46

// shopShape 從擺攤文字裡的 tradezone1～tradezone8 找出玩家選的外型，沒有選時回傳 0。
func shopShape(chat []byte) int32 {
	_, rest, found := bytes.Cut(chat, []byte("tradezone"))
	if !found || len(rest) == 0 || rest[0] < '1' || int(rest[0]-'1') >= len(shopShapes) {
		return 0
	}
	return shopShapes[rest[0]-'1']
}

// dressUp 換上攤販的外型；原本的變身會解除，和 l1j-tw 一樣收攤後回到職業外型。
func (s *PrivateShopSystem) dressUp(player *world.PlayerInfo, shape int32, viewers []*world.PlayerInfo) {
	if shape == 0 {
		return
	}
	if s.deps.Polymorph != nil {
		s.deps.Polymorph.UndoPoly(player)
	}
	player.TempCharGfx, player.PolyID = shape, shape
	for _, viewer := range viewers {
		handler.SendChangeShape(viewer.Session, player.CharID, shape, shopPose)
	}
	handler.SendShopShape(player.Session, shape)
	handler.BroadcastToPlayers(viewers, handler.BuildVisualUpdate(player.CharID, shopPose))
}

// undress 收攤時換回職業外型。
func (s *PrivateShopSystem) undress(player *world.PlayerInfo, viewers []*world.PlayerInfo) {
	if !slices.Contains(shopShapes[:], player.TempCharGfx) || s.deps.Polymorph == nil {
		return
	}
	s.deps.Polymorph.UndoPoly(player)
	handler.SendShopShape(player.Session, player.ClassID)
	handler.BroadcastToPlayers(viewers, handler.BuildVisualUpdate(player.CharID, player.CurrentWeapon))
}

// CloseShop 關閉個人商店（清除狀態 + 廣播取消動作）。
func (s *PrivateShopSystem) CloseShop(player *world.PlayerInfo) {
	player.PrivateShop = false
	player.ShopSellList = nil
	player.ShopBuyList = nil
	player.ShopChat = nil
	player.ShopTradingLocked = false

	nearby := s.privateShopViewers(player)
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(player.CharID, 3))
	s.undress(player, nearby)
}

// CancelShopNotTradable 因不可交易物品取消商店設置。
func (s *PrivateShopSystem) CancelShopNotTradable(player *world.PlayerInfo) {
	player.PrivateShop = false
	player.ShopSellList = nil
	player.ShopBuyList = nil

	nearby := s.privateShopViewers(player)
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(player.CharID, 3))
}

func (s *PrivateShopSystem) privateShopViewers(player *world.PlayerInfo) []*world.PlayerInfo {
	return s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID)
}

// ExecuteBuy 執行從個人商店購買物品（業務驗證 + 物品/金幣轉移 + 售完清理）。
func (s *PrivateShopSystem) ExecuteBuy(buyer *world.PlayerInfo, shopPlayer *world.PlayerInfo, orders []handler.ShopBuyOrder) {
	if shopPlayer.ShopTradingLocked {
		return
	}
	shopPlayer.ShopTradingLocked = true
	defer func() { shopPlayer.ShopTradingLocked = false }()

	sellList := shopPlayer.ShopSellList
	if len(sellList) == 0 {
		return
	}

	// 驗證商品數量一致性（Java: getPartnersPrivateShopItemCount）
	if buyer.ShopPartnerCount != len(sellList) {
		return
	}

	for _, o := range orders {
		if o.Order < 0 || o.Order >= len(sellList) || o.Count <= 0 {
			continue
		}

		pssl := sellList[o.Order]
		remaining := pssl.SellTotal - pssl.SoldCount
		count := o.Count
		if count > remaining {
			count = remaining
		}
		if count <= 0 {
			continue
		}

		item := shopPlayer.Inv.FindByObjectID(pssl.ItemObjectID)
		// 開店後道具可能已被穿上或封印
		if item == nil || !s.sellable(shopPlayer, item) {
			handler.SendServerMessage(buyer.Session, 989) // 無法交易
			continue
		}

		// 價格溢位保護（Java: price * count > 2000000000）
		totalPrice := int64(pssl.SellPrice) * int64(count)
		if totalPrice > 2_000_000_000 {
			handler.SendServerMessageArgs(buyer.Session, 904, "2000000000")
			return
		}
		price := int32(totalPrice)

		// 驗證買方金幣
		buyerAdena := buyer.Inv.GetAdena()
		if buyerAdena < price {
			handler.SendServerMessage(buyer.Session, 189) // 金幣不足
			continue
		}

		// 驗證賣方物品數量
		if item.Count < count {
			handler.SendServerMessage(buyer.Session, 989) // 無法交易
			continue
		}

		// 驗證買方背包容量與負重
		if !canCarry(buyer, withCount(item, count)) {
			handler.SendServerMessage(buyer.Session, 270) // 背包過重
			break
		}

		if !shopPlayer.Inv.StackFits(world.AdenaItemID, int64(price)) ||
			item.Stackable && !buyer.Inv.StackFits(item.ItemID, int64(count)) {
			sendStackLimit(buyer.Session)
			continue
		}

		if !s.writePrivateShopWAL(shopPlayer, buyer, buyer, shopPlayer, item, count, price) {
			return
		}

		// 執行物品轉移：賣方 → 買方
		s.TransferItem(shopPlayer, buyer, item, count)

		// 執行金幣轉移：買方 → 賣方
		s.TransferGold(buyer, shopPlayer, price)

		// 通知商店玩家：出售成功（Java: S_ServerMessage 877）
		itemName := item.Name
		if count > 1 {
			itemName = fmt.Sprintf("%s (%d)", item.Name, count)
		}
		handler.SendServerMessageArgs(shopPlayer.Session, 877, buyer.Name, itemName)

		// 更新售出累計
		pssl.SoldCount += count
	}

	// 清理已售完的項目（從末尾向前刪除）
	for i := len(sellList) - 1; i >= 0; i-- {
		if sellList[i].SoldCount >= sellList[i].SellTotal {
			sellList = append(sellList[:i], sellList[i+1:]...)
		}
	}
	shopPlayer.ShopSellList = sellList

	// 如果所有商品都售完，自動關閉商店
	if len(sellList) == 0 && len(shopPlayer.ShopBuyList) == 0 {
		s.CloseShop(shopPlayer)
	}
}

// ExecuteSell 執行向個人商店出售物品（業務驗證 + 物品/金幣轉移 + 收購完成清理）。
func (s *PrivateShopSystem) ExecuteSell(seller *world.PlayerInfo, shopPlayer *world.PlayerInfo, orders []handler.ShopSellOrder) {
	if shopPlayer.ShopTradingLocked {
		return
	}
	shopPlayer.ShopTradingLocked = true
	defer func() { shopPlayer.ShopTradingLocked = false }()

	buyList := shopPlayer.ShopBuyList
	if len(buyList) == 0 {
		return
	}

	for _, o := range orders {
		if o.Order < 0 || o.Order >= len(buyList) || o.Count <= 0 {
			continue
		}

		psbl := buyList[o.Order]
		remaining := psbl.BuyTotal - psbl.BoughtCount
		count := o.Count
		if count > remaining {
			count = remaining
		}
		if count <= 0 {
			continue
		}

		// 驗證玩家背包中的物品
		item := seller.Inv.FindByObjectID(o.ItemObjID)
		if item == nil {
			continue
		}

		// 驗證物品種類和強化等級匹配（防作弊）
		if item.ItemID != psbl.ItemID || item.EnchantLvl != psbl.EnchantLvl {
			return // 可能作弊
		}

		if !s.sellable(seller, item) {
			handler.SendServerMessage(seller.Session, 989)
			continue
		}

		// 驗證物品數量
		if item.Count < count {
			handler.SendServerMessage(seller.Session, 989)
			continue
		}

		// 價格計算
		totalPrice := int64(psbl.BuyPrice) * int64(count)
		if totalPrice > 2_000_000_000 {
			handler.SendServerMessageArgs(seller.Session, 904, "2000000000")
			return
		}
		price := int32(totalPrice)

		// 驗證商店玩家金幣
		shopAdena := shopPlayer.Inv.GetAdena()
		if shopAdena < price {
			handler.SendServerMessage(seller.Session, 189) // 金幣不足
			break
		}

		// 驗證商店玩家背包容量與負重
		if !canCarry(shopPlayer, withCount(item, count)) {
			handler.SendServerMessage(seller.Session, 271) // 對方背包過重
			break
		}

		if !seller.Inv.StackFits(world.AdenaItemID, int64(price)) ||
			item.Stackable && !shopPlayer.Inv.StackFits(item.ItemID, int64(count)) {
			sendStackLimit(seller.Session)
			continue
		}

		if !s.writePrivateShopWAL(seller, shopPlayer, shopPlayer, seller, item, count, price) {
			return
		}

		// 執行物品轉移：賣方（玩家）→ 商店玩家
		s.TransferItem(seller, shopPlayer, item, count)

		// 執行金幣轉移：商店玩家 → 玩家
		s.TransferGold(shopPlayer, seller, price)

		// 更新收購累計
		psbl.BoughtCount += count
	}

	// 清理已收購完的項目
	for i := len(buyList) - 1; i >= 0; i-- {
		if buyList[i].BoughtCount >= buyList[i].BuyTotal {
			buyList = append(buyList[:i], buyList[i+1:]...)
		}
	}
	shopPlayer.ShopBuyList = buyList

	// 所有商品收購完成 → 自動關閉商店
	if len(shopPlayer.ShopSellList) == 0 && len(buyList) == 0 {
		s.CloseShop(shopPlayer)
	}
}

// withCount 回傳只有數量不同的副本。
func withCount(item *world.InvItem, count int32) *world.InvItem {
	part := *item
	part.Count = count
	return &part
}

func (s *PrivateShopSystem) writePrivateShopWAL(itemFrom, itemTo, goldFrom, goldTo *world.PlayerInfo, item *world.InvItem, count int32, price int32) bool {
	if s.deps.WALRepo == nil {
		return true
	}
	entries := buildPrivateShopWALEntries(itemFrom, itemTo, goldFrom, goldTo, item, count, price)
	if len(entries) == 0 {
		return true
	}
	if err := s.deps.WALRepo.WriteWAL(context.Background(), entries); err != nil {
		s.deps.Log.Error("個人商店 WAL 寫入失敗", zap.Error(err))
		return false
	}
	return true
}

func buildPrivateShopWALEntries(itemFrom, itemTo, goldFrom, goldTo *world.PlayerInfo, item *world.InvItem, count int32, price int32) []persist.WALEntry {
	return []persist.WALEntry{
		{
			TxType:     "private_shop",
			FromChar:   itemFrom.CharID,
			ToChar:     itemTo.CharID,
			ItemID:     tradeWALItemID(item),
			Count:      count,
			EnchantLvl: int16(item.EnchantLvl),
		},
		{
			TxType:     "private_shop",
			FromChar:   goldFrom.CharID,
			ToChar:     goldTo.CharID,
			ItemID:     world.AdenaItemID,
			GoldAmount: int64(price),
		},
	}
}

// sellable 回傳 owner 的道具能否經個人商店易手：
// 裝備中、封印、不可交易，以及召喚寵物或魔法娃娃中的道具不行。
func (s *PrivateShopSystem) sellable(owner *world.PlayerInfo, item *world.InvItem) bool {
	if item.Equipped || item.Bless >= 128 || itemInUseMessage(s.deps.World, owner.CharID, item.ObjectID) != 0 {
		return false
	}
	info := s.deps.Items.Get(item.ItemID)
	return info == nil || info.Tradeable
}

// TransferItem 從來源玩家背包移動物品到目標玩家背包。
func (s *PrivateShopSystem) TransferItem(from, to *world.PlayerInfo, item *world.InvItem, count int32) {
	defer s.recordFlow(from, to, reasonShopItem)
	info := s.deps.Items.Get(item.ItemID)

	if item.Stackable && item.Count > count {
		itemSnapshot := *item
		itemSnapshot.Count = count

		// 可堆疊物品：扣減來源數量 + 更新顯示
		item.Count -= count
		from.Dirty = true
		handler.SendItemCountUpdate(from.Session, item)

		// 目標：增加數量或新增
		destItem := to.Inv.AddItem(item.ItemID, count, item.Name, item.InvGfx, item.Weight, true, item.Bless)
		copyInventoryItemState(destItem, &itemSnapshot)
		to.Dirty = true
		handler.SendAddItem(to.Session, destItem, info)
	} else {
		// 不可堆疊或全部移出：移除整個物品
		from.Inv.RemoveItem(item.ObjectID, count)
		from.Dirty = true
		handler.SendRemoveInventoryItem(from.Session, item.ObjectID)

		// 目標：新增物品（保留原有屬性）
		objID := int32(0)
		if !item.Stackable {
			objID = item.ObjectID
		}
		newItem := to.Inv.AddItemWithID(objID, item.ItemID, count, item.Name, item.InvGfx, item.Weight, item.Stackable, item.Bless)
		copyInventoryItemState(newItem, item)
		to.Dirty = true
		handler.SendAddItem(to.Session, newItem, info)
	}
}

// recordFlow 記錄雙方的背包變動，並互相標明對象。
func (s *PrivateShopSystem) recordFlow(a, b *world.PlayerInfo, reason string) {
	s.deps.ItemFlow.Record(a, reason, b.Name)
	s.deps.ItemFlow.Record(b, reason, a.Name)
}

// TransferGold 轉移金幣。
func (s *PrivateShopSystem) TransferGold(from, to *world.PlayerInfo, amount int32) {
	defer s.recordFlow(from, to, reasonShopGold)
	// 從來源扣除
	fromAdena := from.Inv.FindByItemID(world.AdenaItemID)
	if fromAdena == nil {
		return
	}
	fromAdena.Count -= amount
	from.Dirty = true
	if fromAdena.Count <= 0 {
		from.Inv.RemoveItem(fromAdena.ObjectID, 0)
		handler.SendRemoveInventoryItem(from.Session, fromAdena.ObjectID)
	} else {
		handler.SendItemCountUpdate(from.Session, fromAdena)
	}

	// 給目標增加
	info := s.deps.Items.Get(world.AdenaItemID)
	toAdena := to.Inv.AddItem(world.AdenaItemID, amount, "金幣", 0, 0, true, 0)
	if info != nil {
		toAdena.InvGfx = info.InvGfx
		toAdena.Weight = info.Weight
		toAdena.Name = info.Name
	}
	to.Dirty = true
	handler.SendAddItem(to.Session, toAdena, info)
}

package handler

import (
	"fmt"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// HandleShop 處理 C_Shop (opcode 38) — 開設/取消個人商店。
// Java 參考: C_Shop.java
// 封包格式:
//
//	readC() → type (0=開設, 1=取消)
//	type 0:
//	  readH() → sellCount
//	  sellCount * (readD objectID, readD price, readD count)
//	  readH() → buyCount
//	  buyCount * (readD objectID, readD price, readD count)
//	  readByte() → shopChat (Big5 商店標語)
func HandleShop(sess *net.Session, r *packet.Reader, deps *Deps) {
	player := deps.World.GetBySession(sess.ID)
	if player == nil || player.Dead {
		return
	}

	shopType := r.ReadC()

	switch shopType {
	case 0:
		openPrivateShop(sess, r, player, deps)
	case 1:
		if deps.PrivShop != nil {
			deps.PrivShop.CloseShop(player)
		}
	}
}

// openPrivateShop 解析開設商店封包並委派給 PrivateShopSystem。
func openPrivateShop(sess *net.Session, r *packet.Reader, player *world.PlayerInfo, deps *Deps) {
	// 讀取出售清單
	sellCount := int(r.ReadH())
	if sellCount > 8 {
		sellCount = 8 // 最多 8 項（Java 硬上限）
	}

	sellList := make([]*world.PrivateShopSell, 0, sellCount)
	tradable := true

	for i := 0; i < sellCount; i++ {
		objID := r.ReadD()
		price := r.ReadD()
		count := r.ReadD()

		item := player.Inv.FindByObjectID(objID)
		if item == nil {
			continue
		}

		// 驗證：物品可交易性
		if !validateShopItem(sess, item, player, deps) {
			tradable = false
			continue
		}

		// 價格必須 > 0
		if price <= 0 {
			continue
		}

		// 數量不能超過持有量
		if count > item.Count {
			count = item.Count
		}
		if count <= 0 {
			continue
		}

		sellList = append(sellList, &world.PrivateShopSell{
			ItemObjectID: objID,
			SellTotal:    count,
			SellPrice:    price,
			SoldCount:    0,
		})
	}

	// 讀取收購清單
	buyCount := int(r.ReadH())
	if buyCount > 8 {
		buyCount = 8
	}

	buyList := make([]*world.PrivateShopBuy, 0, buyCount)
	for i := 0; i < buyCount; i++ {
		objID := r.ReadD()
		price := r.ReadD()
		count := r.ReadD()

		// 收購清單的 objID 是玩家背包中的「樣本」物品
		item := player.Inv.FindByObjectID(objID)
		if item == nil {
			continue
		}

		if price <= 0 || count <= 0 {
			continue
		}

		buyList = append(buyList, &world.PrivateShopBuy{
			ItemObjectID: objID,
			ItemID:       item.ItemID,
			EnchantLvl:   item.EnchantLvl,
			BuyTotal:     count,
			BuyPrice:     price,
			BoughtCount:  0,
		})
	}

	// 讀取商店標語（Big5 位元組）
	shopChat := r.ReadBytes(r.Remaining())

	if deps.PrivShop == nil {
		return
	}

	if !tradable {
		// 有不可交易物品 → 取消擺攤
		deps.PrivShop.CancelShopNotTradable(player)
		return
	}

	if len(sellList) == 0 && len(buyList) == 0 {
		return
	}

	// 委派給 PrivateShopSystem 設定擺攤狀態
	deps.PrivShop.SetupShop(player, sellList, buyList, shopChat)
}

// validateShopItem 驗證物品是否可在個人商店中出售。
func validateShopItem(sess *net.Session, item *world.InvItem, player *world.PlayerInfo, deps *Deps) bool {
	// 已裝備物品不可交易（Java: S_ServerMessage(141)）
	if item.Equipped {
		sendServerMessage(sess, 141)
		return false
	}

	// 被封印的物品不可交易（bless >= 128）
	if item.Bless >= 128 {
		sendServerMessage(sess, 1497)
		return false
	}

	// 查詢物品模板，檢查 Tradeable
	info := deps.Items.Get(item.ItemID)
	if info != nil && !info.Tradeable {
		sendServerMessage(sess, 1497)
		return false
	}

	return true
}

// HandleQueryPrivateShop 處理 C_ShopList (opcode 47) — 瀏覽他人的個人商店。
// Java 參考: C_ShopList.java
// 封包格式: readC(type) + readD(objectId)
// type: 0=出售清單, 1=收購清單
func HandleQueryPrivateShop(sess *net.Session, r *packet.Reader, deps *Deps) {
	player := deps.World.GetBySession(sess.ID)
	if player == nil || player.Dead || player.PrivateShop {
		return // 自己開店中不可瀏覽他人商店
	}

	queryType := r.ReadC()
	objectID := r.ReadD()

	// 尋找目標玩家
	shopPlayer := deps.World.GetByCharID(objectID)
	if shopPlayer == nil || !shopPlayer.PrivateShop {
		return
	}

	switch queryType {
	case 0:
		sendPrivateShopSellList(sess, player, shopPlayer, deps)
	case 1:
		sendPrivateShopBuyList(sess, player, shopPlayer, deps)
	}
}

// sendPrivateShopSellList 發送出售商品清單。
// Java 參考: S_PrivateShop.isPc() type==0
func sendPrivateShopSellList(sess *net.Session, viewer, shopPlayer *world.PlayerInfo, deps *Deps) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_PRIVATESHOPLIST)
	w.WriteC(0) // type = 出售
	w.WriteD(shopPlayer.CharID)

	list := shopPlayer.ShopSellList
	if len(list) == 0 {
		w.WriteH(0)
		sess.Send(w.Bytes())
		return
	}

	// 記錄對方商品數量（Java: setPartnersPrivateShopItemCount）
	viewer.ShopPartnerCount = len(list)

	w.WriteH(uint16(len(list)))
	for i, pssl := range list {
		item := shopPlayer.Inv.FindByObjectID(pssl.ItemObjectID)
		if item == nil {
			continue
		}

		remaining := pssl.SellTotal - pssl.SoldCount
		if remaining <= 0 {
			continue
		}

		w.WriteC(byte(i))                            // order index
		w.WriteC(item.Bless)                         // bless
		w.WriteH(uint16(item.InvGfx))                // gfx
		w.WriteD(remaining)                          // 可購買數量
		w.WriteD(pssl.SellPrice)                     // 單價
		w.WriteS(buildShopItemName(item, remaining)) // 顯示名稱
		w.WriteC(0)                                  // 固定尾碼
	}

	sess.Send(w.Bytes())
}

// sendPrivateShopBuyList 發送收購商品清單。
// Java 參考: S_PrivateShop.isPc() type==1
// 收購清單：遍歷商店玩家的收購條目，在查詢者背包中找到匹配的物品。
func sendPrivateShopBuyList(sess *net.Session, viewer, shopPlayer *world.PlayerInfo, deps *Deps) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_PRIVATESHOPLIST)
	w.WriteC(1) // type = 收購
	w.WriteD(shopPlayer.CharID)

	list := shopPlayer.ShopBuyList
	if len(list) == 0 {
		w.WriteH(0)
		sess.Send(w.Bytes())
		return
	}

	w.WriteH(uint16(len(list)))
	for i, psbl := range list {
		// 在商店玩家背包中找到樣本物品，取得 itemID 和 enchantLevel
		sampleItem := shopPlayer.Inv.FindByObjectID(psbl.ItemObjectID)
		if sampleItem == nil {
			continue
		}

		// 在查詢者背包中找到符合條件的物品
		for _, pcItem := range viewer.Inv.Items {
			if !pcItem.Equipped && pcItem.Bless < 128 && pcItem.ItemID == psbl.ItemID && pcItem.EnchantLvl == psbl.EnchantLvl {
				remaining := psbl.BuyTotal - psbl.BoughtCount
				if remaining <= 0 {
					break
				}
				w.WriteC(byte(i))         // order index
				w.WriteD(pcItem.ObjectID) // 查詢者背包中的物品 ObjectID
				w.WriteD(remaining)       // 收購數量
				w.WriteD(psbl.BuyPrice)   // 收購單價
				break                     // 每個收購條目只匹配第一個符合的物品
			}
		}
	}

	sess.Send(w.Bytes())
}

// HandlePrivateShopBuy 處理從個人商店購買物品。
// 從 HandleBuySell 路由（當目標是玩家而非 NPC 時）。
// Java 參考: C_Result.mode_buypc
// 封包格式（已由 HandleBuySell 讀取 npcObjID/resultType/count）：
//
//	for count: readD(order) + readD(buyCount)
func HandlePrivateShopBuy(sess *net.Session, r *packet.Reader, itemCount int, player *world.PlayerInfo, shopPlayer *world.PlayerInfo, deps *Deps) {
	// 解析封包中的訂單列表
	orders := make([]ShopBuyOrder, 0, itemCount)
	for n := 0; n < itemCount; n++ {
		order := int(r.ReadD())
		count := r.ReadD()
		orders = append(orders, ShopBuyOrder{Order: order, Count: count})
	}

	// 委派給 PrivateShopSystem 執行業務邏輯
	if deps.PrivShop != nil {
		deps.PrivShop.ExecuteBuy(player, shopPlayer, orders)
	}
}

// HandlePrivateShopSell 處理向個人商店出售物品（賣給商店的收購清單）。
// 從 HandleBuySell 路由（resultType == 1 且目標是玩家）。
// Java 參考: C_Result.mode_sellpc
// 封包格式：for count: readD(itemObjID) + readD(sellCount) + readC(order)
func HandlePrivateShopSell(sess *net.Session, r *packet.Reader, itemCount int, player *world.PlayerInfo, shopPlayer *world.PlayerInfo, deps *Deps) {
	// 解析封包中的訂單列表
	orders := make([]ShopSellOrder, 0, itemCount)
	for n := 0; n < itemCount; n++ {
		itemObjID := r.ReadD()
		count := r.ReadD()
		order := int(r.ReadC())
		orders = append(orders, ShopSellOrder{ItemObjID: itemObjID, Count: count, Order: order})
	}

	// 委派給 PrivateShopSystem 執行業務邏輯
	if deps.PrivShop != nil {
		deps.PrivShop.ExecuteSell(player, shopPlayer, orders)
	}
}

// BuildShopAction 建構擺攤動作封包（Java: S_DoActionShop）。
// 格式：opcode 158 + writeD(objectID) + writeC(70) + writeByte(shopChat)
func BuildShopAction(charID int32, shopChat []byte) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ACTION)
	w.WriteD(charID)
	w.WriteC(70) // 擺攤動作代碼
	if len(shopChat) > 0 {
		w.WriteBytes(shopChat)
	}
	return w.Bytes()
}

// buildShopItemName 建構商品顯示名稱（帶數量）。
func buildShopItemName(item *world.InvItem, count int32) string {
	name := item.Name
	if item.EnchantLvl > 0 {
		name = fmt.Sprintf("+%d %s", item.EnchantLvl, name)
	}
	if count > 1 {
		name = fmt.Sprintf("%s (%d)", name, count)
	}
	return name
}

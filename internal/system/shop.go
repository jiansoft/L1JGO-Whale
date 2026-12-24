package system

import (
	"fmt"
	"math"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ShopSystem 負責 NPC 商店交易業務邏輯（購買/販賣、金幣驗證、背包管理）。
// 實作 handler.ShopManager 介面。
type ShopSystem struct {
	deps *handler.Deps
}

// NewShopSystem 建立商店系統。
func NewShopSystem(deps *handler.Deps) *ShopSystem {
	return &ShopSystem{deps: deps}
}

// BuyFromNpc 處理玩家從 NPC 購買物品：扣金幣（含稅）、給物品、分配稅金到城堡。
// warTaxRate 是所有商店固定收取的戰爭稅（百分比）。
const warTaxRate = 15

// castleTax 回傳商人向哪座城堡繳稅與稅率，不用繳時都是 0。
// 看的是商人屬於哪個村莊，不是站在哪裡：商店都在村莊，不在城堡範圍內（Java: L1CastleLocation.getCastleIdByNpcid）。
func (s *ShopSystem) castleTax(npc *world.NpcInfo) (castleID, rate int32) {
	if s.deps.Castle == nil || s.deps.Castles == nil || npc == nil {
		return 0, 0
	}
	if town := s.deps.Towns.ByShop(npc.NpcID); town != nil {
		castleID = s.deps.Castles.GetCastleIDByTown(town.ID)
	} else {
		castleID = s.deps.Castles.GetCastleIDByShop(npc.NpcID)
	}
	return castleID, s.deps.Castle.GetTaxRate(castleID)
}

// TaxRate implements handler.ShopManager：城堡稅、戰爭稅與村莊稅（含 2% 固定稅）的總和（Java: L1TaxCalculator.layTax）。
func (s *ShopSystem) TaxRate(npc *world.NpcInfo) int32 {
	_, rate := s.castleTax(npc)
	if s.deps.Town != nil && npc != nil {
		rate += s.deps.Town.TaxRate(npc.NpcID)
	}
	return rate + warTaxRate
}

// Java 參考: L1Shop.sellItems + L1TaxCalculator + L1ShopBuyOrderList
func (s *ShopSystem) BuyFromNpc(sess *net.Session, r *packet.Reader, count int, player *world.PlayerInfo, shop *data.Shop, npc *world.NpcInfo) {
	if count <= 0 || count > 100 {
		return
	}

	type buyOrder struct {
		orderIdx int32
		qty      int32
	}
	orders := make([]buyOrder, 0, count)
	for i := 0; i < count; i++ {
		idx := r.ReadD()
		qty := r.ReadD()
		if qty <= 0 {
			qty = 1
		}
		orders = append(orders, buyOrder{orderIdx: idx, qty: qty})
	}

	castleID, taxRate := s.castleTax(npc)
	unitTaxRate := int64(s.TaxRate(npc))

	// 計算總花費與稅金；稅金逐件計算，與商店清單顯示的含稅價一致
	var totalCost, totalTax int64
	type resolvedItem struct {
		itemID int32
		weight int32
		qty    int32
		stack  bool
	}
	resolved := make([]resolvedItem, 0, len(orders))

	for _, o := range orders {
		if int(o.orderIdx) < 0 || int(o.orderIdx) >= len(shop.SellingItems) {
			continue
		}
		si := shop.SellingItems[o.orderIdx]
		itemInfo := s.deps.Items.Get(si.ItemID)
		if itemInfo == nil {
			continue
		}

		qty := int64(o.qty) * int64(si.PackCount)
		if qty > math.MaxInt32 {
			handler.SendServerMessage(sess, 82) // 太重了
			return
		}
		price := int64(si.SellingPrice) * int64(o.qty)
		totalCost += price
		totalTax += int64(si.SellingPrice) * unitTaxRate / 100 * int64(o.qty)

		resolved = append(resolved, resolvedItem{
			itemID: si.ItemID,
			weight: itemInfo.Weight,
			qty:    int32(qty),
			stack:  itemInfo.Stackable || si.ItemID == world.AdenaItemID,
		})
	}

	if len(resolved) == 0 {
		return
	}

	// 分給各城堡的稅金（整數除法，匹配 Java: L1TaxCalculator）
	// 城堡稅 = totalCost × taxRate / 100
	// 國稅 = 城堡稅 × 10 / 100（即城堡稅的 10%，歸阿頓城堡 #7）
	// 戰爭稅 = totalCost × 15 / 100（固定 15%）
	// 迪亞德稅 = 戰爭稅 × 10 / 100（即戰爭稅的 10%，歸迪亞得城堡 #8）
	castleTax := totalCost * int64(taxRate) / 100
	nationalTax := castleTax * 10 / 100
	warTax := totalCost * warTaxRate / 100
	diadTax := warTax * 10 / 100

	// 玩家需支付 = 原價 + 總稅金
	totalPayment := totalCost + totalTax

	// 檢查金幣
	currentGold := int64(player.Inv.GetAdena())
	if currentGold < totalPayment {
		handler.SendServerMessage(sess, 189) // "金幣不足"
		return
	}

	// 檢查堆疊上限與背包空間
	newSlots := 0
	stacked := make(map[int32]int64)
	for _, ri := range resolved {
		if ri.stack {
			stacked[ri.itemID] += int64(ri.qty)
			if !player.Inv.StackFits(ri.itemID, stacked[ri.itemID]) {
				sendStackLimit(sess)
				return
			}
			existing := player.Inv.FindByItemID(ri.itemID)
			if existing == nil {
				newSlots++
			}
		} else {
			newSlots += int(ri.qty)
		}
	}
	if player.Inv.Size()+newSlots > world.MaxInventorySize {
		handler.SendServerMessage(sess, 263) // "背包已滿"
		return
	}

	// 扣除金幣（含稅）
	var addWeight int64
	for _, ri := range resolved {
		addWeight += int64(ri.weight) * int64(ri.qty)
	}
	if player.Inv.IsOverWeight(addWeight, world.PlayerMaxWeight(player)) {
		handler.SendServerMessage(sess, 82)
		return
	}
	if s.deps.ItemCreate == nil {
		return
	}

	adenaItem := player.Inv.FindByItemID(world.AdenaItemID)
	if adenaItem != nil {
		adenaItem.Count -= int32(totalPayment)
		if adenaItem.Count <= 0 {
			player.Inv.RemoveItem(adenaItem.ObjectID, 0)
			handler.SendRemoveInventoryItem(sess, adenaItem.ObjectID)
		} else {
			handler.SendItemCountUpdate(sess, adenaItem)
		}
	}

	// 分配稅金到各城堡寶庫（Java: L1Shop.payCastleTax/payDiadTax）
	if s.deps.Castle != nil && totalTax > 0 {
		// 城堡稅分配
		netCastleTax := castleTax - nationalTax // 城堡實得 = 城堡稅 - 國稅
		// 特殊：阿頓(7) 和 迪亞得(8) 的國稅併入城堡稅
		if castleID == 7 || castleID == 8 {
			netCastleTax = castleTax
			nationalTax = 0
		}
		if castleID > 0 && netCastleTax > 0 {
			s.deps.Castle.AddPublicMoney(castleID, netCastleTax)
		}
		// 國稅入阿頓（城堡 #7）
		if nationalTax > 0 {
			s.deps.Castle.AddPublicMoney(7, nationalTax)
		}
		// 戰爭稅中的迪亞德部分入迪亞得（城堡 #8）
		if diadTax > 0 {
			s.deps.Castle.AddPublicMoney(8, diadTax)
		}
	}

	if s.deps.Town != nil && npc != nil {
		s.deps.Town.AddSales(npc.NpcID, totalCost)
	}

	// 透過共用 ItemCreate 給予物品。
	for _, ri := range resolved {
		if _, ok := s.deps.ItemCreate.GiveItem(sess, player, ri.itemID, ri.qty); !ok {
			return
		}
		if s.deps.Race != nil {
			s.deps.Race.RecordBet(ri.itemID, ri.qty)
		}
	}

	if totalTax > 0 {
		s.deps.Log.Info(fmt.Sprintf("商店購買完成  角色=%s  花費=%d  稅金=%d  城堡=%d", player.Name, totalPayment, totalTax, castleID))
	} else {
		s.deps.Log.Info(fmt.Sprintf("商店購買完成  角色=%s  花費=%d  數量=%d", player.Name, totalCost, len(resolved)))
	}
}

// SellToNpc 處理玩家向 NPC 販賣物品：移除物品、給金幣、發封包。
func (s *ShopSystem) SellToNpc(sess *net.Session, r *packet.Reader, count int, player *world.PlayerInfo, shop *data.Shop) {
	if count <= 0 || count > 100 {
		return
	}

	type sellOrder struct {
		objectID int32
		qty      int32
	}
	orders := make([]sellOrder, 0, count)
	for i := 0; i < count; i++ {
		objID := r.ReadD()
		qty := r.ReadD()
		if qty <= 0 {
			qty = 1
		}
		orders = append(orders, sellOrder{objectID: objID, qty: qty})
	}
	if s.deps.ItemCreate == nil {
		return
	}

	var totalEarned int64

	for _, o := range orders {
		invItem := player.Inv.FindByObjectID(o.objectID)
		// 裝備中與封印的道具不收（Java: L1Shop）
		if invItem == nil || invItem.Equipped || invItem.Bless >= 128 {
			continue
		}
		if refuseItemInUse(s.deps.World, sess, player.CharID, invItem.ObjectID) {
			continue
		}

		purchPrice, found := handler.PurchasePrice(shop, invItem.ItemID, s.deps)
		if !found {
			continue
		}

		sellQty := o.qty
		if sellQty > invItem.Count {
			sellQty = invItem.Count
		}

		earned := int64(purchPrice) * int64(sellQty)
		// 收入放不下就停手，道具留在身上
		if !player.Inv.StackFits(world.AdenaItemID, totalEarned+earned) {
			handler.SendServerMessageArgs(sess, 904, "2000000000")
			break
		}
		totalEarned += earned

		removed := player.Inv.RemoveItem(invItem.ObjectID, sellQty)
		if removed {
			handler.SendRemoveInventoryItem(sess, invItem.ObjectID)
		} else {
			handler.SendItemCountUpdate(sess, invItem)
		}
	}

	if totalEarned > 0 {
		if _, ok := s.deps.ItemCreate.GiveItem(sess, player, world.AdenaItemID, int32(totalEarned)); !ok {
			return
		}
	}

	s.deps.Log.Info(fmt.Sprintf("商店販賣完成  角色=%s  收入=%d  筆數=%d", player.Name, totalEarned, count))
}

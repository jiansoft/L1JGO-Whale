package system

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// WarehouseSystem 負責倉庫業務邏輯（存入/領出、DB 操作、血盟鎖定）。
// 實作 handler.WarehouseManager 介面。
type WarehouseSystem struct {
	deps *handler.Deps
}

// NewWarehouseSystem 建立倉庫系統。
func NewWarehouseSystem(deps *handler.Deps) *WarehouseSystem {
	return &WarehouseSystem{deps: deps}
}

// OpenWarehouse 從 DB 載入倉庫物品並發送列表封包。
// 由 NPC 動作 "retrieve"、"retrieve-elven"、"retrieve-char" 呼叫。
func (s *WarehouseSystem) OpenWarehouse(sess *net.Session, player *world.PlayerInfo, npcObjID int32, whType int16) {
	if err := s.loadWarehouseCache(sess, player, whType); err != nil {
		s.deps.Log.Error("倉庫載入失敗", zap.Error(err))
		return
	}

	handler.SendWarehouseList(sess, npcObjID, whType, player.WarehouseItems, int32(s.deps.Config.Gameplay.WarehousePersonalFee))

	s.deps.Log.Debug("warehouse opened",
		zap.String("player", player.Name),
		zap.Int16("type", whType),
		zap.Int("items", len(player.WarehouseItems)),
	)
}

// OpenWarehouseDeposit 開啟倉庫存入介面。
// 3.80C 客戶端倉庫視窗內建提取/存入 tab，伺服器發送相同的 S_RetrieveList。
func (s *WarehouseSystem) OpenWarehouseDeposit(sess *net.Session, player *world.PlayerInfo, npcObjID int32, whType int16) {
	s.OpenWarehouse(sess, player, npcObjID, whType)
}

// OpenClanWarehouse 開啟血盟倉庫，含權限驗證與單人使用鎖定。
// Java: S_RetrievePledgeList 建構函數中執行鎖定。
func (s *WarehouseSystem) OpenClanWarehouse(sess *net.Session, player *world.PlayerInfo, npcObjID int32) {
	clan := s.clanWarehouseOf(sess, player)
	if clan == nil {
		return
	}

	// 單人使用鎖定（Java: S_RetrievePledgeList 行 20-28）
	if clan.WarehouseUsingCharID != 0 && clan.WarehouseUsingCharID != player.CharID {
		handler.SendServerMessage(sess, 209) // 血盟倉庫正被他人使用
		return
	}

	if err := s.loadWarehouseCache(sess, player, handler.WhTypeClan); err != nil {
		s.deps.Log.Error("血盟倉庫載入失敗", zap.Error(err))
		return
	}

	// 標記此玩家正在使用
	clan.WarehouseUsingCharID = player.CharID

	handler.SendWarehouseList(sess, npcObjID, handler.WhTypeClan, player.WarehouseItems, int32(s.deps.Config.Gameplay.WarehousePersonalFee))

	s.deps.Log.Debug("clan warehouse opened",
		zap.String("player", player.Name),
		zap.Int32("clan_id", player.ClanID),
		zap.Int("items", len(player.WarehouseItems)),
	)
}

// clanWarehouseOf 回傳玩家有權使用其倉庫的血盟；沒有權限時送出訊息並回傳 nil。
func (s *WarehouseSystem) clanWarehouseOf(sess *net.Session, player *world.PlayerInfo) *world.ClanInfo {
	if player.ClanID == 0 {
		handler.SendServerMessage(sess, 208) // 必須加入血盟
		return nil
	}
	// Java: 禁止 rank=7（一般成員）和 rank=2（聯盟一般）
	if player.ClanRank == world.ClanRankPublic || player.ClanRank == world.ClanRankLeaguePublic {
		handler.SendServerMessage(sess, 728) // 等級不符
		return nil
	}
	clan := s.deps.World.Clans.GetClan(player.ClanID)
	if clan == nil {
		handler.SendServerMessage(sess, 208)
	}
	return clan
}

// allowClanWarehouseOp 檢查血盟倉庫的存取封包。封包不一定經過 OpenClanWarehouse，
// 所以權限與單人使用鎖定要在這裡再驗一次：存入時鎖不可在別人手上；
// 領出的清單是開啟時載入的，必須仍持有當時取得的鎖。
func (s *WarehouseSystem) allowClanWarehouseOp(sess *net.Session, player *world.PlayerInfo, isDeposit bool) bool {
	clan := s.clanWarehouseOf(sess, player)
	if clan == nil {
		s.releaseClanWarehouseLock(player)
		return false
	}
	switch clan.WarehouseUsingCharID {
	case player.CharID:
		return true
	case 0:
		return isDeposit
	default:
		handler.SendServerMessage(sess, 209) // 血盟倉庫正被他人使用
		return false
	}
}

// HandleWarehouseOp 處理倉庫存入/領出操作。
// 由 handler.HandleWarehouseResult 在封包解析後呼叫。
func (s *WarehouseSystem) HandleWarehouseOp(sess *net.Session, r *packet.Reader, resultType byte, count int, player *world.PlayerInfo) {
	whType, isDeposit, ok := handler.ResultTypeToWhType(resultType)
	if !ok {
		return
	}

	// Java: 血盟倉庫 Cancel/ESC 時 count=0，必須立即解除單人鎖定。
	if count == 0 && whType == handler.WhTypeClan {
		s.releaseClanWarehouseLock(player)
		return
	}

	if whType == handler.WhTypeClan {
		if !s.allowClanWarehouseOp(sess, player, isDeposit) {
			return
		}
		// 存入要併進現有堆疊，別的成員可能動過倉庫，清單一律重新載入。
		if isDeposit {
			player.WarehouseItems = nil
		}
	}

	// 3.80C 客戶端的 "storage" 對話框「存放物品」按鈕會直接開啟存入介面，
	// 不經過 NPC 動作（不送 "retrieve"），因此 WarehouseItems 可能尚未載入。
	if player.WarehouseItems == nil {
		if !isDeposit {
			return
		}
		if err := s.loadWarehouseCache(sess, player, whType); err != nil {
			s.deps.Log.Error("倉庫自動載入失敗", zap.Error(err))
			return
		}
	}
	if player.WarehouseType != whType {
		if !isDeposit {
			s.deps.Log.Debug("warehouse type mismatch",
				zap.Int16("expected", player.WarehouseType),
				zap.Int16("got", whType),
			)
			return
		}
		if err := s.loadWarehouseCache(sess, player, whType); err != nil {
			s.deps.Log.Error("倉庫重新載入失敗", zap.Error(err))
			return
		}
	}

	if isDeposit {
		s.handleWarehouseDeposit(sess, r, count, player, whType)
		s.deps.ItemFlow.Record(player, reasonDeposit, warehouseLabel(whType))
	} else {
		s.handleWarehouseWithdraw(sess, r, count, player, whType)
		s.deps.ItemFlow.Record(player, reasonWithdraw, warehouseLabel(whType))
	}

	// 血盟倉庫操作完成後解除鎖定（Java: clan.setWarehouseUsingChar(0)）
	if whType == handler.WhTypeClan {
		s.releaseClanWarehouseLock(player)
	}
}

// warehouseLabel 是道具流向紀錄裡的倉庫名稱。
func warehouseLabel(whType int16) string {
	switch whType {
	case handler.WhTypeClan:
		return "血盟倉庫"
	case handler.WhTypeElf:
		return "精靈倉庫"
	default:
		return "個人倉庫"
	}
}

// SendClanWarehouseHistory 發送血盟倉庫歷史記錄。
// Java: S_PledgeWarehouseHistory — opcode=S_OPCODE_EVENT(250), subtype=117
func (s *WarehouseSystem) SendClanWarehouseHistory(sess *net.Session, clanID int32) {
	ctx := context.Background()
	entries, err := s.deps.WarehouseRepo.LoadClanWarehouseHistory(ctx, clanID)
	if err != nil {
		s.deps.Log.Error("血盟倉庫歷史載入失敗", zap.Error(err))
		return
	}

	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(117) // S_PacketBox.HTML_CLAN_WARHOUSE_RECORD
	w.WriteD(int32(len(entries)))
	for _, e := range entries {
		w.WriteS(e.CharName)
		w.WriteC(byte(e.Type)) // 0=存入, 1=領出
		w.WriteS(e.ItemName)
		w.WriteD(e.ItemCount)
		w.WriteD(e.MinutesAgo) // 距今幾分鐘
	}
	sess.Send(w.Bytes())
}

// ========================================================================
//  內部函式
// ========================================================================

// loadWarehouseCache 從 DB 載入倉庫物品並填充玩家快取。
func (s *WarehouseSystem) loadWarehouseCache(sess *net.Session, player *world.PlayerInfo, whType int16) error {
	ctx := context.Background()

	var items []persist.WarehouseItem
	var err error
	switch whType {
	case handler.WhTypeCharacter:
		items, err = s.deps.WarehouseRepo.LoadByCharName(ctx, player.Name, whType)
	case handler.WhTypeClan:
		items, err = s.deps.WarehouseRepo.Load(ctx, player.ClanName, whType)
	default: // Personal, Elf
		items, err = s.deps.WarehouseRepo.Load(ctx, sess.AccountName, whType)
	}
	if err != nil {
		return err
	}

	player.WarehouseItems = make([]*world.WarehouseCache, 0, len(items))
	player.WarehouseType = whType

	for _, it := range items {
		player.WarehouseItems = append(player.WarehouseItems, warehouseCacheFromPersistItem(it, s.deps.Items.Get(it.ItemID)))
	}
	return nil
}

func warehouseItemFromInvItem(accountName, charName string, whType int16, invItem *world.InvItem, qty int32) persist.WarehouseItem {
	itemObjID := invItem.ObjectID
	if qty < invItem.Count {
		itemObjID = world.NextItemObjID()
	}

	return persist.WarehouseItem{
		AccountName:      accountName,
		CharName:         charName,
		WhType:           whType,
		ItemObjID:        itemObjID,
		ItemID:           invItem.ItemID,
		Count:            qty,
		EnchantLvl:       int16(invItem.EnchantLvl),
		Bless:            int16(invItem.Bless),
		Identified:       invItem.Identified,
		ChargeCount:      invItem.ChargeCount,
		Durability:       int16(invItem.Durability),
		AttrEnchantKind:  int16(invItem.AttrEnchantKind),
		AttrEnchantLevel: int16(invItem.AttrEnchantLevel),
		AccBonus:         invItem.Acc.Slice(),
		InnKeyID:         invItem.InnKeyID,
		InnNpcID:         invItem.InnNpcID,
		InnHall:          invItem.InnHall,
		InnDueTime:       invItem.InnDueTime,
		LastUsedAt:       invItem.LastUsedAt,
		RemainTime:       invItem.RemainTime,
	}
}

func warehouseCacheFromPersistItem(it persist.WarehouseItem, itemInfo *data.ItemInfo) *world.WarehouseCache {
	name := fmt.Sprintf("item#%d", it.ItemID)
	invGfx := int32(0)
	weight := int32(0)
	stackable := false
	var useType byte
	if itemInfo != nil {
		name = itemInfo.Name
		invGfx = itemInfo.InvGfx
		weight = itemInfo.Weight
		stackable = itemInfo.Stackable || it.ItemID == world.AdenaItemID
		useType = itemInfo.UseTypeID
	}

	tempObjID := it.ItemObjID
	if tempObjID == 0 {
		tempObjID = world.NextItemObjID()
	}

	return &world.WarehouseCache{
		TempObjID:        tempObjID,
		DbID:             it.ID,
		ItemID:           it.ItemID,
		Count:            it.Count,
		EnchantLvl:       it.EnchantLvl,
		Bless:            it.Bless,
		Stackable:        stackable,
		Identified:       it.Identified,
		UseType:          useType,
		ChargeCount:      it.ChargeCount,
		Durability:       int8(it.Durability),
		AttrEnchantKind:  int8(it.AttrEnchantKind),
		AttrEnchantLevel: int8(it.AttrEnchantLevel),
		Acc:              world.AccessoryBonusFrom(it.AccBonus),
		InnKeyID:         it.InnKeyID,
		InnNpcID:         it.InnNpcID,
		InnHall:          it.InnHall,
		InnDueTime:       it.InnDueTime,
		LastUsedAt:       it.LastUsedAt,
		RemainTime:       it.RemainTime,
		Name:             name,
		InvGfx:           invGfx,
		Weight:           weight,
	}
}

func copyWarehouseCacheState(dst *world.InvItem, wc *world.WarehouseCache) {
	if dst == nil || wc == nil {
		return
	}
	dst.EnchantLvl = int8(wc.EnchantLvl)
	dst.Bless = byte(wc.Bless)
	dst.Identified = wc.Identified
	dst.UseType = wc.UseType
	dst.ChargeCount = wc.ChargeCount
	dst.Durability = wc.Durability
	dst.AttrEnchantKind = wc.AttrEnchantKind
	dst.AttrEnchantLevel = wc.AttrEnchantLevel
	dst.Acc = wc.Acc
	dst.InnKeyID = wc.InnKeyID
	dst.InnNpcID = wc.InnNpcID
	dst.InnHall = wc.InnHall
	dst.InnDueTime = wc.InnDueTime
	dst.LastUsedAt = wc.LastUsedAt
	dst.RemainTime = wc.RemainTime
}

// warehouseLimit 回傳倉庫最多能放幾種道具，0 代表不限制。
func (s *WarehouseSystem) warehouseLimit(whType int16) int {
	if whType == handler.WhTypeClan {
		return s.deps.Config.Gameplay.WarehouseClanLimit
	}
	return s.deps.Config.Gameplay.WarehousePersonalLimit
}

// handleWarehouseDeposit 將物品從玩家背包移至倉庫。
func (s *WarehouseSystem) handleWarehouseDeposit(sess *net.Session, r *packet.Reader, count int, player *world.PlayerInfo, whType int16) {
	if count <= 0 || count > 100 {
		return
	}

	type depositOrder struct {
		objectID int32
		qty      int32
	}
	orders := make([]depositOrder, 0, count)
	for i := 0; i < count; i++ {
		objID := r.ReadD()
		qty := r.ReadD()
		if qty <= 0 {
			qty = 1
		}
		orders = append(orders, depositOrder{objectID: objID, qty: qty})
	}

	// 決定 DB 存入的 account_name 鍵
	dbAccountName := sess.AccountName
	if whType == handler.WhTypeClan {
		dbAccountName = player.ClanName
	}

	ctx := context.Background()

nextOrder:
	for _, o := range orders {
		invItem := player.Inv.FindByObjectID(o.objectID)
		if invItem == nil || invItem.Equipped {
			continue
		}
		if refuseItemInUse(s.deps.World, sess, player.CharID, o.objectID) {
			continue
		}

		qty := o.qty
		if qty > invItem.Count {
			qty = invItem.Count
		}

		itemInfo := s.deps.Items.Get(invItem.ItemID)
		// 不可交易的道具只能放角色專屬倉庫，其他倉庫都能轉給別的角色；血盟倉庫也不收封印的（l1j-tw C_Result）
		untradeable := itemInfo != nil && !itemInfo.Tradeable
		if whType != handler.WhTypeCharacter && untradeable || whType == handler.WhTypeClan && invItem.Bless >= 128 {
			handler.SendServerMessageArgs(sess, 210, invItem.Name) // %0無法丟棄或轉讓給他人。
			continue
		}
		stackable := false
		var useType byte
		itemName := invItem.Name
		if itemInfo != nil {
			stackable = itemInfo.Stackable || invItem.ItemID == world.AdenaItemID
			useType = itemInfo.UseTypeID
			itemName = itemInfo.Name
		}

		if stackable {
			i := slices.IndexFunc(player.WarehouseItems, func(wc *world.WarehouseCache) bool { return wc.ItemID == invItem.ItemID })
			if i >= 0 && int64(player.WarehouseItems[i].Count)+int64(qty) > int64(world.MaxStackCount) {
				sendStackLimit(sess)
				continue
			}
		}

		// 檢查倉庫中是否已有同種可堆疊物品
		if stackable {
			if i := slices.IndexFunc(player.WarehouseItems, func(wc *world.WarehouseCache) bool { return wc.ItemID == invItem.ItemID }); i >= 0 {
				wc := player.WarehouseItems[i]
				// 先扣記憶體背包，交易內寫入的就是存入後的背包；失敗時還原。
				removed, undo := takeFromInventory(player.Inv, invItem, qty)
				if err := s.deps.WarehouseRepo.AddToStackWithInventory(ctx, wc.DbID, qty, inventorySnapshot(s.deps.World, player)); err != nil {
					undo()
					s.deps.Log.Error("倉庫堆疊新增失敗", zap.Error(err))
					// 不可退回新增一列，否則同一道具分成兩疊
					continue nextOrder
				}
				wc.Count += qty
				if removed {
					handler.SendRemoveInventoryItem(sess, o.objectID)
				} else {
					handler.SendItemCountUpdate(sess, invItem)
				}
				if whType == handler.WhTypeClan {
					_ = s.deps.WarehouseRepo.InsertClanWarehouseHistory(
						ctx, player.ClanID, player.Name, 0, itemName, qty)
				}
				continue
			}
		}

		// 沒有同種道具可以疊時才會多佔一格（Java: L1Inventory.checkAddItemToWarehouse）
		if limit := s.warehouseLimit(whType); limit > 0 && len(player.WarehouseItems) >= limit {
			handler.SendServerMessage(sess, 75) // 沒有多餘的空間可以儲存。
			break
		}

		// 新增倉庫物品
		whItem := warehouseItemFromInvItem(dbAccountName, player.Name, whType, invItem, qty)

		removed, undo := takeFromInventory(player.Inv, invItem, qty)
		dbID, err := s.deps.WarehouseRepo.DepositWithInventory(ctx, whItem, inventorySnapshot(s.deps.World, player))
		if err != nil {
			undo()
			s.deps.Log.Error("倉庫存入失敗", zap.Error(err))
			continue
		}

		if removed {
			handler.SendRemoveInventoryItem(sess, o.objectID)
		} else {
			handler.SendItemCountUpdate(sess, invItem)
		}

		// 新增到本地快取
		invGfx := invItem.InvGfx
		weight := invItem.Weight
		if itemInfo != nil {
			invGfx = itemInfo.InvGfx
			weight = itemInfo.Weight
		}

		whItem.ID = dbID
		wc := warehouseCacheFromPersistItem(whItem, itemInfo)
		wc.Stackable = stackable
		wc.Name = itemName
		wc.InvGfx = invGfx
		wc.Weight = weight
		wc.UseType = useType
		player.WarehouseItems = append(player.WarehouseItems, wc)

		if whType == handler.WhTypeClan {
			_ = s.deps.WarehouseRepo.InsertClanWarehouseHistory(
				ctx, player.ClanID, player.Name, 0, itemName, qty)
		}
	}

	handler.SendWeightUpdate(sess, player)

	s.deps.Log.Debug("warehouse deposit",
		zap.String("player", player.Name),
		zap.Int16("wh_type", whType),
		zap.Int("items", count),
	)
}

// handleWarehouseWithdraw 將物品從倉庫移至玩家背包。
func (s *WarehouseSystem) handleWarehouseWithdraw(sess *net.Session, r *packet.Reader, count int, player *world.PlayerInfo, whType int16) {
	if count <= 0 || count > 100 {
		return
	}

	type withdrawOrder struct {
		objectID int32
		qty      int32
	}
	orders := make([]withdrawOrder, 0, count)
	for i := 0; i < count; i++ {
		objID := r.ReadD()
		qty := r.ReadD()
		if qty <= 0 {
			qty = 1
		}
		orders = append(orders, withdrawOrder{objectID: objID, qty: qty})
	}

	if len(orders) == 0 {
		return
	}

	// 每領一種道具收一次手續費（l1j-tw C_Result），和道具在同一個交易內寫入，失敗就還原。
	const mithrilItemID = 40494
	feeItemID, fee := int32(world.AdenaItemID), int32(s.deps.Config.Gameplay.WarehousePersonalFee)
	if whType == handler.WhTypeElf {
		feeItemID, fee = mithrilItemID, int32(s.deps.Config.Gameplay.WarehouseElfFee)
	}

	ctx := context.Background()
	var transferred int

	for _, o := range orders {
		var wc *world.WarehouseCache
		var wcIndex int
		for i, w := range player.WarehouseItems {
			if w.TempObjID == o.objectID {
				wc = w
				wcIndex = i
				break
			}
		}
		if wc == nil {
			continue
		}

		qty := o.qty
		if qty > wc.Count {
			qty = wc.Count
		}

		if !player.Inv.HasRoom(wc.ItemID, wc.Stackable) {
			handler.SendServerMessage(sess, 263)
			break
		}
		if !canCarry(player, &world.InvItem{ItemID: wc.ItemID, Count: qty, Weight: wc.Weight, Stackable: wc.Stackable}) {
			handler.SendServerMessage(sess, 270) // 你攜帶的物品過重，無法交易。
			break
		}

		if wc.Stackable && !player.Inv.StackFits(wc.ItemID, int64(qty)) {
			sendStackLimit(sess)
			continue
		}

		// 先改記憶體背包（收費、放入道具），交易內寫入的就是取出後的背包；失敗時全部還原。
		var feeItem *world.InvItem
		feeRemoved, undoFee := false, func() {}
		if fee > 0 {
			feeItem = player.Inv.FindByItemID(feeItemID)
			if feeItem == nil || feeItem.Count < fee {
				sendFeeShortage(sess, whType)
				break
			}
			feeRemoved, undoFee = takeFromInventory(player.Inv, feeItem, fee)
		}
		item, wasExisting, undoAdd := putIntoInventory(player.Inv, wc, qty)

		fullyRemoved, err := s.deps.WarehouseRepo.WithdrawWithInventory(ctx, wc.DbID, qty, inventorySnapshot(s.deps.World, player))
		if err != nil {
			undoAdd()
			undoFee()
			s.deps.Log.Error("倉庫取出失敗", zap.Error(err))
			continue
		}

		if fullyRemoved || qty >= wc.Count {
			player.WarehouseItems = append(player.WarehouseItems[:wcIndex], player.WarehouseItems[wcIndex+1:]...)
		} else {
			wc.Count -= qty
		}

		if feeRemoved {
			handler.SendRemoveInventoryItem(sess, feeItem.ObjectID)
		} else if feeItem != nil {
			handler.SendItemCountUpdate(sess, feeItem)
		}
		if wasExisting {
			handler.SendItemCountUpdate(sess, item)
		} else {
			handler.SendAddItem(sess, item)
		}

		if whType == handler.WhTypeClan {
			_ = s.deps.WarehouseRepo.InsertClanWarehouseHistory(
				ctx, player.ClanID, player.Name, 1, wc.Name, qty)
		}

		transferred++
	}

	handler.SendWeightUpdate(sess, player)

	s.deps.Log.Debug("warehouse withdraw",
		zap.String("player", player.Name),
		zap.Int16("wh_type", whType),
		zap.Int("transferred", transferred),
	)
}

// sendFeeShortage 通知付不起領取的手續費：妖精倉庫收純粹的米索莉塊，其他收金幣。
func sendFeeShortage(sess *net.Session, whType int16) {
	if whType == handler.WhTypeElf {
		handler.SendServerMessageArgs(sess, 337, "$767") // %0不足。
		return
	}
	handler.SendServerMessage(sess, 189) // 金幣不足。
}

// releaseClanWarehouseLock 解除血盟倉庫單人使用鎖定。
func (s *WarehouseSystem) releaseClanWarehouseLock(player *world.PlayerInfo) {
	if player.ClanID == 0 {
		return
	}
	clan := s.deps.World.Clans.GetClan(player.ClanID)
	if clan != nil && clan.WarehouseUsingCharID == player.CharID {
		clan.WarehouseUsingCharID = 0
	}
}

// inventorySnapshot 回傳要和倉庫等異動一起寫入的整份背包（含寵物身上與交易中的道具，
// 否則整份重寫會把它們從資料庫刪掉）。
func inventorySnapshot(ws *world.State, p *world.PlayerInfo) persist.InventorySnapshot {
	return persist.InventorySnapshot{CharID: p.CharID, Inv: ws.InventoryForSave(p), Equip: &p.Equip}
}

// saveInventoriesNow 立即把這些角色的背包寫進資料庫（同一個交易）。道具離開背包、別人可能拿到之前呼叫，
// 存檔失敗就取消動作，避免當機後用舊存檔重放造成複製。
func saveInventoriesNow(deps *handler.Deps, players ...*world.PlayerInfo) error {
	if deps.ItemRepo == nil {
		return nil
	}
	snaps := make([]persist.InventorySnapshot, 0, len(players))
	for _, p := range players {
		snaps = append(snaps, inventorySnapshot(deps.World, p))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return deps.ItemRepo.SaveInventories(ctx, snaps...)
}

// takeFromInventory 從記憶體背包扣除 qty 個（數量不足或不可堆疊時整格移除），
// 回傳是否整格移除與還原函式。
func takeFromInventory(inv *world.Inventory, item *world.InvItem, qty int32) (removed bool, undo func()) {
	before := item.Count
	idx := slices.Index(inv.Items, item)
	removed = inv.RemoveItem(item.ObjectID, qty)
	return removed, func() {
		item.Count = before
		if removed && idx >= 0 {
			inv.Items = slices.Insert(inv.Items, min(idx, len(inv.Items)), item)
		}
	}
}

// putIntoInventory 把倉庫道具放進記憶體背包（可堆疊時併入既有堆疊），
// 回傳背包中的道具、是否併入既有堆疊與還原函式。
func putIntoInventory(inv *world.Inventory, wc *world.WarehouseCache, qty int32) (item *world.InvItem, merged bool, undo func()) {
	existing := inv.FindByItemID(wc.ItemID)
	merged = existing != nil && wc.Stackable
	var before world.InvItem
	if merged {
		before = *existing
	}
	objID := int32(0)
	if !wc.Stackable {
		objID = wc.TempObjID
	}
	item = inv.AddItemWithID(objID, wc.ItemID, qty, wc.Name, wc.InvGfx, wc.Weight, wc.Stackable, byte(wc.Bless))
	copyWarehouseCacheState(item, wc)
	return item, merged, func() {
		if merged {
			*item = before
			return
		}
		if i := slices.Index(inv.Items, item); i >= 0 {
			inv.Items = slices.Delete(inv.Items, i, i+1)
		}
	}
}

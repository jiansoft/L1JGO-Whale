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

// warehouseOrder 是客戶端要搬的一樣道具。
type warehouseOrder struct{ objectID, qty int32 }

func readWarehouseOrders(r *packet.Reader, count int) []warehouseOrder {
	if count <= 0 || count > 100 {
		return nil
	}
	orders := make([]warehouseOrder, count)
	for i := range orders {
		orders[i] = warehouseOrder{objectID: r.ReadD(), qty: max(r.ReadD(), 1)}
	}
	return orders
}

// warehouseVisit 是正在進行的一次存取：先在記憶體裡把整批搬好，最後用一個交易寫進資料庫，寫不進去就全部還原。
type warehouseVisit struct {
	persist.WarehouseVisit
	rows    []*world.WarehouseCache // 每一項異動是倉庫裡的哪一格
	undo    []func()
	changed []*world.InvItem // 背包裡有變動的道具，寫進去之後才告訴客戶端
	added   []*world.InvItem // 其中原本沒有的
}

func newWarehouseVisit(player *world.PlayerInfo, whType int16, histType int) *warehouseVisit {
	v := &warehouseVisit{}
	v.CharName, v.Type = player.Name, histType
	if whType == handler.WhTypeClan {
		v.ClanID = player.ClanID
	}
	// 清單會增減，還原時整份換回去
	listed := slices.Clone(player.WarehouseItems)
	v.undo = append(v.undo, func() { player.WarehouseItems = listed })
	return v
}

// touch 記下背包裡的這樣道具有變動。
func (v *warehouseVisit) touch(it *world.InvItem) {
	if !slices.Contains(v.changed, it) {
		v.changed = append(v.changed, it)
	}
}

// shift 讓倉庫的這一格增加 delta 個，負的是領出。
func (v *warehouseVisit) shift(wc *world.WarehouseCache, delta int32) {
	wc.Count += delta
	v.undo = append(v.undo, func() { wc.Count -= delta })
	if i := slices.Index(v.rows, wc); i >= 0 && wc.DbID == 0 { // 這次才新增的一格，還沒寫進資料庫
		v.Moves[i].Item.Count += delta
		return
	}
	v.rows, v.Moves = append(v.rows, wc), append(v.Moves, persist.WarehouseMove{RowID: wc.DbID, Delta: delta})
}

// note 記下搬了什麼，血盟倉庫的歷史會用到。
func (v *warehouseVisit) note(name string, qty int32) {
	v.Notes = append(v.Notes, persist.WarehouseNote{ItemName: name, Count: qty})
}

// finishVisit 把這次的異動寫進資料庫並告訴客戶端；寫不進去就照相反的順序全部還原，當作沒有存取過。
func (s *WarehouseSystem) finishVisit(sess *net.Session, player *world.PlayerInfo, v *warehouseVisit) {
	if len(v.Moves) == 0 {
		return
	}
	v.Snap = inventorySnapshot(s.deps.World, player)
	if err := s.deps.WarehouseRepo.Move(context.Background(), &v.WarehouseVisit); err != nil {
		for _, undo := range slices.Backward(v.undo) {
			undo()
		}
		s.deps.Log.Error("倉庫存取失敗", zap.String("player", player.Name), zap.Int("items", len(v.Moves)), zap.Error(err))
		return
	}
	for i, wc := range v.rows {
		wc.DbID = v.Moves[i].RowID
	}
	for _, it := range v.changed {
		held, added := slices.Contains(player.Inv.Items, it), slices.Contains(v.added, it)
		switch {
		case held && added:
			handler.SendAddItem(sess, it)
		case held:
			handler.SendItemCountUpdate(sess, it)
		case !added:
			handler.SendRemoveInventoryItem(sess, it.ObjectID)
		}
	}
}

// handleWarehouseDeposit 將物品從玩家背包移至倉庫。
func (s *WarehouseSystem) handleWarehouseDeposit(sess *net.Session, r *packet.Reader, count int, player *world.PlayerInfo, whType int16) {
	// 決定 DB 存入的 account_name 鍵
	dbAccountName := sess.AccountName
	if whType == handler.WhTypeClan {
		dbAccountName = player.ClanName
	}

	v := newWarehouseVisit(player, whType, 0)
	for _, o := range readWarehouseOrders(r, count) {
		invItem := player.Inv.FindByObjectID(o.objectID)
		if invItem == nil || invItem.Equipped {
			continue
		}
		if refuseItemInUse(s.deps.World, sess, player.CharID, o.objectID) {
			continue
		}

		qty := min(o.qty, invItem.Count)

		itemInfo := s.deps.Items.Get(invItem.ItemID)
		// 不可交易的道具只能放角色專屬倉庫，其他倉庫都能轉給別的角色；血盟倉庫也不收封印的（l1j-tw C_Result）
		untradeable := itemInfo != nil && !itemInfo.Tradeable
		if whType != handler.WhTypeCharacter && untradeable || whType == handler.WhTypeClan && invItem.Bless >= 128 {
			handler.SendServerMessageArgs(sess, 210, invItem.Name) // %0無法丟棄或轉讓給他人。
			continue
		}
		stackable, itemName := false, invItem.Name
		if itemInfo != nil {
			stackable, itemName = itemInfo.Stackable || invItem.ItemID == world.AdenaItemID, itemInfo.Name
		}

		// 倉庫中已有同種可堆疊物品時併成一疊
		pile := -1
		if stackable {
			pile = slices.IndexFunc(player.WarehouseItems, func(wc *world.WarehouseCache) bool { return wc.ItemID == invItem.ItemID })
		}
		if pile >= 0 {
			wc := player.WarehouseItems[pile]
			if int64(wc.Count)+int64(qty) > int64(world.MaxStackCount) {
				sendStackLimit(sess)
				continue
			}
			v.shift(wc, qty)
		} else {
			// 沒有同種道具可以疊時才會多佔一格（Java: L1Inventory.checkAddItemToWarehouse）
			if limit := s.warehouseLimit(whType); limit > 0 && len(player.WarehouseItems) >= limit {
				handler.SendServerMessage(sess, 75) // 沒有多餘的空間可以儲存。
				break
			}
			whItem := warehouseItemFromInvItem(dbAccountName, player.Name, whType, invItem, qty)
			wc := warehouseCacheFromPersistItem(whItem, itemInfo)
			wc.Name, wc.InvGfx, wc.Weight = itemName, invItem.InvGfx, invItem.Weight
			player.WarehouseItems = append(player.WarehouseItems, wc)
			v.rows, v.Moves = append(v.rows, wc), append(v.Moves, persist.WarehouseMove{Item: whItem})
		}
		_, undo := takeFromInventory(player.Inv, invItem, qty)
		v.undo = append(v.undo, undo)
		v.touch(invItem)
		v.note(itemName, qty)
	}
	s.finishVisit(sess, player, v)
	handler.SendWeightUpdate(sess, player)

	s.deps.Log.Debug("warehouse deposit",
		zap.String("player", player.Name),
		zap.Int16("wh_type", whType),
		zap.Int("items", count),
	)
}

// handleWarehouseWithdraw 將物品從倉庫移至玩家背包。
func (s *WarehouseSystem) handleWarehouseWithdraw(sess *net.Session, r *packet.Reader, count int, player *world.PlayerInfo, whType int16) {
	// 每領一種道具收一次手續費（l1j-tw C_Result），和道具在同一個交易內寫入，失敗就還原。
	const mithrilItemID = 40494
	feeItemID, fee := int32(world.AdenaItemID), int32(s.deps.Config.Gameplay.WarehousePersonalFee)
	if whType == handler.WhTypeElf {
		feeItemID, fee = mithrilItemID, int32(s.deps.Config.Gameplay.WarehouseElfFee)
	}

	v := newWarehouseVisit(player, whType, 1)
	for _, o := range readWarehouseOrders(r, count) {
		i := slices.IndexFunc(player.WarehouseItems, func(wc *world.WarehouseCache) bool { return wc.TempObjID == o.objectID })
		if i < 0 {
			continue
		}
		wc := player.WarehouseItems[i]
		qty := min(o.qty, wc.Count)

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

		if fee > 0 {
			feeItem := player.Inv.FindByItemID(feeItemID)
			if feeItem == nil || feeItem.Count < fee {
				sendFeeShortage(sess, whType)
				break
			}
			_, undo := takeFromInventory(player.Inv, feeItem, fee)
			v.undo = append(v.undo, undo)
			v.touch(feeItem)
		}
		item, merged, undo := putIntoInventory(player.Inv, wc, qty)
		v.undo = append(v.undo, undo)
		v.touch(item)
		if !merged {
			v.added = append(v.added, item)
		}
		v.shift(wc, -qty)
		if wc.Count == 0 {
			player.WarehouseItems = slices.Delete(player.WarehouseItems, i, i+1)
		}
		v.note(wc.Name, qty)
	}
	s.finishVisit(sess, player, v)
	handler.SendWeightUpdate(sess, player)

	s.deps.Log.Debug("warehouse withdraw",
		zap.String("player", player.Name),
		zap.Int16("wh_type", whType),
		zap.Int("transferred", len(v.Moves)),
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

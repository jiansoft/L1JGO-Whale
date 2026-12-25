package system

import (
	"context"
	"strconv"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 拍賣結算間隔（每 5 分鐘 = 1500 ticks @ 200ms/tick）
const auctionSettleTicks = 1500

// AuctionSystem 血盟小屋拍賣系統。
// Phase 3 System：記憶體快取 + 出價 + 定時結算。
type AuctionSystem struct {
	deps    *handler.Deps
	ws      *world.State
	repo    *persist.AuctionRepo
	log     *zap.Logger
	elapsed int

	// 記憶體快取：houseID → entry
	entries map[int32]*persist.AuctionEntry
}

// NewAuctionSystem 建構拍賣系統（啟動時從 DB 載入所有拍賣記錄）。
func NewAuctionSystem(ws *world.State, deps *handler.Deps, repo *persist.AuctionRepo) *AuctionSystem {
	s := &AuctionSystem{
		deps:    deps,
		ws:      ws,
		repo:    repo,
		log:     deps.Log,
		entries: make(map[int32]*persist.AuctionEntry),
	}

	// 載入所有拍賣記錄到記憶體
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	list, err := repo.LoadAll(ctx)
	if err != nil {
		deps.Log.Error("載入拍賣資料失敗", zap.Error(err))
		return s
	}
	for i := range list {
		e := list[i]
		s.entries[e.HouseID] = &e
	}
	deps.Log.Info("拍賣資料載入完成", zap.Int("筆數", len(s.entries)))
	return s
}

func (s *AuctionSystem) Phase() coresys.Phase { return coresys.PhasePostUpdate }

func (s *AuctionSystem) Update(_ time.Duration) {
	s.elapsed++
	if s.elapsed < auctionSettleTicks {
		return
	}
	s.elapsed = 0
	s.settleExpired()
	s.collectHouseTax(time.Now())
}

// houseTaxBasePrice 是收回的小屋重新拍賣的底價（Java: HouseTaxTimeController.sellHouse）。
const houseTaxBasePrice = 100_000

// taxInterval 是每次繳稅可以延長的時間，0 代表不收稅。
func (s *AuctionSystem) taxInterval() time.Duration {
	if s.deps.HouseRepo == nil || s.deps.Config == nil {
		return 0
	}
	return time.Duration(s.deps.Config.Gameplay.HouseTaxInterval) * 24 * time.Hour
}

// collectHouseTax 收回過期未繳稅的小屋，重新上架拍賣（Java: HouseTaxTimeController）。
func (s *AuctionSystem) collectHouseTax(now time.Time) {
	interval := s.taxInterval()
	if interval <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	due, err := s.deps.HouseRepo.LoadTaxDue(ctx, now)
	if err != nil {
		s.log.Error("載入欠稅小屋失敗", zap.Error(err))
		return
	}
	for _, h := range due {
		entry := &persist.AuctionEntry{
			HouseID: h.HouseID, HouseName: h.HouseName, HouseArea: h.HouseArea, Location: h.Location,
			Deadline: handler.SellHouseDeadline(now), Price: houseTaxBasePrice,
		}
		if err := s.deps.HouseRepo.Foreclose(ctx, entry, entry.Deadline.Add(interval)); err != nil {
			s.log.Error("收回欠稅小屋失敗", zap.Int32("houseID", h.HouseID), zap.Error(err))
			continue
		}
		s.entries[h.HouseID] = entry
		if clan := s.ws.Clans.FindClanByHouse(h.HouseID); clan != nil {
			clan.HasHouse = 0
			s.log.Info("血盟小屋欠稅收回", zap.Int32("houseID", h.HouseID), zap.String("血盟", clan.ClanName))
		}
	}
}

// --- AuctionManager 介面實作 ---

// GetEntriesForTown 取得指定城鎮的拍賣列表（依 NPC 座標過濾）。
func (s *AuctionSystem) GetEntriesForTown(npcX, npcY int32) []*persist.AuctionEntry {
	min, max := handler.TownHouseRange(npcX, npcY)
	if min == 0 && max == 0 {
		return nil
	}
	var result []*persist.AuctionEntry
	for _, e := range s.entries {
		if e.HouseID >= min && e.HouseID <= max {
			result = append(result, e)
		}
	}
	return result
}

// GetEntry 取得指定小屋的拍賣記錄。
func (s *AuctionSystem) GetEntry(houseID int32) *persist.AuctionEntry {
	return s.entries[houseID]
}

// PlaceBid 出價（含 WAL 保護）。
func (s *AuctionSystem) PlaceBid(sess *net.Session, player *world.PlayerInfo, houseID int32, amount int64) bool {
	entry := s.entries[houseID]
	if entry == nil {
		return false
	}

	// 驗證出價金額
	minBid := entry.Price
	if entry.BidderID != 0 {
		minBid = entry.Price + 1
	}
	if amount < minBid {
		handler.SendServerMessage(sess, 524) // "出價金額不足"
		return false
	}
	if amount > 2000000000 {
		amount = 2000000000
	}

	// 已截止、尚未結算的拍賣不再接受出價
	if !time.Now().Before(entry.Deadline) {
		return false
	}

	// 驗證金幣（adena 為 int32，拍賣金額上限 2B 在 int32 範圍內）
	bidAmount := int32(amount)
	adena := player.Inv.FindByItemID(world.AdenaItemID)
	if adena == nil || adena.Count < bidAmount {
		handler.SendServerMessage(sess, 189) // "金幣不足"
		return false
	}

	// 先改記憶體再把「出價＋扣款後背包＋退款」寫進同一個交易；寫入失敗就還原記憶體。
	removed, undoCharge := takeFromInventory(player.Inv, adena, bidAmount)
	var refund *persist.BidRefund
	var prev *world.PlayerInfo
	undoRefund := func() {}
	var refundItem *world.InvItem
	var refundMerged bool
	var info *data.ItemInfo
	if s.deps != nil && s.deps.Items != nil {
		info = s.deps.Items.Get(world.AdenaItemID)
	}
	if entry.BidderID != 0 {
		refund = &persist.BidRefund{CharID: entry.BidderID, Amount: entry.Price}
		if prev = s.ws.GetByCharID(entry.BidderID); prev != nil {
			refundItem, refundMerged, undoRefund = addAdena(prev.Inv, int32(entry.Price), info)
			snap := inventorySnapshot(s.deps.World, prev)
			refund.Online = &snap
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.repo.PlaceBidWithInventory(ctx, houseID, amount, player.Name, player.CharID, entry.BidderID, inventorySnapshot(s.deps.World, player), refund); err != nil {
		undoRefund()
		undoCharge()
		s.log.Error("更新拍賣出價失敗", zap.Int32("house", houseID), zap.Error(err))
		return false
	}

	player.Dirty = true
	if removed {
		handler.SendRemoveInventoryItem(sess, adena.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, adena)
	}
	if prev != nil {
		prev.Dirty = true
		if refundMerged {
			handler.SendItemCountUpdate(prev.Session, refundItem)
		} else {
			handler.SendAddItem(prev.Session, refundItem, info)
			handler.SendWeightUpdate(prev.Session, prev)
		}
		handler.SendServerMsgWithParam(prev.Session, 525, player.Name) // "{0} 出了更高的價錢"
	}

	// 更新記憶體快取
	entry.Price = amount
	entry.Bidder = player.Name
	entry.BidderID = player.CharID

	handler.SendServerMessage(sess, 526) // "出價成功"
	return true
}

// IsAlreadyBidding 檢查玩家是否已在其他拍賣中出價。
func (s *AuctionSystem) IsAlreadyBidding(charName string) bool {
	for _, e := range s.entries {
		if e.Bidder == charName {
			return true
		}
	}
	return false
}

// CreateSale 將小屋上架至拍賣（Java agsell：5 天截止、賣家 = pc）。
// 同一 houseID 已有 entry 時回傳 false。
// WAL 保護：先寫 DB 再加入記憶體快取。
func (s *AuctionSystem) CreateSale(entry *persist.AuctionEntry) bool {
	if entry == nil || entry.HouseID == 0 {
		return false
	}
	if _, exists := s.entries[entry.HouseID]; exists {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.repo.InsertAuction(ctx, entry); err != nil {
		s.log.Error("新增拍賣失敗",
			zap.Int32("houseID", entry.HouseID),
			zap.String("oldOwner", entry.OldOwner),
			zap.Error(err))
		return false
	}
	cached := *entry
	s.entries[entry.HouseID] = &cached
	s.log.Info("上架拍賣",
		zap.Int32("houseID", entry.HouseID),
		zap.String("oldOwner", entry.OldOwner),
		zap.Int64("price", entry.Price),
		zap.Time("deadline", entry.Deadline))
	return true
}

// --- 結算邏輯 ---

// settleExpired 結算所有到期的拍賣。
// Java: AuctionTimeController — 4 種情況：
// 1. 有原屋主 + 有競標者 → 轉讓所有權，原屋主得 price × 0.9
// 2. 無原屋主 + 有競標者 → 直接獲得小屋
// 3. 有原屋主 + 無競標者 → 取消拍賣，小屋歸還原屋主
// 4. 無原屋主 + 無競標者 → 延期 1 天
func (s *AuctionSystem) settleExpired() {
	now := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, entry := range s.entries {
		if now.Before(entry.Deadline) {
			continue
		}

		hasOwner := entry.OldOwnerID != 0
		hasBidder := entry.BidderID != 0

		switch {
		case hasOwner && hasBidder:
			s.settleWithOwnerAndBidder(ctx, entry)
		case !hasOwner && hasBidder:
			s.settleNewOwner(ctx, entry)
		case hasOwner && !hasBidder:
			s.settleCancelAuction(ctx, entry)
		default:
			// 無屋主 + 無競標者 → 延期 1 天
			s.extendDeadline(ctx, entry)
		}
	}
}

// settleWithOwnerAndBidder 有原屋主+有競標者：轉讓所有權。
func (s *AuctionSystem) settleWithOwnerAndBidder(ctx context.Context, entry *persist.AuctionEntry) {
	// 原屋主得 price × 0.9（10% 手續費）
	refund := int64(float64(entry.Price) * 0.9)

	// 先刪紀錄再付款：刪除失敗時紀錄留著下一輪重試，先付款會讓賣家重複收款
	if err := s.repo.DeleteAuction(ctx, entry.HouseID); err != nil {
		s.log.Error("刪除拍賣記錄失敗", zap.Int32("houseID", entry.HouseID), zap.Error(err))
		return
	}
	delete(s.entries, entry.HouseID)

	s.payOwner(ctx, entry.OldOwnerID, entry.OldOwner, refund)
	s.transferHouse(ctx, entry.HouseID, entry.BidderID)
	s.tell(entry.OldOwnerID, msgAuctionSold, strconv.FormatInt(refund, 10))
	s.tell(entry.BidderID, msgAuctionWon, strconv.FormatInt(entry.Price, 10), entry.Bidder)

	s.log.Info("拍賣結標：轉讓",
		zap.Int32("houseID", entry.HouseID),
		zap.String("原屋主", entry.OldOwner),
		zap.String("得標者", entry.Bidder),
		zap.Int64("價格", entry.Price))
}

// settleNewOwner 無原屋主+有競標者：直接獲得小屋。
func (s *AuctionSystem) settleNewOwner(ctx context.Context, entry *persist.AuctionEntry) {
	s.transferHouse(ctx, entry.HouseID, entry.BidderID)

	// 刪除拍賣記錄
	if err := s.repo.DeleteAuction(ctx, entry.HouseID); err != nil {
		s.log.Error("刪除拍賣記錄失敗", zap.Int32("houseID", entry.HouseID), zap.Error(err))
		return
	}
	delete(s.entries, entry.HouseID)
	s.tell(entry.BidderID, msgAuctionWon, strconv.FormatInt(entry.Price, 10), entry.Bidder)

	s.log.Info("拍賣結標：新屋主",
		zap.Int32("houseID", entry.HouseID),
		zap.String("得標者", entry.Bidder),
		zap.Int64("價格", entry.Price))
}

// settleCancelAuction 有原屋主+無競標者：取消拍賣，歸還小屋。
func (s *AuctionSystem) settleCancelAuction(ctx context.Context, entry *persist.AuctionEntry) {
	// 刪除拍賣記錄
	if err := s.repo.DeleteAuction(ctx, entry.HouseID); err != nil {
		s.log.Error("刪除拍賣記錄失敗", zap.Int32("houseID", entry.HouseID), zap.Error(err))
		return
	}
	delete(s.entries, entry.HouseID)
	s.tell(entry.OldOwnerID, msgAuctionUnsold)

	s.log.Info("拍賣取消：無人出價",
		zap.Int32("houseID", entry.HouseID),
		zap.String("原屋主", entry.OldOwner))
}

// 拍賣結果的通知（Java: AuctionTimeController.endAuction）。
const (
	msgAuctionWon    = 524 // 恭喜，你以 %0 金幣得標。
	msgAuctionSold   = 527 // 你的房子賣掉了，扣掉一成手續費後得到 %0 金幣。
	msgAuctionUnsold = 528 // 沒有人出價，房子還給你。
)

// tell 通知在線上的人拍賣結果。
func (s *AuctionSystem) tell(charID int32, msg uint16, args ...string) {
	if p := s.ws.GetByCharID(charID); p != nil {
		handler.SendServerMessageArgs(p.Session, msg, args...)
	}
}

// extendDeadline 無屋主+無競標者：延期 1 天。
func (s *AuctionSystem) extendDeadline(ctx context.Context, entry *persist.AuctionEntry) {
	newDeadline := auctionNextMidnight(time.Now())
	if err := s.repo.UpdateDeadline(ctx, entry.HouseID, newDeadline); err != nil {
		s.log.Error("延期拍賣失敗", zap.Int32("houseID", entry.HouseID), zap.Error(err))
		return
	}
	entry.Deadline = newDeadline
}

// transferHouse 把小屋從原持有血盟移給得標者的血盟，並寫回資料庫。
// 用血盟成員索引查找，得標者離線也適用。
func (s *AuctionSystem) transferHouse(ctx context.Context, houseID, bidderID int32) {
	if old := s.ws.Clans.FindClanByHouse(houseID); old != nil {
		s.setClanHouse(ctx, old, 0)
	}
	if clan := s.ws.Clans.GetClan(s.ws.Clans.GetPlayerClanID(bidderID)); clan != nil {
		s.setClanHouse(ctx, clan, houseID)
	}
	if interval := s.taxInterval(); interval > 0 { // 新屋主從得標起算稅期
		if err := s.deps.HouseRepo.UpdateTaxDeadline(ctx, houseID, time.Now().Add(interval)); err != nil {
			s.log.Error("設定小屋稅期失敗", zap.Int32("houseID", houseID), zap.Error(err))
		}
	}
}

func (s *AuctionSystem) setClanHouse(ctx context.Context, clan *world.ClanInfo, houseID int32) {
	clan.HasHouse = houseID
	if s.deps.ClanRepo == nil {
		return
	}
	if err := s.deps.ClanRepo.UpdateHasHouse(ctx, clan.ClanID, houseID); err != nil {
		s.log.Error("儲存血盟小屋失敗",
			zap.Int32("clanID", clan.ClanID), zap.Int32("houseID", houseID), zap.Error(err))
	}
}

// payOwner 把金幣交給角色；離線者寫進資料庫中的背包。
func (s *AuctionSystem) payOwner(ctx context.Context, charID int32, name string, amount int64) {
	if player := s.ws.GetByName(name); player != nil {
		s.addAdena(player, int32(amount))
		return
	}
	if err := s.repo.RefundOfflineGold(ctx, charID, amount); err != nil {
		s.log.Error("退還離線角色金幣失敗",
			zap.Int32("charID", charID), zap.Int64("amount", amount), zap.Error(err))
	}
}

// auctionNextMidnight 回傳下一個午夜時間。
func auctionNextMidnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, t.Location())
}

// addAdena 給玩家金幣並更新客戶端；身上沒有金幣道具時建立一疊。
// 這是退款與賣屋收入，不檢查背包格數與負重，避免金幣消失。
func (s *AuctionSystem) addAdena(player *world.PlayerInfo, amount int32) {
	player.Dirty = true
	if adena := player.Inv.FindByItemID(world.AdenaItemID); adena != nil {
		adena.Count = world.AddCount(adena.Count, amount)
		handler.SendAdenaUpdate(player.Session, player)
		return
	}
	info := s.deps.Items.Get(world.AdenaItemID)
	name, gfx, weight := "金幣", int32(0), int32(0)
	if info != nil {
		name, gfx, weight = info.Name, info.InvGfx, info.Weight
	}
	adena := player.Inv.AddItem(world.AdenaItemID, amount, name, gfx, weight, true, 1)
	handler.SendAddItem(player.Session, adena, info)
	handler.SendWeightUpdate(player.Session, player)
}

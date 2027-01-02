package system

import (
	"context"
	"fmt"
	"slices"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// CastleSystem 處理城堡管理邏輯（稅率/寶庫/攻城戰排程）。
// 實作 handler.CastleManager 介面。
type CastleSystem struct {
	deps    *handler.Deps
	castles map[int32]*handler.CastleInfo // castle_id → 運行時狀態
	warEnd  map[int32]time.Time           // castle_id → 攻城戰結束時間
	taxed   map[int32]bool                // castle_id → 收了稅，還沒寫進資料庫
	taxWait int                           // 再過幾個 tick 寫入稅收
}

// NewCastleSystem 建立城堡管理系統，從 DB 載入城堡狀態。
func NewCastleSystem(deps *handler.Deps) *CastleSystem {
	s := &CastleSystem{
		deps:    deps,
		castles: make(map[int32]*handler.CastleInfo, 8),
		warEnd:  make(map[int32]time.Time, 8),
		taxed:   make(map[int32]bool, 8),
	}
	s.loadFromDB()
	return s
}

// loadFromDB 從 DB 載入城堡動態狀態。
func (s *CastleSystem) loadFromDB() {
	if s.deps.CastleRepo == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	states, err := s.deps.CastleRepo.LoadAll(ctx)
	if err != nil {
		if s.deps.Log != nil {
			s.deps.Log.Error("載入城堡資料失敗", zap.Error(err))
		}
		return
	}

	for _, st := range states {
		ci := &handler.CastleInfo{
			CastleID:    st.CastleID,
			Name:        st.CastleName,
			TaxRate:     st.TaxRate,
			PublicMoney: st.PublicMoney,
			WarTime:     st.WarTime,
			IsWar:       false,
		}
		s.castles[st.CastleID] = ci
	}

	// 從公會資料反查城主
	s.refreshOwnerClans()

	// 計算攻城戰結束時間（開始時間 + 單場時間）
	for id, ci := range s.castles {
		s.warEnd[id] = ci.WarTime.Add(s.warDuration())
	}
}

// refreshOwnerClans 從 world.ClanManager 中反查各城堡的城主公會。
func (s *CastleSystem) refreshOwnerClans() {
	for _, ci := range s.castles {
		ci.OwnerClanID = 0
	}
	if s.deps.World == nil {
		return
	}
	s.deps.World.Clans.ForEach(func(clan *world.ClanInfo) {
		if clan.HasCastle > 0 {
			if ci, ok := s.castles[int32(clan.HasCastle)]; ok {
				ci.OwnerClanID = clan.ClanID
			}
		}
	})
}

// GetCastle 取得城堡運行時狀態。
func (s *CastleSystem) GetCastle(castleID int32) *handler.CastleInfo {
	return s.castles[castleID]
}

// GetCastleByOwnerClan 依城主公會 ID 取得城堡。
func (s *CastleSystem) GetCastleByOwnerClan(clanID int32) *handler.CastleInfo {
	for _, ci := range s.castles {
		if ci.OwnerClanID == clanID {
			return ci
		}
	}
	return nil
}

// SetTaxRate 設定城堡稅率（10-50%）。
func (s *CastleSystem) SetTaxRate(sess *net.Session, player *world.PlayerInfo, castleID int32, rate int32) {
	ci := s.castles[castleID]
	if ci == nil {
		return
	}
	if !s.isOwner(player, castleID) {
		return
	}
	if rate < 10 {
		rate = 10
	}
	if rate > 50 {
		rate = 50
	}

	ci.TaxRate = rate

	if s.deps.CastleRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.deps.CastleRepo.UpdateTaxRate(ctx, castleID, rate)
	}
}

// Deposit 存入金幣到城堡寶庫。
func (s *CastleSystem) Deposit(sess *net.Session, player *world.PlayerInfo, castleID int32, amount int32) {
	ci := s.castles[castleID]
	if ci == nil || !s.isOwner(player, castleID) || amount <= 0 {
		return
	}

	adena := player.Inv.FindByItemID(world.AdenaItemID)
	if adena == nil || adena.Count < amount {
		handler.SendServerMessage(sess, 189)
		return
	}

	// 先改記憶體（扣金幣、加寶庫），再把寶庫與背包在同一個交易內寫入；失敗時全部還原。
	removed, undo := takeFromInventory(player.Inv, adena, amount)
	ci.PublicMoney += int64(amount)
	if err := s.saveTreasury(player, castleID, ci.PublicMoney); err != nil {
		undo()
		ci.PublicMoney -= int64(amount)
		s.deps.Log.Error("城堡寶庫存入失敗", zap.Int32("castle", castleID), zap.Error(err))
		return
	}
	player.Dirty = true
	if removed {
		handler.SendRemoveInventoryItem(sess, adena.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, adena)
	}
	handler.SendWeightUpdate(sess, player)
}

// Withdraw 從城堡寶庫領出金幣。
func (s *CastleSystem) Withdraw(sess *net.Session, player *world.PlayerInfo, castleID int32, amount int32) {
	ci := s.castles[castleID]
	if ci == nil || !s.isOwner(player, castleID) || amount <= 0 {
		return
	}

	if int64(amount) > ci.PublicMoney {
		amount = int32(ci.PublicMoney)
	}
	if amount <= 0 {
		return
	}

	if !player.Inv.StackFits(world.AdenaItemID, int64(amount)) {
		sendStackLimit(sess)
		return
	}

	// 先改記憶體（扣寶庫、放金幣），再把寶庫與背包在同一個交易內寫入；失敗時全部還原。
	itemInfo := s.deps.Items.Get(world.AdenaItemID)
	if !player.Inv.HasRoom(world.AdenaItemID, true) {
		handler.SendServerMessage(sess, 263)
		return
	}
	destItem, merged, undo := addAdena(player.Inv, amount, itemInfo)
	ci.PublicMoney -= int64(amount)
	if err := s.saveTreasury(player, castleID, ci.PublicMoney); err != nil {
		undo()
		ci.PublicMoney += int64(amount)
		s.deps.Log.Error("城堡寶庫領出失敗", zap.Int32("castle", castleID), zap.Error(err))
		return
	}
	player.Dirty = true
	if merged {
		handler.SendItemCountUpdate(sess, destItem)
	} else {
		handler.SendAddItem(sess, destItem, itemInfo)
	}
	handler.SendWeightUpdate(sess, player)

	handler.SendServerMessageArgs(sess, 143, "$457", fmt.Sprintf("$4 (%d)", amount)) // %0 給你 %1（Java: C_Drawal）
}

// saveTreasury 把城堡寶庫金額與玩家背包一起寫入；沒有資料庫（測試）時視為成功。
func (s *CastleSystem) saveTreasury(player *world.PlayerInfo, castleID int32, money int64) error {
	if s.deps.CastleRepo == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return s.deps.CastleRepo.UpdatePublicMoneyWithInventory(ctx, castleID, money, inventorySnapshot(s.deps.World, player))
}

// GetTaxRate 取得城堡當前稅率。
func (s *CastleSystem) GetTaxRate(castleID int32) int32 {
	ci := s.castles[castleID]
	if ci == nil {
		return 0
	}
	return ci.TaxRate
}

// GetCastleIDByNpcLocation 依 NPC 座標查詢所屬城堡 ID。
func (s *CastleSystem) GetCastleIDByNpcLocation(x, y int32, mapID int16) int32 {
	if s.deps.Castles == nil {
		return 0
	}
	return s.deps.Castles.GetCastleIDByArea(x, y, mapID)
}

// IsWarNow 指定城堡是否在攻城戰中。
func (s *CastleSystem) IsWarNow(castleID int32) bool {
	ci := s.castles[castleID]
	return ci != nil && ci.IsWar
}

// IsAnyWarNow 是否有任何城堡在攻城戰中。
func (s *CastleSystem) IsAnyWarNow() bool {
	for _, ci := range s.castles {
		if ci.IsWar {
			return true
		}
	}
	return false
}

// CheckInWarArea 檢查座標是否在攻城戰區域中。
func (s *CastleSystem) CheckInWarArea(castleID int32, x, y int32, mapID int16) bool {
	if s.deps.Castles == nil {
		return false
	}
	return s.deps.Castles.CheckInWarAreaOrInner(castleID, x, y, mapID)
}

// maxPublicMoney 寶庫到這個金額後不再收稅（Java: L1Shop.payCastleTax）。
const maxPublicMoney = 2_000_000_000

// AddPublicMoney 增加城堡寶庫金額（用於稅收自動存入）。
func (s *CastleSystem) AddPublicMoney(castleID int32, amount int64) {
	ci := s.castles[castleID]
	if ci == nil || amount <= 0 || ci.PublicMoney >= maxPublicMoney {
		return
	}
	ci.PublicMoney += amount
	s.taxed[castleID] = true
}

// taxEvery 是隔幾個 tick 把稅收一起寫進資料庫（10 秒）。每賣一樣東西就寫一次的話，
// 主迴圈每次都要等資料庫寫進硬碟，六千人在線時一天要寫幾十萬次。
const taxEvery = 50

// SaveTaxes 把收到的稅寫進資料庫；寫不進去的下次再試。關閉伺服器前也要呼叫。
func (s *CastleSystem) SaveTaxes() {
	s.taxWait = taxEvery
	if s.deps.CastleRepo == nil || len(s.taxed) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for castleID := range s.taxed {
		if err := s.deps.CastleRepo.UpdatePublicMoney(ctx, castleID, s.castles[castleID].PublicMoney); err != nil {
			s.deps.Log.Error("城堡稅收寫入失敗", zap.Int32("castle_id", castleID), zap.Error(err))
			continue
		}
		delete(s.taxed, castleID)
	}
}

// TransferCastle 轉移城堡主權。
func (s *CastleSystem) TransferCastle(castleID int32, newClanID int32) {
	ci := s.castles[castleID]
	if ci == nil {
		return
	}

	// 清除舊城主
	if ci.OwnerClanID != 0 {
		oldClan := s.deps.World.Clans.GetClan(ci.OwnerClanID)
		if oldClan != nil {
			oldClan.HasCastle = 0
			handler.BroadcastCrown(oldClan, 0, s.deps.World)
			if s.deps.ClanRepo != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = s.deps.ClanRepo.UpdateHasCastle(ctx, ci.OwnerClanID, 0)
			}
		}
	}

	// 設定新城主
	ci.OwnerClanID = newClanID
	if newClanID != 0 {
		newClan := s.deps.World.Clans.GetClan(newClanID)
		if newClan != nil {
			newClan.HasCastle = castleID
			handler.BroadcastCrown(newClan, castleID, s.deps.World)
			if s.deps.ClanRepo != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = s.deps.ClanRepo.UpdateHasCastle(ctx, newClanID, castleID)
			}
		}
	}
}

// TickWar 攻城戰排程 tick。
func (s *CastleSystem) TickWar() {
	now := time.Now()
	if s.taxWait--; s.taxWait <= 0 {
		s.SaveTaxes()
	}

	for i := int32(1); i <= 8; i++ {
		ci := s.castles[i]
		if ci == nil {
			continue
		}
		warEnd := s.warEnd[i]

		if ci.WarTime.Before(now) && warEnd.After(now) {
			if !ci.IsWar {
				s.startWar(i, ci)
			}
		} else if warEnd.Before(now) && ci.IsWar {
			s.endWar(i, ci)
		} else if warEnd.Before(now) {
			// 攻城時間已過但沒有開打（例如伺服器停機錯過）：照 Java 從現在起排下一場，不再永遠卡住。
			s.rescheduleExpiredWar(i, ci, now)
		}
	}
}

// startWar 攻城戰開始。
func (s *CastleSystem) startWar(castleID int32, ci *handler.CastleInfo) {
	ci.IsWar = true
	ci.TaxRate = 10
	ci.PublicMoney = 0

	if s.deps.CastleRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.deps.CastleRepo.ResetForWar(ctx, castleID)
	}

	if s.deps.Log != nil {
		s.deps.Log.Info("攻城戰開始", zap.Int32("castle_id", castleID), zap.String("name", ci.Name))
	}

	// 廣播攻城戰開始訊息（Java: MSG_WAR_BEGIN = 0）
	handler.BroadcastPacketBoxWar(s.deps.World, 0, castleID)

	// 生成戰爭旗
	s.SpawnWarFlags(castleID)

	// 傳送非城盟玩家
	s.teleportNonClanPlayers(castleID, ci)

	// 修復城門
	s.repairCastleGates(castleID)
}

// endWar 攻城戰結束。
func (s *CastleSystem) endWar(castleID int32, ci *handler.CastleInfo) {
	ci.IsWar = false

	if s.deps.Log != nil {
		s.deps.Log.Info("攻城戰結束", zap.Int32("castle_id", castleID), zap.String("name", ci.Name))
	}

	// 廣播攻城戰結束訊息（Java: MSG_WAR_END = 1）
	handler.BroadcastPacketBoxWar(s.deps.World, 1, castleID)

	// 更新下次攻城戰時間（Java WarTimeController.WarUpdate：+WarInterval）
	ci.WarTime = ci.WarTime.Add(s.warInterval())
	s.warEnd[castleID] = ci.WarTime.Add(s.warDuration())

	if s.deps.CastleRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.deps.CastleRepo.UpdateWarTime(ctx, castleID, ci.WarTime)
	}

	// 終止該城堡的所有戰爭（防禦方勝利）
	if s.deps.War != nil {
		s.deps.War.CeaseCastleWar(castleID)
	}

	// 發放攻城戰禮物（Java: ServerWarExecutor.checkWarTime → CastleWarGiftTable）
	s.distributeWarGifts(castleID, ci)

	// 清除戰爭旗
	s.ClearWarFlags(castleID)

	// 收掉皇冠，重新放上守護塔
	s.resetTower(castleID)

	// 修復城門
	s.repairCastleGates(castleID)
}

// distributeWarGifts 發放攻城戰禮物給守城方在線公會成員。
// Java: CastleWarGiftTable.get().get_gift(castle_id) → 遍歷在線成員發放。
func (s *CastleSystem) distributeWarGifts(castleID int32, ci *handler.CastleInfo) {
	if s.deps.WarGifts == nil || ci.OwnerClanID == 0 {
		return
	}

	entry := s.deps.WarGifts.GetByCastle(castleID)
	if entry == nil || len(entry.Items) == 0 {
		return
	}

	// 遍歷守城公會在線成員
	s.deps.World.AllPlayers(func(p *world.PlayerInfo) {
		if p.ClanID != ci.OwnerClanID {
			return
		}

		for _, gift := range entry.Items {
			item, ok := s.deps.ItemCreate.GiveItem(p.Session, p, gift.ItemID, gift.Count)
			if !ok {
				continue
			}
			// 發送取得物品訊息。
			handler.SendServerMessageArgs(p.Session, 403, item.Name)
		}
		s.deps.ItemFlow.Record(p, reasonCastleGift, "")
	})

	if s.deps.Log != nil {
		s.deps.Log.Info("攻城戰禮物已發放",
			zap.Int32("castle_id", castleID),
			zap.Int32("clan_id", ci.OwnerClanID),
		)
	}
}

// teleportNonClanPlayers 把城區與內城裡不是城盟的人請到附近的村莊，GM 不受影響
// （Java: WarTimeController.checkWarTime、L1CrownInstance.onAction）。
func (s *CastleSystem) teleportNonClanPlayers(castleID int32, ci *handler.CastleInfo) {
	if s.deps.Castles == nil || s.deps.World == nil {
		return
	}
	castleCfg := s.deps.Castles.Get(castleID)
	s.deps.World.AllPlayers(func(player *world.PlayerInfo) {
		if player.Dead || player.IsGM() || !s.deps.Castles.CheckInWarAreaOrInner(castleID, player.X, player.Y, player.MapID) {
			return
		}
		// 城盟成員不傳送
		if ci.OwnerClanID != 0 && player.ClanID == ci.OwnerClanID {
			return
		}
		handler.CancelTradeIfActive(player, s.deps)
		x, y, mapID := s.returnPoint(castleCfg)
		handler.TeleportPlayer(player.Session, player, x, y, mapID, 5, s.deps)
	})
}

// LoginExit 攻城時在城堡範圍內上線、又不是城主血盟的人，改從城堡外開始（Java: C_LoginToServer）。
func (s *CastleSystem) LoginExit(clanID, x, y int32, mapID int16) (exitX, exitY int32, exitMap int16, ok bool) {
	if s.deps.Castles == nil {
		return 0, 0, 0, false
	}
	for castleID, ci := range s.castles {
		if s.IsWarNow(castleID) && (clanID == 0 || clanID != ci.OwnerClanID) && s.CheckInWarArea(castleID, x, y, mapID) {
			exitX, exitY, exitMap = s.returnPoint(s.deps.Castles.Get(castleID))
			return exitX, exitY, exitMap, true
		}
	}
	return 0, 0, 0, false
}

// returnPoint 隨機挑一個離開城堡後的落點。
func (s *CastleSystem) returnPoint(castle *data.CastleConfig) (x, y int32, mapID int16) {
	if len(castle.Getback) == 0 {
		return townReturn(s.deps, castle.GetbackTown)
	}
	loc := castle.Getback[world.RandInt(len(castle.Getback))]
	return loc.X, loc.Y, loc.Map
}

// repairCastleGates 修復城堡所有城門。
func (s *CastleSystem) repairCastleGates(castleID int32) {
	if s.deps.World == nil || s.deps.Castles == nil {
		return
	}
	// 遍歷城堡所在地圖的門
	castleCfg := s.deps.Castles.Get(castleID)
	doors := s.deps.World.GetDoorsByMap(castleCfg.WarArea.Map)
	for _, door := range doors {
		if s.deps.Castles.CheckInWarArea(castleID, door.X, door.Y, door.MapID) {
			handler.RepairGate(door, s.deps)
		}
	}
}

// CastleWarTickSystem 攻城戰排程 tick 系統（Phase 3 PostUpdate）。
// 每個 tick 檢查 8 座城堡的攻城戰開始/結束時間。
type CastleWarTickSystem struct {
	castle handler.CastleManager
}

// NewCastleWarTickSystem 建立攻城戰排程 tick 系統。
func NewCastleWarTickSystem(castle handler.CastleManager) *CastleWarTickSystem {
	return &CastleWarTickSystem{castle: castle}
}

// Phase 回傳 Phase 3 (PostUpdate)。
func (s *CastleWarTickSystem) Phase() coresys.Phase {
	return coresys.PhasePostUpdate
}

// Update 每 tick 呼叫 TickWar 檢查攻城戰排程。
func (s *CastleWarTickSystem) Update(dt time.Duration) {
	if s.castle != nil {
		s.castle.TickWar()
	}
}

// --- 戰場實體管理 ---

const (
	guardianTower int32 = 81111 // 守護者之塔
	adenMainTower int32 = 81189 // 亞丁城的主塔
	adenSubTower  int32 = 81190 // 亞丁城四座子塔的第一座，後面三座編號相連
	adenCastle    int32 = 7
)

func isSubTower(npcID int32) bool { return npcID >= adenSubTower && npcID < adenSubTower+4 }

// resetTower 收掉城堡裡的皇冠與守護塔（包括已經倒下的），在原位重新放上滿血的塔。
// 塔倒下後不會自己重生，不重放的話下一場攻城戰就沒有塔可打（Java: L1WarSpawn.SpawnTower）。
func (s *CastleSystem) resetTower(castleID int32) {
	if s.deps.Castles == nil || s.deps.Npcs == nil {
		return
	}
	castle := s.deps.Castles.Get(castleID)
	if castle == nil {
		return
	}
	for _, npc := range slices.Clone(s.deps.World.NpcList()) {
		if (npc.Impl != "L1Tower" && npc.Impl != "L1Crown") ||
			!s.deps.Castles.CheckInWarAreaOrInner(castleID, npc.X, npc.Y, npc.MapID) {
			continue
		}
		if npc.Dead {
			s.deps.World.NpcCorpseCleanup(npc)
		}
		s.deps.World.RemoveNpc(npc.ID)
	}
	mainTower := guardianTower
	if castleID == adenCastle {
		mainTower = adenMainTower
	}
	s.spawnTower(mainTower, castle.Tower.X, castle.Tower.Y, castle.Tower.Map)
	for i, sub := range castle.SubTowers {
		s.spawnTower(adenSubTower+int32(i), sub.X, sub.Y, sub.Map)
	}
}

func (s *CastleSystem) spawnTower(npcID, x, y int32, mapID int16) {
	tmpl := s.deps.Npcs.Get(npcID)
	if tmpl == nil {
		return
	}
	s.deps.World.AddNpc(world.NewNpc(tmpl, x, y, mapID, 0, s.deps.SprTable))
	if s.deps.MapData != nil {
		s.deps.MapData.SetImpassable(mapID, x, y, true)
	}
}

// OnTowerDeath 守護塔被摧毀 → 在塔座標生成王冠（NPC 81125）。
// Java: L1TowerInstance.Death → L1WarSpawn.SpawnCrown
func (s *CastleSystem) OnTowerDeath(npc *world.NpcInfo) {
	// 亞丁子塔不生成王冠
	if isSubTower(npc.NpcID) {
		return
	}

	// 判斷塔所屬城堡
	castleID := s.getCastleIDByTower(npc)
	if castleID == 0 {
		return
	}

	if s.deps.Log != nil {
		s.deps.Log.Info("守護塔被摧毀，生成王冠",
			zap.Int32("castle_id", castleID),
			zap.Int32("tower_npc_id", npc.NpcID),
		)
	}

	// 生成王冠（NPC 81125）在塔座標
	crownTmpl := s.deps.Npcs.Get(81125)
	if crownTmpl == nil {
		return
	}
	crown := &world.NpcInfo{
		ID:         world.NextNpcID(),
		NpcID:      81125,
		Impl:       "L1Crown",
		GfxID:      crownTmpl.GfxID,
		Name:       crownTmpl.Name,
		NameID:     crownTmpl.NameID,
		X:          npc.X,
		Y:          npc.Y,
		MapID:      npc.MapID,
		HP:         1,
		MaxHP:      1,
		SpawnX:     npc.X,
		SpawnY:     npc.Y,
		SpawnMapID: npc.MapID,
	}
	s.deps.World.AddNpc(crown)

	// 通知附近玩家看到王冠
	nearby := s.deps.World.GetNearbyPlayers(npc.X, npc.Y, npc.MapID, 0)
	for _, p := range nearby {
		handler.SendNpcPack(p.Session, crown)
	}
}

// HandleCrownClick 玩家點擊王冠 → 城堡主權轉移。
// Java: L1CrownInstance.onAction
func (s *CastleSystem) HandleCrownClick(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo) {
	// 前置檢查
	if player.Dead || player.ClanID == 0 {
		return
	}
	// 必須是君主（classType 0）
	if player.ClassType != 0 {
		return
	}
	// 變身中不能占領；1 是女性王族原本的外型
	if player.TempCharGfx > 1 {
		return
	}
	// 必須是盟主
	clan := s.deps.World.Clans.GetClan(player.ClanID)
	if clan == nil || clan.LeaderID != player.CharID {
		return
	}
	// 血盟不得已有城堡
	if clan.HasCastle > 0 {
		handler.SendServerMessage(sess, 474) // 已擁有城堡
		return
	}
	// 距離檢查（±1 格）
	dx := player.X - npc.X
	dy := player.Y - npc.Y
	if dx < -1 || dx > 1 || dy < -1 || dy > 1 {
		return
	}

	// 推算城堡 ID
	castleID := s.getCastleIDByTower(npc)
	if castleID == 0 {
		// 王冠在塔座標生成，用同樣的方式推算
		if s.deps.Castles != nil {
			castleID = s.deps.Castles.GetCastleIDByArea(npc.X, npc.Y, npc.MapID)
		}
	}
	if castleID == 0 {
		return
	}

	// 檢查攻城戰是否進行中
	ci := s.castles[castleID]
	if ci == nil || !ci.IsWar {
		return
	}

	// 檢查玩家是否在戰爭中（必須已宣戰）
	if s.deps.War != nil && ci.OwnerClanID != 0 {
		defenceClan := s.deps.World.Clans.GetClan(ci.OwnerClanID)
		if defenceClan != nil {
			if !s.deps.War.IsWar(clan.ClanName, defenceClan.ClanName) {
				return // 未宣戰不可占領
			}
		}
	}

	if s.deps.Log != nil {
		s.deps.Log.Info("城堡被佔領",
			zap.Int32("castle_id", castleID),
			zap.String("new_clan", clan.ClanName),
			zap.String("leader", player.Name),
		)
	}

	// 宣布勝利（Java: war.winCastleWar）
	if s.deps.War != nil {
		s.deps.War.WinCastleWar(clan.ClanName, castleID)
	}

	// 轉移城堡主權
	s.TransferCastle(castleID, player.ClanID)

	// 刪除王冠
	s.deps.World.RemoveNpc(npc.ID)
	nearby := s.deps.World.GetNearbyPlayers(npc.X, npc.Y, npc.MapID, 0)
	crownRemoveData := handler.BuildRemoveObject(npc.ID)
	for _, p := range nearby {
		p.Session.Send(crownRemoveData)
	}

	// 通知新城盟成員
	handler.BroadcastPacketBoxWar(s.deps.World, 3, castleID) // MSG_WAR_INITIATIVE
	handler.BroadcastPacketBoxWar(s.deps.World, 4, castleID) // MSG_WAR_OCCUPY

	// 重新放上守護塔，其他血盟才能繼續搶
	s.resetTower(castleID)

	// 修復城門
	s.repairCastleGates(castleID)

	// 驅逐非城盟玩家
	s.teleportNonClanPlayers(castleID, ci)
}

// CanDamageTower 檢查是否可以攻擊守護塔。
// Java: L1TowerInstance.receiveDamage — 必須在攻城戰中、攻擊者必須已宣戰。
func (s *CastleSystem) CanDamageTower(player *world.PlayerInfo, npc *world.NpcInfo) bool {
	castleID := s.getCastleIDByTower(npc)
	if castleID == 0 {
		return false
	}

	// 必須在攻城戰期間
	ci := s.castles[castleID]
	if ci == nil || !ci.IsWar {
		return false
	}

	// 玩家必須有血盟
	if player.ClanID == 0 {
		return false
	}

	// 城盟成員不可攻擊自家塔
	if player.ClanID == ci.OwnerClanID {
		return false
	}

	// 玩家血盟必須在戰爭中（已宣戰）
	if s.deps.War != nil && ci.OwnerClanID != 0 {
		clan := s.deps.World.Clans.GetClan(player.ClanID)
		defenceClan := s.deps.World.Clans.GetClan(ci.OwnerClanID)
		if clan != nil && defenceClan != nil {
			if !s.deps.War.IsWar(clan.ClanName, defenceClan.ClanName) {
				return false
			}
		}
	}

	// 亞丁城主塔：4 座子塔至少倒下 3 座才可攻擊（Java L1TowerInstance.receiveDamage）。
	// 看城堡而不看編號，因為開機時放的主塔用的是一般守護塔的編號。
	if castleID == adenCastle && !isSubTower(npc.NpcID) {
		alive := 0
		for _, n := range s.deps.World.NpcList() {
			if isSubTower(n.NpcID) && !n.Dead {
				alive++
			}
		}
		if alive > 1 {
			return false
		}
	}

	return true
}

// SpawnWarFlags 攻城戰開始時沿城堡戰爭區邊界生成戰爭旗（NPC 81122）。
// Java: L1WarSpawn.SpawnFlag — 沿邊界每 8 格生成一個。
func (s *CastleSystem) SpawnWarFlags(castleID int32) {
	if s.deps.Castles == nil || s.deps.Npcs == nil {
		return
	}
	castleCfg := s.deps.Castles.Get(castleID)
	if castleCfg == nil {
		return
	}
	flagTmpl := s.deps.Npcs.Get(81122)
	if flagTmpl == nil {
		return
	}

	area := castleCfg.WarArea
	// 沿四邊每 8 格生成旗幟
	for x := area.X1; x <= area.X2; x += 8 {
		s.spawnFlag(flagTmpl, x, area.Y1, area.Map)
		s.spawnFlag(flagTmpl, x, area.Y2, area.Map)
	}
	for y := area.Y1 + 8; y < area.Y2; y += 8 {
		s.spawnFlag(flagTmpl, area.X1, y, area.Map)
		s.spawnFlag(flagTmpl, area.X2, y, area.Map)
	}
}

// spawnFlag 生成單個戰爭旗。
func (s *CastleSystem) spawnFlag(tmpl *data.NpcTemplate, x, y int32, mapID int16) {
	flag := &world.NpcInfo{
		ID:         world.NextNpcID(),
		NpcID:      81122,
		Impl:       tmpl.Impl,
		GfxID:      tmpl.GfxID,
		Name:       tmpl.Name,
		NameID:     tmpl.NameID,
		X:          x,
		Y:          y,
		MapID:      mapID,
		HP:         1,
		MaxHP:      1,
		SpawnX:     x,
		SpawnY:     y,
		SpawnMapID: mapID,
	}
	s.deps.World.AddNpc(flag)
}

// ClearWarFlags 攻城戰結束時清除戰爭旗（NPC 81122）。
func (s *CastleSystem) ClearWarFlags(castleID int32) {
	if s.deps.Castles == nil {
		return
	}
	// 收集需刪除的旗幟
	var toRemove []int32
	for _, npc := range s.deps.World.NpcList() {
		if npc.NpcID == 81122 {
			if s.deps.Castles.CheckInWarArea(castleID, npc.X, npc.Y, npc.MapID) {
				toRemove = append(toRemove, npc.ID)
			}
		}
	}
	for _, id := range toRemove {
		s.deps.World.RemoveNpc(id)
	}
}

// getCastleIDByTower 依守護塔 NPC 座標推算所屬城堡。
func (s *CastleSystem) getCastleIDByTower(npc *world.NpcInfo) int32 {
	if s.deps.Castles == nil {
		return 0
	}
	return s.deps.Castles.GetCastleIDByArea(npc.X, npc.Y, npc.MapID)
}

// isOwner 驗證玩家是否為指定城堡的城主公會盟主。
func (s *CastleSystem) isOwner(player *world.PlayerInfo, castleID int32) bool {
	ci := s.castles[castleID]
	if ci == nil || ci.OwnerClanID == 0 {
		return false
	}
	if player.ClanID != ci.OwnerClanID {
		return false
	}
	return world.IsClanLord(player.ClanRank)
}

// buildEffectLocation 建構 S_EffectLocation 封包（Java: S_EffectLocation.java）。
// writeC(106) + writeH(x) + writeH(y) + writeH(gfxId)。
func buildEffectLocation(x, y, gfxID int32) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EFFECTLOCATION)
	w.WriteH(uint16(x))
	w.WriteH(uint16(y))
	w.WriteH(uint16(gfxID))
	return w.Bytes()
}

// addAdena 把金幣放進記憶體背包（有金幣就併入），回傳背包中的金幣、是否併入與還原函式。
func addAdena(inv *world.Inventory, amount int32, info *data.ItemInfo) (item *world.InvItem, merged bool, undo func()) {
	if existing := inv.FindByItemID(world.AdenaItemID); existing != nil {
		before := existing.Count
		existing.Count = world.AddCount(existing.Count, amount)
		return existing, true, func() { existing.Count = before }
	}
	name, gfx, weight, bless := "金幣", int32(0), int32(0), byte(1)
	if info != nil {
		name, gfx, weight, bless = info.Name, info.InvGfx, info.Weight, byte(info.Bless)
	}
	item = inv.AddItem(world.AdenaItemID, amount, name, gfx, weight, true, bless)
	return item, false, func() {
		if i := slices.Index(inv.Items, item); i >= 0 {
			inv.Items = slices.Delete(inv.Items, i, i+1)
		}
	}
}

// warDuration 回傳單場攻城戰持續時間（設定 war_time，預設 2 小時）。
func (s *CastleSystem) warDuration() time.Duration {
	if s.deps.Config != nil && s.deps.Config.Gameplay.WarTime > 0 {
		return s.deps.Config.Gameplay.WarTime
	}
	return 2 * time.Hour
}

// warInterval 回傳攻城戰間隔（設定 war_interval，預設 4 天，Java WarInterval = 4d）。
func (s *CastleSystem) warInterval() time.Duration {
	if s.deps.Config != nil && s.deps.Config.Gameplay.WarInterval > 0 {
		return s.deps.Config.Gameplay.WarInterval
	}
	return 4 * 24 * time.Hour
}

// rescheduleExpiredWar 把已經錯過（結束時間已過且沒有開打）的攻城戰排到現在起一個間隔之後。
// Java WarTimeController：「更新過期的攻城時間」。
func (s *CastleSystem) rescheduleExpiredWar(castleID int32, ci *handler.CastleInfo, now time.Time) {
	ci.WarTime = now.Add(s.warInterval())
	s.warEnd[castleID] = ci.WarTime.Add(s.warDuration())
	if s.deps.CastleRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := s.deps.CastleRepo.UpdateWarTime(ctx, castleID, ci.WarTime); err != nil && s.deps.Log != nil {
			s.deps.Log.Error("更新過期的攻城時間失敗", zap.Int32("castle_id", castleID), zap.Error(err))
		}
	}
}

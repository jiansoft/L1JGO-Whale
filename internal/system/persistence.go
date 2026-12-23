package system

import (
	"context"
	"fmt"
	"hash/fnv"
	"slices"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// PersistenceSystem 定期自動存檔在線玩家的角色、背包、書籤、魔法書與 buff。Phase 5（Persist）。
//
// 自動存檔分散到各 tick：每一輪長度為 interval ticks，輪開始時把在線角色依 CharID 排好，
// 之後每 tick 存「剩餘人數 ÷ 剩餘 tick 數（進位）」位，不再於同一 tick 一次存完所有人而卡住遊戲迴圈。
// 每位玩家仍走同一條同步存檔路徑，持久化保證不變。
type PersistenceSystem struct {
	world    *world.State
	charRepo *persist.CharacterRepo
	itemRepo *persist.ItemRepo
	buffRepo *persist.BuffRepo
	walRepo  *persist.WALRepo
	log      *zap.Logger
	interval int // 一輪自動存檔的長度（ticks）

	queue     []int32 // 本輪尚未輪到的角色 CharID（依 CharID 排序）
	ticksLeft int     // 本輪剩下的 tick 數；0 表示下一個 tick 開新的一輪
	walUpTo   int64   // 本輪開始時尚未處理的 WAL 最大 id
	failed    bool    // 本輪是否有存檔失敗（有就不標記 WAL）
	saved     int     // 本輪實際寫入的玩家數
}

func NewPersistenceSystem(ws *world.State, charRepo *persist.CharacterRepo, itemRepo *persist.ItemRepo, buffRepo *persist.BuffRepo, walRepo *persist.WALRepo, log *zap.Logger, intervalTicks int) *PersistenceSystem {
	return &PersistenceSystem{
		world:    ws,
		charRepo: charRepo,
		itemRepo: itemRepo,
		buffRepo: buffRepo,
		walRepo:  walRepo,
		log:      log,
		interval: max(intervalTicks, 1),
	}
}

func (s *PersistenceSystem) Phase() coresys.Phase { return coresys.PhasePersist }

func (s *PersistenceSystem) Update(_ time.Duration) {
	if s.ticksLeft == 0 {
		s.startRound()
	}
	quota := (len(s.queue) + s.ticksLeft - 1) / s.ticksLeft
	for _, charID := range s.queue[:quota] {
		p := s.world.GetByCharID(charID)
		if p == nil {
			continue // 已下線：登出流程會自己存檔
		}
		wrote, err := s.savePlayer(p, true)
		if err != nil {
			s.failed = true
		}
		if wrote {
			s.saved++
		}
	}
	s.queue = s.queue[quota:]
	s.ticksLeft--
	if s.ticksLeft == 0 {
		s.finishRound()
	}
}

// startRound 排好本輪要存的角色，並記下目前 WAL 的最大 id。
func (s *PersistenceSystem) startRound() {
	s.queue = s.queue[:0]
	s.world.AllPlayers(func(p *world.PlayerInfo) {
		s.queue = append(s.queue, p.CharID)
	})
	slices.Sort(s.queue)
	s.ticksLeft, s.failed, s.saved, s.walUpTo = s.interval, false, 0, 0
	if s.walRepo == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	id, err := s.walRepo.LatestUnprocessedID(ctx)
	if err != nil {
		s.log.Error("讀取 WAL 進度失敗", zap.Error(err))
		s.failed = true
		return
	}
	s.walUpTo = id
}

// finishRound 在整輪都存檔成功時，把本輪開始前的 WAL 標成已處理：
// 這些異動發生之後，每位在線玩家都已在本輪存過一次。
func (s *PersistenceSystem) finishRound() {
	if s.saved > 0 {
		s.log.Info("自動存檔完成", zap.Int("玩家數", s.saved))
	}
	if s.walRepo == nil || s.failed || s.walUpTo == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.walRepo.MarkProcessedThrough(ctx, s.walUpTo); err != nil {
		s.log.Error("WAL MarkProcessed 失敗", zap.Error(err))
	}
}

// SaveAllPlayers 立即存檔所有在線玩家（忽略變更標記），供關機與遊戲邏輯異常時使用。
// 全部成功才把 WAL 標成已處理。
func (s *PersistenceSystem) SaveAllPlayers() {
	failed := false
	s.world.AllPlayers(func(p *world.PlayerInfo) {
		if !s.saveForShutdown(p) {
			failed = true
		}
	})
	if s.walRepo == nil || failed {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.walRepo.MarkProcessed(ctx); err != nil {
		s.log.Error("WAL MarkProcessed 失敗", zap.Error(err))
	}
}

// savePlayer 存一位玩家。dirtyOnly 時沒有變動的玩家直接略過（wrote=false）。
// 角色或背包存檔失敗時保留變更標記並回傳錯誤，留給下一輪重試。
func (s *PersistenceSystem) savePlayer(p *world.PlayerInfo, dirtyOnly bool) (wrote bool, err error) {
	// 交易、倉庫、商店等許多路徑不會打 Dirty，背包另外比對內容才不會漏存
	inventory := s.world.InventoryForSave(p)
	fingerprint := inventoryFingerprint(inventory, &p.Equip)
	if dirtyOnly && !p.Dirty && fingerprint == p.SavedInventory {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := s.charRepo.SaveCharacter(ctx, handler.CharacterSaveRow(p)); err != nil {
		s.log.Error("自動存檔角色失敗", zap.String("name", p.Name), zap.Error(err))
		return false, err
	}
	if err := s.itemRepo.SaveInventory(ctx, p.CharID, inventory, &p.Equip); err != nil {
		s.log.Error("自動存檔背包失敗", zap.String("name", p.Name), zap.Error(err))
		return false, err
	}
	p.SavedInventory = fingerprint
	if err := s.charRepo.SaveBookmarks(ctx, p.Name, bookmarksToRows(p.Bookmarks)); err != nil {
		s.log.Error("自動存檔書籤失敗", zap.String("name", p.Name), zap.Error(err))
	}
	if err := s.charRepo.SaveKnownSpells(ctx, p.Name, p.KnownSpells); err != nil {
		s.log.Error("自動存檔魔法書失敗", zap.String("name", p.Name), zap.Error(err))
	}
	if len(p.MapTimeUsed) > 0 {
		if err := s.charRepo.SaveMapTimes(ctx, p.Name, p.MapTimeUsed); err != nil {
			s.log.Error("自動存檔限時地圖時間失敗", zap.String("name", p.Name), zap.Error(err))
		}
	}
	// 沒有 buff 也要寫入，清掉上一次存檔留下的紀錄（含變身狀態）
	if s.buffRepo != nil {
		if err := s.buffRepo.SaveBuffs(ctx, p.CharID, handler.BuffRowsFromPlayer(p)); err != nil {
			s.log.Error("自動存檔buff失敗", zap.String("name", p.Name), zap.Error(err))
		}
	}
	p.Dirty = false
	return true, nil
}

// saveForShutdown 存一位玩家並回報是否成功。資料損壞到會 panic 時只放棄這一位，其他人照常存檔。
func (s *PersistenceSystem) saveForShutdown(p *world.PlayerInfo) (ok bool) {
	defer func() {
		if rec := recover(); rec != nil {
			s.log.Error("角色資料異常，無法存檔", zap.String("name", p.Name), zap.Any("panic", rec))
			ok = false
		}
	}()
	_, err := s.savePlayer(p, false)
	return err == nil
}

// inventoryFingerprint 摘要會寫進資料庫的背包內容與裝備欄位置。
func inventoryFingerprint(inv *world.Inventory, equip *world.Equipment) uint64 {
	h := fnv.New64a()
	for _, item := range inv.Items {
		fmt.Fprintf(h, "%v;", *item)
	}
	for slot := world.EquipSlot(1); slot < world.SlotMax; slot++ {
		if item := equip.Get(slot); item != nil {
			fmt.Fprintf(h, "%d=%d;", slot, item.ObjectID)
		}
	}
	return h.Sum64()
}

// bookmarksToRows is defined in input.go (shared within the system package).

package system

import (
	"context"
	"fmt"
	"hash/fnv"
	"slices"
	"sync/atomic"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/parallel"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// PersistenceSystem 定期自動存檔在線玩家的角色、背包、書籤、魔法書與 buff。Phase 4（Persist）。
//
// 自動存檔分散到各 tick：每一輪長度為 interval ticks，輪開始時把在線角色依 CharID 排好，
// 之後每 tick 存「剩餘人數 ÷ 剩餘 tick 數（進位）」位，不再於同一 tick 一次存完所有人而卡住遊戲迴圈。
// 每位玩家仍走同一條同步存檔路徑，持久化保證不變。
type PersistenceSystem struct {
	world    *world.State
	store    playerStore
	walRepo  *persist.WALRepo
	log      *zap.Logger
	interval int // 一輪自動存檔的長度（ticks）

	queue     []int32 // 本輪尚未輪到的角色 CharID（依 CharID 排序）
	ticksLeft int     // 本輪剩下的 tick 數；0 表示下一個 tick 開新的一輪
	walUpTo   int64   // 本輪開始時尚未處理的 WAL 最大 id
	failed    bool    // 本輪是否有存檔失敗（有就不標記 WAL）
	saved     int     // 本輪實際寫入的玩家數

	turn  []*world.PlayerInfo // 這個 tick 要存的玩家
	wrote []bool              // 對應 turn，有沒有寫入
	errs  []error             // 對應 turn
}

func NewPersistenceSystem(ws *world.State, charRepo *persist.CharacterRepo, itemRepo *persist.ItemRepo, buffRepo *persist.BuffRepo, walRepo *persist.WALRepo, log *zap.Logger, intervalTicks int) *PersistenceSystem {
	return &PersistenceSystem{
		world:    ws,
		store:    playerStore{chars: charRepo, items: itemRepo, buffs: buffRepo, log: log},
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
	s.turn = s.turn[:0]
	for _, charID := range s.queue[:quota] {
		if p := s.world.GetByCharID(charID); p != nil { // 已下線的：登出流程會自己存檔
			s.turn = append(s.turn, p)
		}
	}
	// 每個人各存各的，同一圈的幾個人一起存，主迴圈只要等最慢的那一個
	s.wrote, s.errs = make([]bool, len(s.turn)), make([]error, len(s.turn))
	parallel.Do(len(s.turn), 1, func(_, _, i, _ int) { s.wrote[i], s.errs[i] = s.savePlayer(s.turn[i], true) })
	for i := range s.turn {
		s.failed = s.failed || s.errs[i] != nil
		if s.wrote[i] {
			s.saved++
		}
	}
	clear(s.turn) // 不要留著已經離線的人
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
	var players []*world.PlayerInfo
	s.world.AllPlayers(func(p *world.PlayerInfo) { players = append(players, p) })
	var failed atomic.Bool
	parallel.Do(len(players), 1, func(_, _, i, _ int) {
		if !s.saveForShutdown(players[i]) {
			failed.Store(true)
		}
	})
	if s.walRepo == nil || failed.Load() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.walRepo.MarkProcessed(ctx); err != nil {
		s.log.Error("WAL MarkProcessed 失敗", zap.Error(err))
	}
}

// savePlayer 存一位玩家，可以同時存不同的玩家。dirtyOnly 時沒有變動的玩家直接略過（wrote=false）。
// 角色或背包存檔失敗時保留變更標記並回傳錯誤，留給下一輪重試。
func (s *PersistenceSystem) savePlayer(p *world.PlayerInfo, dirtyOnly bool) (wrote bool, err error) {
	// 交易、倉庫、商店等許多路徑不會打 Dirty，背包另外比對內容才不會漏存
	inventory := s.world.InventoryForSave(p)
	fingerprint := inventoryFingerprint(inventory, &p.Equip)
	if dirtyOnly && !p.Dirty && fingerprint == p.SavedInventory {
		return false, nil
	}
	store := s.store
	store.relaxed = dirtyOnly // 定期的自動存檔每幾分鐘就有下一次；關機前的一定要寫進硬碟
	if err := store.store(p, inventory, false); err != nil {
		return false, err
	}
	p.SavedInventory = fingerprint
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

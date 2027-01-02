// Package itemflow 記錄玩家背包的道具流向，供事後查詢道具為何增減。
//
// 會動到背包的程式有上百處，逐處記錄一定會漏。這裡改為比對：每處理完一個封包、
// 每個 tick 結束，都拿背包和上次的內容比較，有差異就記錄；需要明確原因或對象的地方，
// 在變動後立刻呼叫 Record 標明即可，沒有標明的也不會漏掉。
package itemflow

import (
	"context"
	"time"

	"github.com/l1jgo/server/internal/guard"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const (
	rowInterval   = 5 * time.Second  // 不可堆疊道具的寫入間隔
	stackInterval = time.Minute      // 可堆疊道具（箭、藥水、金幣）合併成一筆的時間
	junkHold      = time.Minute      // 撿到不值錢的東西，等這麼久還沒丟掉才寫入
	purgeInterval = time.Hour        // 資料一天丟一次；備份正在讀的時候丟不掉，下個小時再試
	purgeTimeout  = 10 * time.Second // 等別人用完資料表最多等多久
	writeTimeout  = 10 * time.Second
	closeTimeout  = 10 * time.Second
	retryDelay    = time.Second
	writeAttempts = 3
	maxPending    = 50_000 // 資料庫寫不進去時最多暫存的筆數
)

// Store 是流向紀錄的儲存處。
type Store interface {
	Insert(ctx context.Context, rows []persist.ItemFlowRow) error
	Purge(ctx context.Context, before time.Time) (int64, error)
}

// snap 是比對用的道具狀態。
type snap struct {
	objID, itemID, count int32
	enchant              int8
	stackable            bool
	name                 string
}

func snapOf(it *world.InvItem) snap {
	return snap{it.ObjectID, it.ItemID, it.Count, it.EnchantLvl, it.Stackable, it.Name}
}

// changed 回報數量、強化值或道具種類是否改變；名稱等其他變動不記錄。
func (s snap) changed(it *world.InvItem) bool {
	return s.objID != it.ObjectID || s.itemID != it.ItemID || s.count != it.Count || s.enchant != it.EnchantLvl
}

// stackKey 相同的可堆疊道具變動會合併成一筆。
type stackKey struct {
	charID, objID int32
	reason, other string
}

// Recorder 比對背包並在背景寫入紀錄。除了背景寫入之外，所有方法都只能由遊戲主迴圈呼叫。
// nil 的 Recorder 可以直接使用，代表不記錄。
type Recorder struct {
	// Skip 回報這種變動不用記錄（例如喝水），delta 是增減多少；nil 代表全部都記。開始使用之前設定，之後不可以改。
	Skip func(reason string, itemID int32, delta int64) bool
	// Junk 回報這是不值錢的東西被撿到或刪除：沒有強化過、junkHold 以內撿到又刪掉的，兩筆都不記。
	// nil 代表全部都記。開始使用之前設定，之後不可以改。
	Junk func(reason string, itemID int32) bool

	store     Store
	log       *zap.Logger
	retention time.Duration // 不大於 0 代表永久保留

	snaps  map[int32][]snap // 各角色上次的背包內容
	rows   []persist.ItemFlowRow
	stacks map[stackKey]*persist.ItemFlowRow
	junk   map[int32]persist.ItemFlowRow // 剛撿到的不值錢東西，道具編號 → 還沒寫入的紀錄

	nextRows, nextStacks time.Time
	batches              chan []persist.ItemFlowRow
	done                 chan struct{}
}

// New 建立紀錄器並啟動背景寫入；結束時必須呼叫 Close。retentionDays 不大於 0 代表永久保留。
func New(store Store, log *zap.Logger, retentionDays int) *Recorder {
	now := time.Now()
	r := &Recorder{
		store: store, log: log, retention: time.Duration(retentionDays) * 24 * time.Hour,
		snaps:    make(map[int32][]snap),
		stacks:   make(map[stackKey]*persist.ItemFlowRow),
		junk:     make(map[int32]persist.ItemFlowRow),
		nextRows: now.Add(rowInterval), nextStacks: now.Add(stackInterval),
		batches: make(chan []persist.ItemFlowRow, 16),
		done:    make(chan struct{}),
	}
	go r.write()
	return r
}

// Baseline 以目前的背包作為之後比對的起點，不產生紀錄。載入角色後呼叫。
func (r *Recorder) Baseline(p *world.PlayerInfo) {
	if r == nil || p == nil || p.Inv == nil {
		return
	}
	snaps := r.snaps[p.CharID][:0]
	for _, it := range p.Inv.Items {
		snaps = append(snaps, snapOf(it))
	}
	r.snaps[p.CharID] = snaps
}

// Forget 在角色離開世界後清掉比對資料。
func (r *Recorder) Forget(p *world.PlayerInfo) {
	if r != nil && p != nil {
		delete(r.snaps, p.CharID)
	}
}

// Changed 回報 p 的背包和上次比對時是不是不一樣，要 Record 才會記錄。只讀，可以同時問好幾個人。
func (r *Recorder) Changed(p *world.PlayerInfo) bool {
	if r == nil || p == nil || p.Inv == nil {
		return false
	}
	old, ok := r.snaps[p.CharID]
	return !ok || !same(old, p.Inv.Items)
}

// Record 記錄 p 的背包自上次比對後的所有變動；other 是對象，可以留空。
func (r *Recorder) Record(p *world.PlayerInfo, reason, other string) {
	if r == nil || p == nil || p.Inv == nil {
		return
	}
	old, ok := r.snaps[p.CharID]
	if !ok {
		r.Baseline(p)
		return
	}
	if same(old, p.Inv.Items) {
		return
	}

	before := make(map[int32]snap, len(old))
	for _, s := range old {
		before[s.objID] = s
	}
	now := time.Now()
	for _, it := range p.Inv.Items {
		prev, had := before[it.ObjectID]
		if had && !prev.changed(it) {
			delete(before, it.ObjectID)
			continue
		}
		cur := snapOf(it)
		if had && prev.itemID == it.ItemID {
			delete(before, it.ObjectID)
			r.add(p, now, cur, int64(cur.count)-int64(prev.count), cur.count, prev.enchant, reason, other)
			continue
		}
		// 新道具；編號相同但種類變了的，舊的那項會在下面記成消失
		r.add(p, now, cur, int64(cur.count), cur.count, cur.enchant, reason, other)
	}
	for _, s := range old {
		if _, gone := before[s.objID]; gone {
			delete(before, s.objID)
			r.add(p, now, s, -int64(s.count), 0, s.enchant, reason, other)
		}
	}
	r.Baseline(p)
}

// same 回報背包是否和上次完全相同（絕大多數的比對都在這裡結束）。
func same(old []snap, items []*world.InvItem) bool {
	if len(old) != len(items) {
		return false
	}
	for i, it := range items {
		if old[i].changed(it) {
			return false
		}
	}
	return true
}

func (r *Recorder) add(p *world.PlayerInfo, now time.Time, s snap, delta int64, after int32, enchantFrom int8, reason, other string) {
	if r.Skip != nil && r.Skip(reason, s.itemID, delta) {
		return
	}
	row := persist.ItemFlowRow{
		At: now, CharID: p.CharID, CharName: p.Name, ObjID: s.objID, ItemID: s.itemID, ItemName: s.name,
		Delta: delta, CountAfter: after, EnchantFrom: int16(enchantFrom), Enchant: int16(s.enchant),
		Reason: reason, Other: other, MapID: int32(p.MapID), X: p.X, Y: p.Y,
	}
	if !s.stackable {
		junk := s.enchant == 0 && r.Junk != nil && r.Junk(reason, s.itemID)
		if junk && delta > 0 {
			r.junk[s.objID] = row
			return
		}
		if got, held := r.junk[s.objID]; held {
			delete(r.junk, s.objID)
			if junk && got.CharID == p.CharID {
				return
			}
			r.rows = append(r.rows, got)
		}
		r.rows = append(r.rows, row)
		return
	}
	key := stackKey{p.CharID, s.objID, reason, other}
	if sum := r.stacks[key]; sum != nil {
		sum.Delta += delta
		sum.CountAfter = after
		return
	}
	r.stacks[key] = &row
}

// Update 把到時間的紀錄交給背景寫入。每個 tick 呼叫一次。
func (r *Recorder) Update() {
	if r == nil {
		return
	}
	now := time.Now()
	if now.Before(r.nextRows) {
		return
	}
	r.nextRows = now.Add(rowInterval)
	r.collectJunk(now.Add(-junkHold))
	if !now.Before(r.nextStacks) {
		r.nextStacks = now.Add(stackInterval)
		r.collectStacks()
	}
	if len(r.rows) == 0 {
		return
	}
	select {
	case r.batches <- r.rows:
		r.rows = nil
	default: // 資料庫跟不上：留著下次再送，超過上限才丟棄，不能拖住主迴圈
		if len(r.rows) > maxPending {
			r.log.Error("道具流向紀錄寫入太慢，捨棄暫存的紀錄", zap.Int("筆數", len(r.rows)))
			r.rows = nil
		}
	}
}

func (r *Recorder) collectStacks() {
	for _, row := range r.stacks {
		r.rows = append(r.rows, *row)
	}
	clear(r.stacks)
}

// collectJunk 把 before 以前撿到、還留著的不值錢東西交出去寫入。
func (r *Recorder) collectJunk(before time.Time) {
	for id, row := range r.junk {
		if !row.At.After(before) {
			r.rows = append(r.rows, row)
			delete(r.junk, id)
		}
	}
}

// Close 寫完剩下的紀錄並停止背景寫入，最多等待 closeTimeout。之後不可再使用。
func (r *Recorder) Close() {
	if r == nil {
		return
	}
	timeout := time.After(closeTimeout)
	r.collectStacks()
	r.collectJunk(time.Now())
	if len(r.rows) > 0 {
		select {
		case r.batches <- r.rows:
		case <-timeout:
			r.log.Error("關閉時道具流向紀錄來不及寫入", zap.Int("筆數", len(r.rows)))
			return
		}
	}
	close(r.batches)
	select {
	case <-r.done:
	case <-timeout:
		r.log.Error("關閉時道具流向紀錄來不及寫完")
	}
}

// write 是背景寫入迴圈，同時負責清除過期紀錄；batches 關閉後結束。
func (r *Recorder) write() {
	defer close(r.done)
	purge := func() { guard.Run(r.log, "清除過期的道具流向紀錄", r.purge) }
	purge()
	ticker := time.NewTicker(purgeInterval)
	defer ticker.Stop()
	for {
		select {
		case rows, ok := <-r.batches:
			if !ok {
				return
			}
			guard.Run(r.log, "寫入道具流向紀錄", func() { r.insert(rows) })
		case <-ticker.C:
			purge()
		}
	}
}

func (r *Recorder) insert(rows []persist.ItemFlowRow) {
	var err error
	for i := range writeAttempts {
		if i > 0 {
			time.Sleep(retryDelay)
		}
		ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
		err = r.store.Insert(ctx, rows)
		cancel()
		if err == nil {
			return
		}
	}
	r.log.Error("道具流向紀錄寫入失敗", zap.Int("筆數", len(rows)), zap.Error(err))
}

func (r *Recorder) purge() {
	if r.retention <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), purgeTimeout)
	defer cancel()
	n, err := r.store.Purge(ctx, time.Now().Add(-r.retention))
	if err != nil {
		r.log.Error("清除過期的道具流向紀錄失敗", zap.Error(err))
		return
	}
	if n > 0 {
		r.log.Info("已清除過期的道具流向紀錄", zap.Int64("天數", n))
	}
}

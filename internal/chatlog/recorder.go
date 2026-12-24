// Package chatlog 在背景把玩家的發言寫進資料庫，供事後查詢。
package chatlog

import (
	"context"
	"time"

	"github.com/l1jgo/server/internal/guard"
	"github.com/l1jgo/server/internal/persist"
	"go.uber.org/zap"
)

const (
	flushInterval = 5 * time.Second
	purgeInterval = 24 * time.Hour
	writeTimeout  = 10 * time.Second
	closeTimeout  = 10 * time.Second
	retryDelay    = time.Second
	writeAttempts = 3
	maxBatch      = 500    // 累積到這麼多筆就先寫入
	maxPending    = 10_000 // 資料庫跟不上時最多暫存的筆數

	whisperChannel = 1
)

// Store 是聊天紀錄的儲存處。
type Store interface {
	Insert(ctx context.Context, rows []persist.ChatLogRow) error
	Purge(ctx context.Context, before time.Time) (int64, error)
}

// Recorder 收下發言並在背景寫入。Record 與 Close 只能由遊戲主迴圈呼叫。
// nil 的 Recorder 可以直接使用，代表不記錄。
type Recorder struct {
	store     Store
	log       *zap.Logger
	whispers  bool
	retention time.Duration // 不大於 0 代表永久保留

	rows    chan persist.ChatLogRow
	dropped int // 尚未回報的捨棄筆數（僅主迴圈存取）
	done    chan struct{}
}

// New 建立紀錄器並啟動背景寫入；結束時必須呼叫 Close。
// whispers 決定要不要記錄密語；retentionDays 不大於 0 代表永久保留。
func New(store Store, log *zap.Logger, whispers bool, retentionDays int) *Recorder {
	r := &Recorder{
		store: store, log: log, whispers: whispers, retention: time.Duration(retentionDays) * 24 * time.Hour,
		rows: make(chan persist.ChatLogRow, maxPending),
		done: make(chan struct{}),
	}
	go r.write()
	return r
}

// Record 記錄一則發言。不等待資料庫，暫存滿了就捨棄，不能拖住主迴圈。
func (r *Recorder) Record(row persist.ChatLogRow) {
	if r == nil || row.Channel == whisperChannel && !r.whispers {
		return
	}
	select {
	case r.rows <- row:
		r.reportDropped()
	default:
		r.dropped++
	}
}

func (r *Recorder) reportDropped() {
	if r.dropped > 0 {
		r.log.Error("聊天紀錄寫入太慢，已捨棄部分紀錄", zap.Int("筆數", r.dropped))
		r.dropped = 0
	}
}

// Close 寫完剩下的紀錄並停止背景寫入，最多等待 closeTimeout。之後不可再使用。
func (r *Recorder) Close() {
	if r == nil {
		return
	}
	r.reportDropped()
	close(r.rows)
	select {
	case <-r.done:
	case <-time.After(closeTimeout):
		r.log.Error("關閉時聊天紀錄來不及寫完")
	}
}

// write 是背景寫入迴圈，同時負責清除過期紀錄；rows 關閉後結束。
func (r *Recorder) write() {
	defer close(r.done)
	purge := func() { guard.Run(r.log, "清除過期的聊天紀錄", r.purge) }
	purge()
	flushTick, purgeTick := time.NewTicker(flushInterval), time.NewTicker(purgeInterval)
	defer flushTick.Stop()
	defer purgeTick.Stop()

	var batch []persist.ChatLogRow
	flush := func() {
		if len(batch) > 0 {
			guard.Run(r.log, "寫入聊天紀錄", func() { r.insert(batch) })
			batch = batch[:0]
		}
	}
	for {
		select {
		case row, ok := <-r.rows:
			if !ok {
				flush()
				return
			}
			if batch = append(batch, row); len(batch) >= maxBatch {
				flush()
			}
		case <-flushTick.C:
			flush()
		case <-purgeTick.C:
			purge()
		}
	}
}

func (r *Recorder) insert(rows []persist.ChatLogRow) {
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
	r.log.Error("聊天紀錄寫入失敗", zap.Int("筆數", len(rows)), zap.Error(err))
}

func (r *Recorder) purge() {
	if r.retention <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	n, err := r.store.Purge(ctx, time.Now().Add(-r.retention))
	if err != nil {
		r.log.Error("清除過期的聊天紀錄失敗", zap.Error(err))
		return
	}
	if n > 0 {
		r.log.Info("已清除過期的聊天紀錄", zap.Int64("筆數", n))
	}
}

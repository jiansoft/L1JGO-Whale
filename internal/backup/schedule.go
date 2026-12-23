package backup

import (
	"context"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/l1jgo/server/internal/guard"
	"go.uber.org/zap"
)

// retryAfter 是備份失敗後多久再試。
const retryAfter = 10 * time.Minute

// Schedule 是自動備份的設定。
type Schedule struct {
	Dir      string
	Interval time.Duration
	KeepDays int // 保留天數，0 = 永久保留
	Log      *zap.Logger

	create func(ctx context.Context, now time.Time) (string, error)
}

// Start 在背景定期備份，回傳的函式會中止進行中的備份並等它結束。
// 以最近一份備份的時間為準，所以伺服器不必整天開著：開機時若已超過間隔就立刻備份。
func (s Schedule) Start(pool *pgxpool.Pool) (stop func()) {
	s.Interval = max(s.Interval, time.Minute) // 設定成 0 或負值時不可連續不停地備份
	s.create = func(ctx context.Context, now time.Time) (string, error) {
		return Create(ctx, pool, s.Dir, now)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.run(ctx)
	}()
	return func() {
		cancel()
		<-done
	}
}

func (s Schedule) run(ctx context.Context) {
	wait := s.untilNext(time.Now())
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
			wait = min(retryAfter, s.Interval) // 發生異常時和備份失敗一樣，稍後再試
			guard.Run(s.Log, "資料庫備份", func() { wait = s.backup(ctx) })
		}
	}
}

// untilNext 回傳距離下次備份的時間。
func (s Schedule) untilNext(now time.Time) time.Duration {
	times, err := list(s.Dir)
	if err != nil || len(times) == 0 {
		return 0
	}
	// 電腦時間往回調時，未來時間的備份不能讓下一次備份無限延後
	return min(max(0, times[len(times)-1].Add(s.Interval).Sub(now)), s.Interval)
}

// backup 備份一次並清掉過期的檔案，回傳多久後再做下一次。
func (s Schedule) backup(ctx context.Context) time.Duration {
	start := time.Now()
	path, err := s.create(ctx, start)
	if ctx.Err() != nil {
		return 0
	}
	if err != nil {
		s.Log.Error("資料庫備份失敗，稍後再試", zap.Duration("retry_after", min(retryAfter, s.Interval)), zap.Error(err))
		return min(retryAfter, s.Interval)
	}
	var size int64
	if info, err := os.Stat(path); err == nil {
		size = info.Size()
	}
	s.Log.Info("資料庫備份完成", zap.String("file", path), zap.Int64("bytes", size), zap.Duration("took", time.Since(start)))
	// 新備份成功後才刪舊的
	if s.KeepDays > 0 {
		if err := prune(s.Dir, start.AddDate(0, 0, -s.KeepDays)); err != nil {
			s.Log.Warn("刪除過期備份失敗", zap.Error(err))
		}
	}
	return s.Interval
}

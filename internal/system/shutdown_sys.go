package system

import (
	"fmt"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// ShutdownSystem 倒數關閉伺服器，過程中對全服公告剩餘時間。
type ShutdownSystem struct {
	world     *world.State
	active    bool
	remaining time.Duration
	done      chan struct{}
}

func NewShutdownSystem(ws *world.State) *ShutdownSystem {
	return &ShutdownSystem{world: ws, done: make(chan struct{}, 1)}
}

func (s *ShutdownSystem) Phase() coresys.Phase { return coresys.PhaseUpdate }

// Done 在倒數結束時收到一個通知，由遊戲主迴圈執行存檔與關閉。
func (s *ShutdownSystem) Done() <-chan struct{} { return s.done }

// Schedule 開始倒數；已在倒數時改用新的時間。
func (s *ShutdownSystem) Schedule(after time.Duration) {
	s.active, s.remaining = true, after
	if after > 0 {
		s.announce(after)
	}
}

// Cancel 取消倒數；沒有在倒數時回傳 false。
func (s *ShutdownSystem) Cancel() bool {
	if !s.active {
		return false
	}
	s.active = false
	handler.Announce(s.world, "[公告] 伺服器關閉已取消。")
	return true
}

func (s *ShutdownSystem) Update(dt time.Duration) {
	if !s.active {
		return
	}
	before := s.remaining
	s.remaining -= dt
	if s.remaining <= 0 {
		s.active = false
		select {
		case s.done <- struct{}{}:
		default: // 主迴圈已經收到過通知
		}
		return
	}
	if at := nextNotice(before); s.remaining <= at {
		s.announce(at)
	}
}

func (s *ShutdownSystem) announce(left time.Duration) {
	text := fmt.Sprintf("%d 秒", int(left.Seconds()))
	if left >= time.Minute {
		text = fmt.Sprintf("%d 分鐘", int(left.Minutes()))
	}
	handler.Announce(s.world, "[公告] 伺服器將在 "+text+"後關閉，請到安全的地方並登出遊戲。")
}

// nextNotice 回傳剩餘時間少於 left 之後，下一個要公告的時間點：
// 一小時以上每小時、十分鐘以上每十分鐘、之後每分鐘，最後是 30、10 與倒數 5 秒。
func nextNotice(left time.Duration) time.Duration {
	for _, step := range []time.Duration{time.Hour, 10 * time.Minute, time.Minute} {
		if left > step {
			return (left - 1).Truncate(step)
		}
	}
	for _, at := range []time.Duration{30 * time.Second, 10 * time.Second} {
		if left > at {
			return at
		}
	}
	return min((left - 1).Truncate(time.Second), 5*time.Second)
}

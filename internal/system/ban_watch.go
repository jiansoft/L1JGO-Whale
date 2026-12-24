package system

import (
	"context"
	"errors"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/guard"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/ipban"
	"github.com/l1jgo/server/internal/persist"
	"go.uber.org/zap"
)

const banCheckInterval = 5 * time.Second

// Bans 是一次查詢的結果。
type Bans struct {
	Accounts []string   // 已封鎖但仍在線上的帳號
	IPs      ipban.List // 封鎖的 IP
}

// FetchBans 回傳從資料庫查詢封鎖名單的函式。
func FetchBans(accounts *persist.AccountRepo, ips *persist.IPBanRepo) func(context.Context) (Bans, error) {
	return func(ctx context.Context) (b Bans, err error) {
		if b.Accounts, err = accounts.BannedOnline(ctx); err == nil {
			b.IPs, err = ips.IPs(ctx)
		}
		return b, err
	}
}

// BanWatchSystem 套用封鎖名單：剛被封鎖的帳號與 IP 斷線。GM 指令和管理網頁（另一個程式）都只改資料庫，
// 所以在背景定期查詢，結果交給遊戲主迴圈處理。
type BanWatchSystem struct {
	sessions handler.SessionManager
	fetch    func(context.Context) (Bans, error)
	log      *zap.Logger
	results  chan Bans
}

func NewBanWatchSystem(sessions handler.SessionManager, fetch func(context.Context) (Bans, error), log *zap.Logger) *BanWatchSystem {
	return &BanWatchSystem{sessions: sessions, fetch: fetch, log: log, results: make(chan Bans)}
}

func (s *BanWatchSystem) Phase() coresys.Phase { return coresys.PhaseUpdate }

func (s *BanWatchSystem) Update(_ time.Duration) {
	select {
	case bans := <-s.results:
		for _, account := range bans.Accounts {
			if s.sessions.KickAccount(account) > 0 {
				s.log.Info("帳號已被封鎖，強制斷線", zap.String("account", account))
			}
		}
		if n := s.sessions.BlockIPs(bans.IPs); n > 0 {
			s.log.Info("IP 已被封鎖，強制斷線", zap.Int("連線數", n))
		}
	default:
	}
}

// Start 開始在背景查詢，回傳的函式會停止並等它結束。
func (s *BanWatchSystem) Start() (stop func()) {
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

func (s *BanWatchSystem) run(ctx context.Context) {
	ticker := time.NewTicker(banCheckInterval)
	defer ticker.Stop()
	failing := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		bans, err := s.query(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil && !failing { // 資料庫中斷期間只記一次
			s.log.Warn("查詢封鎖名單失敗", zap.Error(err))
		}
		if failing = err != nil; failing {
			continue // 沿用原本的名單
		}
		select {
		case s.results <- bans:
		case <-ctx.Done():
			return
		}
	}
}

func (s *BanWatchSystem) query(ctx context.Context) (bans Bans, err error) {
	ctx, cancel := context.WithTimeout(ctx, banCheckInterval)
	defer cancel()
	if !guard.Run(s.log, "查詢封鎖名單", func() { bans, err = s.fetch(ctx) }) { // 發生異常時下一輪再查
		err = errors.New("查詢時發生異常")
	}
	return bans, err
}

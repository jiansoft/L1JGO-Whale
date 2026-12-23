package system

import (
	"context"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/guard"
	"github.com/l1jgo/server/internal/handler"
	"go.uber.org/zap"
)

const banCheckInterval = 5 * time.Second

// BanWatchSystem 讓剛被封鎖的線上帳號斷線。管理網頁是另一個程式，只能改資料庫，
// 所以在背景定期查詢，結果交給遊戲主迴圈處理。
type BanWatchSystem struct {
	sessions handler.SessionManager
	fetch    func(context.Context) ([]string, error) // 已封鎖但仍在線上的帳號
	log      *zap.Logger
	accounts chan []string
}

func NewBanWatchSystem(sessions handler.SessionManager, fetch func(context.Context) ([]string, error), log *zap.Logger) *BanWatchSystem {
	return &BanWatchSystem{sessions: sessions, fetch: fetch, log: log, accounts: make(chan []string)}
}

func (s *BanWatchSystem) Phase() coresys.Phase { return coresys.PhaseUpdate }

func (s *BanWatchSystem) Update(_ time.Duration) {
	select {
	case accounts := <-s.accounts:
		for _, account := range accounts {
			if s.sessions.KickAccount(account) > 0 {
				s.log.Info("帳號已被封鎖，強制斷線", zap.String("account", account))
			}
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
		accounts, err := s.query(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil && !failing { // 資料庫中斷期間只記一次
			s.log.Warn("查詢封鎖帳號失敗", zap.Error(err))
		}
		failing = err != nil
		if len(accounts) == 0 {
			continue
		}
		select {
		case s.accounts <- accounts:
		case <-ctx.Done():
			return
		}
	}
}

func (s *BanWatchSystem) query(ctx context.Context) (accounts []string, err error) {
	ctx, cancel := context.WithTimeout(ctx, banCheckInterval)
	defer cancel()
	guard.Run(s.log, "查詢封鎖帳號", func() { accounts, err = s.fetch(ctx) }) // 發生異常時下一輪再查
	return accounts, err
}

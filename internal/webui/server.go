// Package webui 是唯讀狀態網頁：直接讀 PostgreSQL 與遊戲目錄的資料檔，不連接遊戲行程。
package webui

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"time"
)

// Run 啟動唯讀狀態網頁，阻塞到收到中斷訊號或伺服器出錯。
func Run(args []string) error {
	cfg, serverName, err := loadConfig(args)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	data, err := loadGameData(cfg.GameDir)
	if err != nil {
		return err
	}
	st, err := newStore(ctx, cfg.DSN)
	if err != nil {
		return err
	}
	defer st.pool.Close()
	if err := st.pool.Ping(ctx); err != nil {
		return err
	}
	a, err := newApp(cfg, serverName, st, data)
	if err != nil {
		return err
	}

	if cfg.ClientDir != "" {
		if a.icons, err = openIconStore(cfg.ClientDir); err != nil {
			return err
		}
		slog.Info("道具圖示已載入", "count", len(a.icons.entries))
	}

	srv := &http.Server{Addr: cfg.Addr, Handler: a.routes(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			slog.Warn("關閉逾時", "err", err)
		}
	}()

	slog.Info("Web UI 啟動", "url", "http://"+cfg.Addr, "items", len(data.items))
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

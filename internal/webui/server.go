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
	if cfg.ExportIcons {
		return runExport(cfg)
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

	if a.icons, err = openIcons(cfg); err != nil {
		return err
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

// openIcons 優先用匯出好的圖示目錄，其次直接讀客戶端；都沒有就不顯示圖示。
func openIcons(cfg config) (iconSource, error) {
	dir, err := openDirIcons(cfg.IconsDir)
	if err != nil {
		return nil, err
	}
	if dir != nil {
		slog.Info("道具圖示已載入", "dir", cfg.IconsDir, "count", len(dir.ids))
		return dir, nil
	}
	if cfg.ClientDir == "" {
		slog.Warn("沒有道具圖示：找不到圖示目錄，也未指定 -client-dir", "dir", cfg.IconsDir)
		return noIcons{}, nil
	}
	client, err := openIconStore(cfg.ClientDir)
	if err != nil {
		return nil, err
	}
	slog.Info("道具圖示已載入", "client", cfg.ClientDir, "count", len(client.entries))
	return client, nil
}

func runExport(cfg config) error {
	if cfg.ClientDir == "" {
		return errors.New("-export-icons 需要 -client-dir")
	}
	src, err := openIconStore(cfg.ClientDir)
	if err != nil {
		return err
	}
	written, failed, err := exportIcons(src, cfg.IconsDir)
	if err != nil {
		return err
	}
	slog.Info("圖示匯出完成", "dir", cfg.IconsDir, "written", written, "failed", failed)
	return nil
}

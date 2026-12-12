// Package webui 是唯讀狀態網頁：直接讀 PostgreSQL 與遊戲目錄的資料檔，不連接遊戲行程。
package webui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

// Run 啟動唯讀狀態網頁，阻塞到 ctx 取消或伺服器出錯。
func Run(ctx context.Context, logger *slog.Logger, args []string) error {
	cfg, serverName, err := loadConfig(args)
	if err != nil {
		return err
	}
	if cfg.ExportIcons {
		return runExport(logger, cfg)
	}

	data, err := loadGameData(cfg.GameDir)
	if err != nil {
		return err
	}
	st, err := newStore(ctx, cfg.DSN)
	if err != nil {
		return fmt.Errorf("建立資料庫連線池: %w", err)
	}
	defer st.pool.Close()
	if err := st.pool.Ping(ctx); err != nil {
		return fmt.Errorf("連線資料庫: %w", err)
	}
	a, err := newApp(logger, cfg, serverName, st, data)
	if err != nil {
		return fmt.Errorf("載入頁面樣板: %w", err)
	}
	if a.icons, err = openIcons(logger, cfg); err != nil {
		return fmt.Errorf("載入道具圖示: %w", err)
	}

	logger.Info("Web UI 啟動", "url", "http://"+cfg.Addr, "items", len(data.items))
	return serve(ctx, &http.Server{
		Addr:              cfg.Addr,
		Handler:           a.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	})
}

// serve 執行到 ctx 取消為止，並等進行中的請求處理完才返回。
func serve(ctx context.Context, srv *http.Server) error {
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()

	select {
	case err := <-errCh:
		return fmt.Errorf("監聽 %s: %w", srv.Addr, err)
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

// openIcons 優先用匯出好的圖示目錄，其次直接讀客戶端；都沒有就不顯示圖示。
func openIcons(logger *slog.Logger, cfg config) (iconSource, error) {
	dir, err := openDirIcons(cfg.IconsDir)
	if err != nil {
		return nil, err
	}
	if dir != nil {
		logger.Info("道具圖示已載入", "dir", cfg.IconsDir, "count", len(dir.ids))
		return dir, nil
	}
	if cfg.ClientDir == "" {
		logger.Warn("沒有道具圖示：找不到圖示目錄，也未指定 -client-dir", "dir", cfg.IconsDir)
		return noIcons{}, nil
	}
	client, err := openIconStore(cfg.ClientDir)
	if err != nil {
		return nil, err
	}
	logger.Info("道具圖示已載入", "client", cfg.ClientDir, "count", len(client.entries))
	return client, nil
}

func runExport(logger *slog.Logger, cfg config) error {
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
	logger.Info("圖示匯出完成", "dir", cfg.IconsDir, "written", written, "failed", failed)
	return nil
}

// Package webui 是狀態網頁：直接讀 PostgreSQL 與遊戲目錄的資料檔，不連接遊戲行程。
// 預設唯讀；設定管理密碼後多三個寫入功能：新增倉庫道具（additem.go）、
// 修改角色能力值（editstats.go）與編輯 Buff（editbuffs.go）。
package webui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/l1jgo/server/internal/scripting"
	"go.uber.org/zap"
)

// Run 啟動狀態網頁，阻塞到 ctx 取消或伺服器出錯。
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
	if a.monsterImgs, err = openMonsterImages(logger, cfg); err != nil {
		return fmt.Errorf("載入怪物圖片: %w", err)
	}

	if cfg.AdminPassword != "" {
		writer, err := newPGWriter(ctx, cfg.DSN)
		if err != nil {
			return fmt.Errorf("建立寫入連線池: %w", err)
		}
		defer writer.pool.Close()
		a.writer = writer
		logger.Info("已啟用管理功能（新增倉庫道具、修改角色）")

		// 升級的 HP/MP 增加量沿用遊戲的 Lua 公式；載入失敗只停用這個選項
		engine, err := scripting.NewEngine(filepath.Join(cfg.GameDir, "scripts"), zap.NewNop())
		if err != nil {
			logger.Warn("載入腳本失敗，停用依等級增減 HP/MP 與 Buff 編輯", "err", err)
		} else {
			defer engine.Close()
			var mu sync.Mutex // Lua VM 不可併發使用
			a.buffEffect = func(skillID, level int) *scripting.BuffEffect {
				mu.Lock()
				defer mu.Unlock()
				return engine.GetBuffEffect(skillID, level)
			}
			a.levelUp = func(classType, con, wis int16) (int, int) {
				mu.Lock()
				defer mu.Unlock()
				r := engine.CalcLevelUp(int(classType), int(con), int(wis))
				return r.HP, r.MP
			}
		}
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

	// 怪物圖片：圖鑑裡每種怪物的 gfx_id
	data, err := loadGameData(cfg.GameDir)
	if err != nil {
		return err
	}
	sprites, err := openSpriteStore(cfg.ClientDir)
	if err != nil {
		logger.Warn("略過怪物圖片", "err", err) // 圖示已匯出，客戶端缺少 Sprite 檔不算失敗
		return nil
	}
	mw, mm, err := exportMonsterImages(sprites, data.cat.gfxIDs(), cfg.IconsDir)
	if err != nil {
		return err
	}
	logger.Info("怪物圖片匯出完成", "dir", filepath.Join(cfg.IconsDir, monsterImageDir), "written", mw, "missing", mm)
	return nil
}

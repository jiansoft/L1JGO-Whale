// Package webui 是狀態網頁：直接讀 PostgreSQL 與遊戲目錄的資料檔，不連接遊戲行程。
// 預設唯讀；設定管理密碼後多了寫入功能：新增與刪除道具（additem.go）、
// 補回遺失的道具（restoreitem.go）、修改角色能力值（editstats.go）、編輯 Buff（editbuffs.go）
// 與封鎖帳號（ban.go）。
package webui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"time"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/combat"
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
	var writer *pgWriter
	if cfg.AdminPassword != "" {
		if writer, err = newPGWriter(ctx, cfg.DSN); err != nil {
			return fmt.Errorf("建立寫入連線池: %w", err)
		}
		defer writer.pool.Close()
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

	if writer != nil {
		a.writer = writer
		logger.Info("已啟用管理功能（新增倉庫道具、修改角色）")

		// Buff 加成是 Go 內建的表（與遊戲伺服器相同），不需要腳本
		a.buffEffect = combat.BuffEffectFor

		a.levelUp = levelUpGain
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

// levelUpGain 是升一級的 HP/MP 增加量，與遊戲伺服器共用同一份公式。
func levelUpGain(c character, con, wis int16, baseHP, baseMP int64) (hp, mp int) {
	bonus := charcalc.InitialStatsFrom(c.InitialStats).Bonus(int(c.ClassType))
	r := bonus.LevelUpWithin(int(c.ClassType), int(con), int(wis), int(baseHP), int(baseMP))
	return r.HP, r.MP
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

package persist

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/l1jgo/server/internal/config"
	"go.uber.org/zap"
)

// DB wraps a pgx connection pool.
type DB struct {
	Pool *pgxpool.Pool
	log  *zap.Logger

	offlineEdits atomic.Uint64 // 不經過角色本人、直接改資料庫裡角色資料的次數
}

// edited 記下剛才直接改過資料庫裡的角色。那個角色可能正在登入，讀到一半的資料要重讀。
func (db *DB) edited() { db.offlineEdits.Add(1) }

// spareConns 是多備幾條連線：剛好有連線到期時，主迴圈存檔不用等新的連線建好。
const spareConns = 3

// poolConfig 把設定檔換成連線池的設定。建立一條連線要一百多毫秒，以前所有的連線同時建立、同時到期，
// 每隔半小時到兩小時主迴圈就會卡一下；所以讓到期的時間錯開，由連線池在背景先補好。
func poolConfig(cfg config.DatabaseConfig) (*pgxpool.Config, error) {
	c, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	c.MaxConns = int32(cfg.MaxOpenConns)
	c.MinConns = int32(min(cfg.MaxIdleConns+spareConns, cfg.MaxOpenConns))
	c.MaxConnLifetime, c.MaxConnLifetimeJitter = cfg.ConnMaxLifetime, cfg.ConnMaxLifetime
	return c, nil
}

func NewDB(ctx context.Context, cfg config.DatabaseConfig, log *zap.Logger) (*DB, error) {
	poolCfg, err := poolConfig(cfg)
	if err != nil {
		return nil, err
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("connect to db: %w", err)
	}

	// Verify connection
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping db: %w", err)
	}

	return &DB{Pool: pool, log: log}, nil
}

func (db *DB) Close() {
	db.Pool.Close()
}

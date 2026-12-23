package persist

import (
	"context"
	"embed"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrations embed.FS

// RunMigrations applies all pending database migrations.
func RunMigrations(ctx context.Context, pool *pgxpool.Pool) error {
	return MigrateTo(ctx, pool, goose.MaxVersion)
}

// LatestMigration 回傳這個版本的伺服器內建的最新資料庫版本。
func LatestMigration() (int64, error) {
	goose.SetBaseFS(migrations)
	// 內建的 migration 至少有一個，成功時清單不會是空的，且依版本由小到大排序
	all, err := goose.CollectMigrations("migrations", 0, goose.MaxVersion)
	if err != nil {
		return 0, fmt.Errorf("collect migrations: %w", err)
	}
	return all[len(all)-1].Version, nil
}

// MigrateTo 把資料庫升級到指定版本；已經更新的版本不會降級。
func MigrateTo(ctx context.Context, pool *pgxpool.Pool, version int64) error {
	goose.SetLogger(goose.NopLogger())
	goose.SetBaseFS(migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("set dialect: %w", err)
	}

	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()

	if err := goose.UpToContext(ctx, db, "migrations", version); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}

	return nil
}

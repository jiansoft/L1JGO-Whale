package persist

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// DragonPortal 是一個開著的龍之門扉或隱匿的巨龍谷入口。
type DragonPortal struct {
	Slot      int16 // 副本編號，見 040_dragon_portals.sql
	Stage     int16 // 已打倒幾個階段的龍
	X, Y      int32
	MapID     int16
	Heading   int16
	ExpiresAt time.Time
}

// DragonRepo 保存屠龍副本的進度。
type DragonRepo struct {
	db *DB
}

func NewDragonRepo(db *DB) *DragonRepo {
	return &DragonRepo{db: db}
}

// LoadAll 載入所有開著的門，依編號排序。
func (r *DragonRepo) LoadAll(ctx context.Context) ([]DragonPortal, error) {
	rows, err := r.db.Pool.Query(ctx,
		`SELECT slot, stage, x, y, map_id, heading, expires_at FROM dragon_portals ORDER BY slot`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[DragonPortal])
}

// Save 寫入一個門的狀態，已存在就覆寫。
func (r *DragonRepo) Save(ctx context.Context, p DragonPortal) error {
	_, err := r.db.Pool.Exec(ctx,
		`INSERT INTO dragon_portals (slot, stage, x, y, map_id, heading, expires_at) VALUES ($1, $2, $3, $4, $5, $6, $7)
		 ON CONFLICT (slot) DO UPDATE SET stage = $2, x = $3, y = $4, map_id = $5, heading = $6, expires_at = $7`,
		p.Slot, p.Stage, p.X, p.Y, p.MapID, p.Heading, p.ExpiresAt)
	return err
}

// Delete 移除已關閉的門。
func (r *DragonRepo) Delete(ctx context.Context, slot int16) error {
	_, err := r.db.Pool.Exec(ctx, `DELETE FROM dragon_portals WHERE slot = $1`, slot)
	return err
}

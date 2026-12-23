package persist

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// ItemFlowRow 是一筆道具流向紀錄：某個角色背包裡的一項道具在何時、因為什麼增減。
type ItemFlowRow struct {
	At          time.Time
	CharID      int32
	CharName    string
	ObjID       int32
	ItemID      int32
	ItemName    string
	Delta       int64 // 增減數量；0 代表只有強化值改變
	CountAfter  int32
	EnchantFrom int16
	Enchant     int16
	Reason      string
	Other       string // 對象（交易對方、怪物等）
	MapID       int32
	X, Y        int32
}

var itemFlowColumns = []string{
	"created_at", "char_id", "char_name", "obj_id", "item_id", "item_name", "delta", "count_after",
	"enchant_from", "enchant_lvl", "reason", "other", "map_id", "x", "y",
}

// ItemFlowRepo 存取道具流向紀錄。
type ItemFlowRepo struct {
	db *DB
}

func NewItemFlowRepo(db *DB) *ItemFlowRepo { return &ItemFlowRepo{db: db} }

// Insert 整批寫入；全部成功或全部不寫入。
func (r *ItemFlowRepo) Insert(ctx context.Context, rows []ItemFlowRow) error {
	_, err := r.db.Pool.CopyFrom(ctx, pgx.Identifier{"item_flow"}, itemFlowColumns,
		pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) {
			e := &rows[i]
			return []any{e.At, e.CharID, e.CharName, e.ObjID, e.ItemID, e.ItemName, e.Delta, e.CountAfter,
				e.EnchantFrom, e.Enchant, e.Reason, e.Other, e.MapID, e.X, e.Y}, nil
		}))
	return err
}

// Purge 刪除 before 之前的紀錄，回傳刪除筆數。
func (r *ItemFlowRepo) Purge(ctx context.Context, before time.Time) (int64, error) {
	tag, err := r.db.Pool.Exec(ctx, `DELETE FROM item_flow WHERE created_at < $1`, before)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

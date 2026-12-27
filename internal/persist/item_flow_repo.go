package persist

import (
	"context"
	"fmt"
	"slices"
	"strings"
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

// ItemFlowRepo 存取道具流向紀錄。資料按天（UTC）分開存，見 migrations/047_item_flow_days.sql。
// 只給一個 goroutine 用。
type ItemFlowRepo struct {
	db     *DB
	opened string // 最後一個已經準備好的日期
}

func NewItemFlowRepo(db *DB) *ItemFlowRepo { return &ItemFlowRepo{db: db} }

// itemFlowPart 是每一天的資料表名稱：前綴加上日期。
const itemFlowPart = "item_flow_p"

// open 準備好存放 at 那一天的地方。
func (r *ItemFlowRepo) open(ctx context.Context, at time.Time) error {
	day := at.UTC().Format(time.DateOnly)
	if day == r.opened {
		return nil
	}
	if _, err := r.db.Pool.Exec(ctx, `SELECT item_flow_open($1::text::date)`, day); err != nil {
		return fmt.Errorf("準備存放 %s 的道具流向紀錄: %w", day, err)
	}
	r.opened = day
	return nil
}

// Insert 整批寫入；全部成功或全部不寫入。
func (r *ItemFlowRepo) Insert(ctx context.Context, rows []ItemFlowRow) error {
	for i := range rows {
		if err := r.open(ctx, rows[i].At); err != nil {
			return err
		}
	}
	_, err := r.db.Pool.CopyFrom(ctx, pgx.Identifier{"item_flow"}, itemFlowColumns,
		pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) {
			e := &rows[i]
			return []any{e.At, e.CharID, e.CharName, e.ObjID, e.ItemID, e.ItemName, e.Delta, e.CountAfter,
				e.EnchantFrom, e.Enchant, e.Reason, e.Other, e.MapID, e.X, e.Y}, nil
		}))
	return err
}

// Purge 丟掉整天都在 before 之前的紀錄，回傳丟掉幾天。
func (r *ItemFlowRepo) Purge(ctx context.Context, before time.Time) (int64, error) {
	rows, err := r.db.Pool.Query(ctx, `SELECT inhrelid::regclass::text FROM pg_inherits WHERE inhparent = 'item_flow'::regclass`)
	if err != nil {
		return 0, err
	}
	parts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	parts = slices.DeleteFunc(parts, func(part string) bool {
		day, err := time.Parse("20060102", strings.TrimPrefix(part, itemFlowPart))
		return err != nil || day.AddDate(0, 0, 1).After(before) // 那一天還有要留的，或不是自己開的
	})
	for i, part := range parts {
		if _, err := r.db.Pool.Exec(ctx, `DROP TABLE `+pgx.Identifier{part}.Sanitize()); err != nil {
			return int64(i), fmt.Errorf("丟掉 %s: %w", part, err)
		}
	}
	return int64(len(parts)), nil
}

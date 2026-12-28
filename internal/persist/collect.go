package persist

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// collect 執行查詢並把每一列讀成一個 T，沒有資料時是 nil。fields 依欄位順序回傳要寫進去的位置。
func collect[T any](ctx context.Context, q querier, fields func(*T) []any, sql string, args ...any) ([]T, error) {
	rows, _ := q.Query(ctx, sql, args...) // 查詢的錯誤由 AppendRows 回報
	return pgx.AppendRows([]T(nil), rows, func(row pgx.CollectableRow) (v T, err error) {
		err = row.Scan(fields(&v)...)
		return v, err
	})
}

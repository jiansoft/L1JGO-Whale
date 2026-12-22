package persist

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// TownRow 是村莊的營業狀況與村長。
type TownRow struct {
	TownID     int32
	LeaderID   int32 // 0 = 沒有村長
	LeaderName string
	TaxRate    int32 // 固定稅以外的村莊稅率
}

// TownResident 是線上玩家尚未存檔的居民資料。
type TownResident struct {
	CharID       int32
	HomeTownID   int32
	Contribution int32
}

// TownRepo 村莊持久化。
type TownRepo struct {
	db *DB
}

func NewTownRepo(db *DB) *TownRepo {
	return &TownRepo{db: db}
}

// LoadAll 載入所有村莊。
func (r *TownRepo) LoadAll(ctx context.Context) ([]TownRow, error) {
	rows, err := r.db.Pool.Query(ctx, `SELECT town_id, leader_id, leader_name, tax_rate FROM towns ORDER BY town_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[TownRow])
}

// AddSales 累加村莊的營業額與稅收。
func (r *TownRepo) AddSales(ctx context.Context, townID int32, sales, tax, fixTax int64) error {
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE towns SET sales_money = sales_money + $2, town_tax = town_tax + $3, town_fix_tax = town_fix_tax + $4
		 WHERE town_id = $1`, townID, sales, tax, fixTax)
	return err
}

// StartDay 遊戲中換日：套用預約的稅率，今天的營業額變成昨天的。
func (r *TownRepo) StartDay(ctx context.Context) error {
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE towns SET tax_rate = tax_rate_reserved, sales_money_yesterday = sales_money, sales_money = 0`)
	return err
}

// settleSteps 依序是：選出貢獻最高的居民當村長、依貢獻分配固定稅、清空村莊帳目、重設所有人的貢獻。
var settleSteps = []string{
	`UPDATE towns t SET leader_id = COALESCE(l.id, 0), leader_name = COALESCE(l.name, '')
	 FROM towns o LEFT JOIN LATERAL (
	     SELECT id, name FROM characters WHERE home_town_id = o.town_id AND deleted_at IS NULL
	     ORDER BY contribution DESC, id LIMIT 1) l ON true
	 WHERE t.town_id = o.town_id`,
	`UPDATE characters c SET town_pay = LEAST(ROUND(c.contribution * u.unit), 2000000000)
	 FROM (SELECT t.town_id, COALESCE(FLOOR(t.town_fix_tax::numeric / NULLIF(SUM(r.contribution), 0) * 100) / 100, 0) AS unit
	       FROM towns t JOIN characters r ON r.home_town_id = t.town_id AND r.deleted_at IS NULL
	       GROUP BY t.town_id, t.town_fix_tax) u
	 WHERE c.home_town_id = u.town_id`,
	`UPDATE towns SET tax_rate = 0, tax_rate_reserved = 0, sales_money_yesterday = sales_money, sales_money = 0,
	     town_tax = 0, town_fix_tax = 0`,
	`UPDATE characters SET contribution = 0, home_town_id = GREATEST(home_town_id, 0)
	 WHERE contribution <> 0 OR home_town_id < 0`,
}

// SettleMonth 每月結算：選出村長，把固定稅依貢獻分給居民。online 是線上玩家的最新資料，回傳他們分到的福利金。
func (r *TownRepo) SettleMonth(ctx context.Context, online []TownResident) (map[int32]int32, error) {
	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())

	ids := make([]int32, len(online))
	homes := make([]int32, len(online))
	contributions := make([]int32, len(online))
	for i, p := range online {
		ids[i], homes[i], contributions[i] = p.CharID, p.HomeTownID, p.Contribution
	}
	if _, err := tx.Exec(ctx,
		`UPDATE characters c SET home_town_id = o.home, contribution = o.contribution
		 FROM unnest($1::int[], $2::int[], $3::int[]) AS o(id, home, contribution) WHERE c.id = o.id`,
		ids, homes, contributions); err != nil {
		return nil, err
	}
	for _, sql := range settleSteps {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return nil, err
		}
	}
	rows, err := tx.Query(ctx, `SELECT id, town_pay FROM characters WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	pays := make(map[int32]int32, len(online))
	var id, pay int32
	if _, err := pgx.ForEachRow(rows, []any{&id, &pay}, func() error {
		pays[id] = pay
		return nil
	}); err != nil {
		return nil, err
	}
	return pays, tx.Commit(ctx)
}

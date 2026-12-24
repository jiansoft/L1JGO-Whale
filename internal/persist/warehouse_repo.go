package persist

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/l1jgo/server/internal/world"
)

// WarehouseItem represents a single item stored in the warehouse.
type WarehouseItem struct {
	ID               int32
	AccountName      string
	CharName         string
	WhType           int16 // 3=personal, 4=elf, 5=clan, 6=character
	ItemObjID        int32
	ItemID           int32
	Count            int32
	EnchantLvl       int16
	Bless            int16
	Identified       bool
	ChargeCount      int16
	Durability       int16
	AttrEnchantKind  int16
	AttrEnchantLevel int16
	AccBonus         []int16
	InnKeyID         int32
	InnNpcID         int32
	InnHall          bool
	InnDueTime       int64
	LastUsedAt       int64
	RemainTime       int32 // 時限裝備剩餘秒數
}

type WarehouseRepo struct {
	db *DB
}

func NewWarehouseRepo(db *DB) *WarehouseRepo {
	return &WarehouseRepo{db: db}
}

// Load returns all warehouse items for an account + warehouse type.
func (r *WarehouseRepo) Load(ctx context.Context, accountName string, whType int16) ([]WarehouseItem, error) {
	rows, err := r.db.Pool.Query(ctx,
		`SELECT id, account_name, char_name, wh_type, item_id, count, enchant_lvl, bless, identified,
			item_obj_id, charge_count, durability, attr_enchant_kind, attr_enchant_level,
			inn_key_id, inn_npc_id, inn_hall, inn_due_time, last_used_at, COALESCE(acc_bonus, '{}'), remain_time
		 FROM warehouse_items WHERE account_name = $1 AND wh_type = $2`, accountName, whType,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []WarehouseItem
	for rows.Next() {
		var it WarehouseItem
		if err := rows.Scan(
			&it.ID, &it.AccountName, &it.CharName, &it.WhType,
			&it.ItemID, &it.Count, &it.EnchantLvl, &it.Bless, &it.Identified,
			&it.ItemObjID, &it.ChargeCount, &it.Durability, &it.AttrEnchantKind, &it.AttrEnchantLevel,
			&it.InnKeyID, &it.InnNpcID, &it.InnHall, &it.InnDueTime, &it.LastUsedAt, &it.AccBonus, &it.RemainTime,
		); err != nil {
			return nil, err
		}
		result = append(result, it)
	}
	return result, rows.Err()
}

// querier 是 *pgxpool.Pool 與 pgx.Tx 共同的查詢介面，讓同一段 SQL 可在交易內外使用。
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// InventorySnapshot 是要和倉庫異動在同一個交易內寫入的完整背包（異動後的狀態）。
// Java 在存入倉庫後立刻存背包；這裡更進一步讓兩者原子提交，當機時不會一邊有一邊沒有，
// 也不會兩邊都有（複製道具）。
type InventorySnapshot struct {
	CharID int32
	Inv    *world.Inventory
	Equip  *world.Equipment
}

// Deposit inserts a new item into the warehouse.
func (r *WarehouseRepo) Deposit(ctx context.Context, item WarehouseItem) (int32, error) {
	return depositWarehouse(ctx, r.db.Pool, item)
}

// AddToStack increases the count of a stackable warehouse item.
func (r *WarehouseRepo) AddToStack(ctx context.Context, whItemID int32, addCount int32) error {
	return addWarehouseStack(ctx, r.db.Pool, whItemID, addCount)
}

// Withdraw removes a warehouse item or decrements count for stackable.
// Returns true if fully removed. 庫存少於 count 時回傳錯誤且不扣除：
// 呼叫端的快取可能已過期（例如血盟倉庫被其他成員領過）。
//
// 扣數量與刪除空列在同一個交易內，刪除失敗時不會留下數量 0 的資料列。
func (r *WarehouseRepo) Withdraw(ctx context.Context, whItemID int32, count int32) (removed bool, err error) {
	err = r.inTx(ctx, func(tx pgx.Tx) error {
		removed, err = withdrawWarehouse(ctx, tx, whItemID, count)
		return err
	})
	return removed, err
}

// DepositWithInventory 新增倉庫資料列，並在同一個交易內寫入存入後的背包。
func (r *WarehouseRepo) DepositWithInventory(ctx context.Context, item WarehouseItem, snap InventorySnapshot) (id int32, err error) {
	err = r.inTx(ctx, func(tx pgx.Tx) error {
		if id, err = depositWarehouse(ctx, tx, item); err != nil {
			return err
		}
		return saveInventoryTx(ctx, tx, snap.CharID, snap.Inv, snap.Equip)
	})
	return id, err
}

// AddToStackWithInventory 增加倉庫堆疊數量，並在同一個交易內寫入存入後的背包。
func (r *WarehouseRepo) AddToStackWithInventory(ctx context.Context, whItemID, addCount int32, snap InventorySnapshot) error {
	return r.inTx(ctx, func(tx pgx.Tx) error {
		if err := addWarehouseStack(ctx, tx, whItemID, addCount); err != nil {
			return err
		}
		return saveInventoryTx(ctx, tx, snap.CharID, snap.Inv, snap.Equip)
	})
}

// WithdrawWithInventory 從倉庫取出，並在同一個交易內寫入取出後的背包。
func (r *WarehouseRepo) WithdrawWithInventory(ctx context.Context, whItemID, count int32, snap InventorySnapshot) (removed bool, err error) {
	err = r.inTx(ctx, func(tx pgx.Tx) error {
		if removed, err = withdrawWarehouse(ctx, tx, whItemID, count); err != nil {
			return err
		}
		return saveInventoryTx(ctx, tx, snap.CharID, snap.Inv, snap.Equip)
	})
	return removed, err
}

// maxWarehouseStack 是一疊道具的上限（Java L1Inventory.MAX_AMOUNT）。
const maxWarehouseStack = 2_000_000_000

// Present 把同樣的道具放進每個帳號的倉庫，全部成功或全部不寫入；不使用 item 的帳號名稱。
// 可堆疊的併入同一種道具（會超過上限的另外放一疊），不可堆疊的每件各一列。
func (r *WarehouseRepo) Present(ctx context.Context, accounts []string, item WarehouseItem, stackable bool) error {
	if !stackable {
		_, err := r.db.Pool.Exec(ctx,
			`INSERT INTO warehouse_items (account_name, char_name, wh_type, item_id, count, enchant_lvl, bless, identified, charge_count)
			 SELECT name, $2, $3, $4, 1, $5, $6, $7, $8 FROM unnest($1::text[]) AS name, generate_series(1, $9::int)`,
			accounts, item.CharName, item.WhType, item.ItemID, item.EnchantLvl, item.Bless, item.Identified, item.ChargeCount, item.Count)
		return err
	}
	_, err := r.db.Pool.Exec(ctx,
		`WITH merged AS (
			UPDATE warehouse_items SET count = count + $4 WHERE id IN (
				SELECT MIN(id) FROM warehouse_items
				WHERE account_name = ANY($1::text[]) AND wh_type = $2 AND item_id = $3 AND bless = $5 AND count <= $6
				GROUP BY account_name)
			RETURNING account_name
		 )
		 INSERT INTO warehouse_items (account_name, char_name, wh_type, item_id, count, enchant_lvl, bless, identified, charge_count)
		 SELECT name, $7, $2, $3, $4, $8, $5, $9, $10 FROM unnest($1::text[]) AS name
		 WHERE name NOT IN (SELECT account_name FROM merged)`,
		accounts, item.WhType, item.ItemID, item.Count, item.Bless, maxWarehouseStack-item.Count, item.CharName, item.EnchantLvl, item.Identified, item.ChargeCount)
	return err
}

func (r *WarehouseRepo) inTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func depositWarehouse(ctx context.Context, q querier, item WarehouseItem) (int32, error) {
	var id int32
	err := q.QueryRow(ctx,
		`INSERT INTO warehouse_items (
			account_name, char_name, wh_type, item_id, count, enchant_lvl, bless, identified,
			item_obj_id, charge_count, durability, attr_enchant_kind, attr_enchant_level,
			inn_key_id, inn_npc_id, inn_hall, inn_due_time, last_used_at, acc_bonus, remain_time
		)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20) RETURNING id`,
		item.AccountName, item.CharName, item.WhType, item.ItemID, item.Count,
		item.EnchantLvl, item.Bless, item.Identified,
		item.ItemObjID, item.ChargeCount, item.Durability, item.AttrEnchantKind, item.AttrEnchantLevel,
		item.InnKeyID, item.InnNpcID, item.InnHall, item.InnDueTime, item.LastUsedAt, nonNilBonus(item.AccBonus), item.RemainTime,
	).Scan(&id)
	return id, err
}

func addWarehouseStack(ctx context.Context, q querier, whItemID, addCount int32) error {
	tag, err := q.Exec(ctx,
		`UPDATE warehouse_items SET count = count + $1 WHERE id = $2`,
		addCount, whItemID,
	)
	if err == nil && tag.RowsAffected() != 1 {
		err = fmt.Errorf("倉庫道具 %d 不存在", whItemID)
	}
	return err
}

func withdrawWarehouse(ctx context.Context, q querier, whItemID, count int32) (bool, error) {
	var remaining int32
	err := q.QueryRow(ctx,
		`UPDATE warehouse_items SET count = count - $1 WHERE id = $2 AND count >= $1 RETURNING count`,
		count, whItemID,
	).Scan(&remaining)
	if err != nil {
		return false, fmt.Errorf("倉庫道具 %d 取出 %d 個（庫存不足或已不存在）: %w", whItemID, count, err)
	}
	if remaining > 0 {
		return false, nil
	}
	if _, err := q.Exec(ctx, `DELETE FROM warehouse_items WHERE id = $1`, whItemID); err != nil {
		return false, err
	}
	return true, nil
}

// LoadByCharName 載入角色專屬倉庫（wh_type=6），以 char_name 為主鍵。
// Java 角色倉庫以 character ID 為鍵，每個角色獨立。
func (r *WarehouseRepo) LoadByCharName(ctx context.Context, charName string, whType int16) ([]WarehouseItem, error) {
	rows, err := r.db.Pool.Query(ctx,
		`SELECT id, account_name, char_name, wh_type, item_id, count, enchant_lvl, bless, identified,
			item_obj_id, charge_count, durability, attr_enchant_kind, attr_enchant_level,
			inn_key_id, inn_npc_id, inn_hall, inn_due_time, last_used_at, COALESCE(acc_bonus, '{}'), remain_time
		 FROM warehouse_items WHERE char_name = $1 AND wh_type = $2`, charName, whType,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []WarehouseItem
	for rows.Next() {
		var it WarehouseItem
		if err := rows.Scan(
			&it.ID, &it.AccountName, &it.CharName, &it.WhType,
			&it.ItemID, &it.Count, &it.EnchantLvl, &it.Bless, &it.Identified,
			&it.ItemObjID, &it.ChargeCount, &it.Durability, &it.AttrEnchantKind, &it.AttrEnchantLevel,
			&it.InnKeyID, &it.InnNpcID, &it.InnHall, &it.InnDueTime, &it.LastUsedAt, &it.AccBonus, &it.RemainTime,
		); err != nil {
			return nil, err
		}
		result = append(result, it)
	}
	return result, rows.Err()
}

// InsertClanWarehouseHistory 寫入血盟倉庫操作歷史。
// Java: L1DwarfForClanInventory.writeHistory()
// histType: 0=存入, 1=領出
func (r *WarehouseRepo) InsertClanWarehouseHistory(ctx context.Context, clanID int32, charName string, histType int, itemName string, itemCount int32) error {
	_, err := r.db.Pool.Exec(ctx,
		`INSERT INTO clan_warehouse_history (clan_id, char_name, type, item_name, item_count)
		 VALUES ($1, $2, $3, $4, $5)`,
		clanID, charName, histType, itemName, itemCount,
	)
	return err
}

// ClanWarehouseHistoryEntry 是血盟倉庫歷史記錄。
type ClanWarehouseHistoryEntry struct {
	CharName   string
	Type       int // 0=存入, 1=領出
	ItemName   string
	ItemCount  int32
	MinutesAgo int32 // 距今多少分鐘
}

// LoadClanWarehouseHistory 載入血盟倉庫歷史（最近 3 天），並清理過期記錄。
// Java: S_PledgeWarehouseHistory — 自動刪除超過 3 天（259200000ms）的記錄。
func (r *WarehouseRepo) LoadClanWarehouseHistory(ctx context.Context, clanID int32) ([]ClanWarehouseHistoryEntry, error) {
	// 先刪除超過 3 天的記錄
	_, err := r.db.Pool.Exec(ctx,
		`DELETE FROM clan_warehouse_history WHERE clan_id = $1 AND record_time < NOW() - INTERVAL '3 days'`,
		clanID,
	)
	if err != nil {
		return nil, err
	}

	rows, err := r.db.Pool.Query(ctx,
		`SELECT char_name, type, item_name, item_count,
		        EXTRACT(EPOCH FROM (NOW() - record_time))::int / 60 AS minutes_ago
		 FROM clan_warehouse_history WHERE clan_id = $1 ORDER BY id DESC`,
		clanID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []ClanWarehouseHistoryEntry
	for rows.Next() {
		var e ClanWarehouseHistoryEntry
		if err := rows.Scan(&e.CharName, &e.Type, &e.ItemName, &e.ItemCount, &e.MinutesAgo); err != nil {
			return nil, err
		}
		result = append(result, e)
	}
	return result, rows.Err()
}

// nonNilBonus 保證寫入的飾品加成不是 NULL（欄位為 NOT NULL）。
func nonNilBonus(s []int16) []int16 {
	if s == nil {
		return []int16{}
	}
	return s
}

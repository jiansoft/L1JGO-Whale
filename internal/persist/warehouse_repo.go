package persist

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/l1jgo/server/internal/world"
)

// WarehouseItem represents a single item stored in the warehouse.
type WarehouseItem struct {
	ID               int32
	ItemObjID        int32
	ItemID           int32
	Count            int32
	AccountName      string
	CharName         string
	WhType           int16 // 3=personal, 4=elf, 5=clan, 6=character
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
	RemainTime       int32 // 時限裝備剩餘秒數
	InnDueTime       int64
	LastUsedAt       int64
}

type WarehouseRepo struct {
	db *DB
}

func NewWarehouseRepo(db *DB) *WarehouseRepo {
	return &WarehouseRepo{db: db}
}

// Load returns all warehouse items for an account + warehouse type.
func (r *WarehouseRepo) Load(ctx context.Context, accountName string, whType int16) ([]WarehouseItem, error) {
	return collect(ctx, r.db.Pool, func(it *WarehouseItem) []any {
		return []any{
			&it.ID, &it.AccountName, &it.CharName, &it.WhType,
			&it.ItemID, &it.Count, &it.EnchantLvl, &it.Bless, &it.Identified,
			&it.ItemObjID, &it.ChargeCount, &it.Durability, &it.AttrEnchantKind, &it.AttrEnchantLevel,
			&it.InnKeyID, &it.InnNpcID, &it.InnHall, &it.InnDueTime, &it.LastUsedAt, &it.AccBonus, &it.RemainTime,
		}
	},
		`SELECT id, account_name, char_name, wh_type, item_id, count, enchant_lvl, bless, identified,
			item_obj_id, charge_count, durability, attr_enchant_kind, attr_enchant_level,
			inn_key_id, inn_npc_id, inn_hall, inn_due_time, last_used_at, COALESCE(acc_bonus, '{}'), remain_time
		 FROM warehouse_items WHERE account_name = $1 AND wh_type = $2`, accountName, whType)
}

// querier 是 *pgxpool.Pool 與 pgx.Tx 共同的查詢介面，讓同一段 SQL 可在交易內外使用。
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// InventorySnapshot 是要和倉庫異動在同一個交易內寫入的完整背包（異動後的狀態）。
// Java 在存入倉庫後立刻存背包；這裡更進一步讓兩者原子提交，當機時不會一邊有一邊沒有，
// 也不會兩邊都有（複製道具）。
type InventorySnapshot struct {
	CharID int32
	Inv    *world.Inventory
	Equip  *world.Equipment
}

// WarehouseMove 是一次存取裡的一項異動。
type WarehouseMove struct {
	RowID int32         // 倉庫裡的哪一列；0 代表把 Item 新增成一列，寫入後換成新的編號
	Delta int32         // 這一列增加幾個，負的是領出；領到 0 就刪除那一列
	Item  WarehouseItem // 要新增的內容
}

// WarehouseNote 是要記進血盟倉庫歷史的一樣道具。
type WarehouseNote struct {
	ItemName string
	Count    int32
}

// WarehouseVisit 是玩家一次存入或領出的全部內容。
type WarehouseVisit struct {
	Moves    []WarehouseMove
	Snap     InventorySnapshot // 存取之後的背包
	ClanID   int32             // 血盟倉庫才要記歷史，其他是 0
	CharName string
	Type     int // 0=存入, 1=領出
	Notes    []WarehouseNote
}

// Move 在同一個交易裡完成一次存取：倉庫的每一項異動、血盟倉庫的歷史和存取之後的整份背包，全部成功或全部不寫入。
// 全部語句一次送出，不管有幾樣道具都只等資料庫一次；以前一樣道具存檔兩次，放十種要讓主迴圈停二十毫秒。
// 要領的不夠、要疊的那一列不見了都會回傳錯誤：呼叫端的清單可能已經過期（例如別的成員領走了）。
func (r *WarehouseRepo) Move(ctx context.Context, v *WarehouseVisit) error {
	batch := &pgx.Batch{}
	for i := range v.Moves {
		v.Moves[i].queue(batch)
	}
	if v.ClanID != 0 { // Java: L1DwarfForClanInventory.writeHistory()
		names, counts := make([]string, len(v.Notes)), make([]int32, len(v.Notes))
		for i, n := range v.Notes {
			names[i], counts[i] = n.ItemName, n.Count
		}
		batch.Queue(
			`INSERT INTO clan_warehouse_history (clan_id, char_name, type, item_name, item_count)
			 SELECT $1, $2, $3, name, count FROM unnest($4::text[], $5::int[]) WITH ORDINALITY AS note(name, count, n) ORDER BY n`,
			v.ClanID, v.CharName, v.Type, names, counts)
	}
	queueInventory(batch, v.Snap.CharID, v.Snap.Inv, v.Snap.Equip)

	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (m *WarehouseMove) queue(batch *pgx.Batch) {
	if m.RowID == 0 {
		it := &m.Item
		batch.Queue(
			`INSERT INTO warehouse_items (
				account_name, char_name, wh_type, item_id, count, enchant_lvl, bless, identified,
				item_obj_id, charge_count, durability, attr_enchant_kind, attr_enchant_level,
				inn_key_id, inn_npc_id, inn_hall, inn_due_time, last_used_at, acc_bonus, remain_time
			)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20) RETURNING id`,
			it.AccountName, it.CharName, it.WhType, it.ItemID, it.Count,
			it.EnchantLvl, it.Bless, it.Identified,
			it.ItemObjID, it.ChargeCount, it.Durability, it.AttrEnchantKind, it.AttrEnchantLevel,
			it.InnKeyID, it.InnNpcID, it.InnHall, it.InnDueTime, it.LastUsedAt, nonNilBonus(it.AccBonus), it.RemainTime,
		).QueryRow(func(row pgx.Row) error { return row.Scan(&m.RowID) })
		return
	}
	batch.Queue(`UPDATE warehouse_items SET count = count + $1 WHERE id = $2 AND count + $1 >= 0`, m.Delta, m.RowID).
		Exec(func(tag pgconn.CommandTag) error {
			if tag.RowsAffected() != 1 {
				return fmt.Errorf("倉庫道具 %d 加 %d 個：數量不足或已經不在了", m.RowID, m.Delta)
			}
			return nil
		})
	if m.Delta < 0 {
		batch.Queue(`DELETE FROM warehouse_items WHERE id = $1 AND count = 0`, m.RowID)
	}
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

// LoadByCharName 載入角色專屬倉庫（wh_type=6），以 char_name 為主鍵。
// Java 角色倉庫以 character ID 為鍵，每個角色獨立。
func (r *WarehouseRepo) LoadByCharName(ctx context.Context, charName string, whType int16) ([]WarehouseItem, error) {
	return collect(ctx, r.db.Pool, func(it *WarehouseItem) []any {
		return []any{
			&it.ID, &it.AccountName, &it.CharName, &it.WhType,
			&it.ItemID, &it.Count, &it.EnchantLvl, &it.Bless, &it.Identified,
			&it.ItemObjID, &it.ChargeCount, &it.Durability, &it.AttrEnchantKind, &it.AttrEnchantLevel,
			&it.InnKeyID, &it.InnNpcID, &it.InnHall, &it.InnDueTime, &it.LastUsedAt, &it.AccBonus, &it.RemainTime,
		}
	},
		`SELECT id, account_name, char_name, wh_type, item_id, count, enchant_lvl, bless, identified,
			item_obj_id, charge_count, durability, attr_enchant_kind, attr_enchant_level,
			inn_key_id, inn_npc_id, inn_hall, inn_due_time, last_used_at, COALESCE(acc_bonus, '{}'), remain_time
		 FROM warehouse_items WHERE char_name = $1 AND wh_type = $2`, charName, whType)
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

	return collect(ctx, r.db.Pool, func(e *ClanWarehouseHistoryEntry) []any {
		return []any{&e.CharName, &e.Type, &e.ItemName, &e.ItemCount, &e.MinutesAgo}
	},
		`SELECT char_name, type, item_name, item_count,
		        EXTRACT(EPOCH FROM (NOW() - record_time))::int / 60 AS minutes_ago
		 FROM clan_warehouse_history WHERE clan_id = $1 ORDER BY id DESC`,
		clanID)
}

// PurgeClanWarehouseHistory 刪掉所有血盟在 before 之前的倉庫紀錄，回傳刪了幾筆。
// 遊戲裡只在有人打開紀錄時清那一個血盟的，沒有人看的會一直留著。
func (r *WarehouseRepo) PurgeClanWarehouseHistory(ctx context.Context, before time.Time) (int64, error) {
	tag, err := r.db.Pool.Exec(ctx, `DELETE FROM clan_warehouse_history WHERE record_time < $1`, before)
	return tag.RowsAffected(), err
}

// nonNilBonus 保證寫入的飾品加成不是 NULL（欄位為 NOT NULL）。
func nonNilBonus(s []int16) []int16 {
	if s == nil {
		return []int16{}
	}
	return s
}

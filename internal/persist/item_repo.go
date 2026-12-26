package persist

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/l1jgo/server/internal/world"
)

// ItemRow represents a persisted inventory item.
type ItemRow struct {
	ID               int32
	CharID           int32
	ItemID           int32
	Count            int32
	EnchantLvl       int16
	Bless            int16
	Equipped         bool
	Identified       bool
	EquipSlot        int16
	ObjID            int32   // persisted ObjectID for shortcut bar stability
	Durability       int16   // weapon durability (0=perfect, higher=more damaged, range 0-127)
	AttrEnchantKind  int16   // 元素屬性種類 (0=無, 1=地, 2=火, 4=水, 8=風)
	AttrEnchantLevel int16   // 元素屬性強化階段 (0-5)
	InnKeyID         int32   // 旅館鑰匙 ID（0=非鑰匙）
	InnNpcID         int32   // 旅館 NPC 模板 ID
	InnHall          bool    // 是否為會議室鑰匙
	InnDueTime       int64   // 租約到期時間（Unix 秒）
	ChargeCount      int16   // 魔杖充能次數
	AccBonus         []int16 // 飾品強化卷軸加成（空=無）
	LastUsedAt       int64   // delay_effect 上次使用時間（Unix 秒）
	RemainTime       int32   // 時限裝備剩餘秒數（0=還沒開始計算）
}

type ItemRepo struct {
	db *DB
}

func NewItemRepo(db *DB) *ItemRepo {
	return &ItemRepo{db: db}
}

// LoadByCharID returns all items belonging to a character.
func (r *ItemRepo) LoadByCharID(ctx context.Context, charID int32) ([]ItemRow, error) {
	rows, err := r.db.Pool.Query(ctx,
		`SELECT id, char_id, item_id, count, enchant_lvl, bless, equipped, identified, equip_slot, obj_id,
		        COALESCE(durability, 0),
		        COALESCE(attr_enchant_kind, 0), COALESCE(attr_enchant_level, 0),
		        COALESCE(inn_key_id, 0), COALESCE(inn_npc_id, 0),
		        COALESCE(inn_hall, FALSE), COALESCE(EXTRACT(EPOCH FROM inn_due_time)::BIGINT, 0),
		        COALESCE(charge_count, 0), COALESCE(EXTRACT(EPOCH FROM last_used_at)::BIGINT, 0),
		        COALESCE(acc_bonus, '{}'), remain_time
		 FROM character_items WHERE char_id = $1`, charID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []ItemRow
	for rows.Next() {
		var it ItemRow
		if err := rows.Scan(
			&it.ID, &it.CharID, &it.ItemID, &it.Count,
			&it.EnchantLvl, &it.Bless, &it.Equipped, &it.Identified, &it.EquipSlot,
			&it.ObjID, &it.Durability,
			&it.AttrEnchantKind, &it.AttrEnchantLevel,
			&it.InnKeyID, &it.InnNpcID, &it.InnHall, &it.InnDueTime,
			&it.ChargeCount, &it.LastUsedAt, &it.AccBonus, &it.RemainTime,
		); err != nil {
			return nil, err
		}
		result = append(result, it)
	}
	return result, rows.Err()
}

// NewItem 是要直接寫入角色背包的新道具。
type NewItem struct {
	ItemID      int32
	Count       int32
	EnchantLvl  int16
	ChargeCount int16
}

// AddNewItems 把道具寫入角色背包（未裝備、未鑑定、一般祝福狀態）。用於建立角色時的初始道具。
func (r *ItemRepo) AddNewItems(ctx context.Context, charID int32, items []NewItem) error {
	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, it := range items {
		if _, err := tx.Exec(ctx,
			`INSERT INTO character_items (char_id, item_id, count, enchant_lvl, bless, equipped, identified, equip_slot, obj_id, charge_count)
			 VALUES ($1, $2, $3, $4, 1, FALSE, FALSE, 0, 0, $5)`,
			charID, it.ItemID, it.Count, it.EnchantLvl, it.ChargeCount,
		); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// MaxObjID returns the maximum obj_id across all character items.
// Used on startup to initialize the ObjectID counter above all persisted values.
func (r *ItemRepo) MaxObjID(ctx context.Context) (int32, error) {
	var maxID int32
	err := r.db.Pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(obj_id), 0) FROM character_items`,
	).Scan(&maxID)
	return maxID, err
}

// SaveInventory replaces all items for a character (delete + bulk insert).
// Persists item.ObjectID as obj_id for shortcut bar reference stability.
func (r *ItemRepo) SaveInventory(ctx context.Context, charID int32, inv *world.Inventory, equip *world.Equipment) error {
	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := saveInventoryTx(ctx, tx, charID, inv, equip); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SaveInventories 在同一個交易裡寫入多個角色的背包（例如私人商店買賣雙方），全部成功才提交。
func (r *ItemRepo) SaveInventories(ctx context.Context, snaps ...InventorySnapshot) error {
	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, s := range snaps {
		if err := saveInventoryTx(ctx, tx, s.CharID, s.Inv, s.Equip); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// saveInventoryTx 在既有交易內以「刪除後整份重寫」保存背包，供需要和其他資料列
// 一起原子提交的流程使用（例如倉庫存取）。
func saveInventoryTx(ctx context.Context, tx pgx.Tx, charID int32, inv *world.Inventory, equip *world.Equipment) error {
	// 全部語句用 pgx.Batch 在同一個交易連線上一次送出，省掉每件道具一次網路往返。任何一筆失敗都會讓整個交易回滾。
	batch := &pgx.Batch{}
	queueInventory(batch, charID, inv, equip)
	return tx.SendBatch(ctx, batch).Close()
}

// queueInventory 先刪掉舊資料再寫入目前背包。全部道具一個語句寫完，一件一個語句時資料庫大半的時間都花在準備執行。
func queueInventory(batch *pgx.Batch, charID int32, inv *world.Inventory, equip *world.Equipment) {
	batch.Queue(`DELETE FROM character_items WHERE char_id = $1`, charID)
	if len(inv.Items) == 0 {
		return
	}
	batch.Queue(insertItemsSQL,
		charID,
		column(inv, func(it *world.InvItem) int32 { return it.ItemID }),
		column(inv, func(it *world.InvItem) int32 { return it.Count }),
		column(inv, func(it *world.InvItem) int16 { return int16(it.EnchantLvl) }),
		column(inv, func(it *world.InvItem) int16 { return int16(it.Bless) }),
		column(inv, func(it *world.InvItem) bool { return it.Equipped }),
		column(inv, func(it *world.InvItem) bool { return it.Identified }),
		column(inv, func(it *world.InvItem) int16 { return slotOf(it, equip) }),
		column(inv, func(it *world.InvItem) int32 { return it.ObjectID }),
		column(inv, func(it *world.InvItem) int16 { return int16(it.Durability) }),
		column(inv, func(it *world.InvItem) int16 { return int16(it.AttrEnchantKind) }),
		column(inv, func(it *world.InvItem) int16 { return int16(it.AttrEnchantLevel) }),
		column(inv, func(it *world.InvItem) int32 { return it.InnKeyID }),
		column(inv, func(it *world.InvItem) int32 { return it.InnNpcID }),
		column(inv, func(it *world.InvItem) bool { return it.InnHall }),
		column(inv, func(it *world.InvItem) *time.Time { return timeOrNil(it.InnDueTime) }),
		column(inv, func(it *world.InvItem) int16 { return it.ChargeCount }),
		column(inv, func(it *world.InvItem) *time.Time { return timeOrNil(it.LastUsedAt) }),
		column(inv, func(it *world.InvItem) string { return accBonusText(it.Acc) }),
		column(inv, func(it *world.InvItem) int32 { return it.RemainTime }),
	)
}

// insertItemsSQL 的每個陣列是一個欄位；陣列的陣列展開後會變成一長串，所以飾品加成用文字傳。
const insertItemsSQL = `INSERT INTO character_items (
	char_id, item_id, count, enchant_lvl, bless, equipped, identified, equip_slot, obj_id, durability,
	attr_enchant_kind, attr_enchant_level, inn_key_id, inn_npc_id, inn_hall, inn_due_time,
	charge_count, last_used_at, acc_bonus, remain_time)
SELECT $1, item_id, count, enchant_lvl, bless, equipped, identified, equip_slot, obj_id, durability,
	attr_enchant_kind, attr_enchant_level, inn_key_id, inn_npc_id, inn_hall, inn_due_time,
	charge_count, last_used_at, acc_bonus::smallint[], remain_time
FROM unnest(
	$2::int[], $3::int[], $4::smallint[], $5::smallint[], $6::bool[], $7::bool[], $8::smallint[], $9::int[], $10::smallint[],
	$11::smallint[], $12::smallint[], $13::int[], $14::int[], $15::bool[], $16::timestamptz[],
	$17::smallint[], $18::timestamptz[], $19::text[], $20::int[]
) WITH ORDINALITY AS t(
	item_id, count, enchant_lvl, bless, equipped, identified, equip_slot, obj_id, durability,
	attr_enchant_kind, attr_enchant_level, inn_key_id, inn_npc_id, inn_hall, inn_due_time,
	charge_count, last_used_at, acc_bonus, remain_time, nth)
ORDER BY nth`

// column 是背包裡每件道具的某個欄位。
func column[T any](inv *world.Inventory, of func(*world.InvItem) T) []T {
	values := make([]T, len(inv.Items))
	for i, it := range inv.Items {
		values[i] = of(it)
	}
	return values
}

// slotOf 是道具裝備在哪個位置，沒有裝備時是 0。
func slotOf(it *world.InvItem, equip *world.Equipment) int16 {
	if it.Equipped {
		for s := world.EquipSlot(1); s < world.SlotMax; s++ {
			if equip.Get(s) == it {
				return int16(s)
			}
		}
	}
	return 0
}

// timeOrNil 把 Unix 秒轉成時間；0 是沒有設定，寫入 NULL。
func timeOrNil(sec int64) *time.Time {
	if sec == 0 {
		return nil
	}
	t := time.Unix(sec, 0)
	return &t
}

// accBonusText 是飾品加成寫成 PostgreSQL 陣列的文字；沒有加成是空陣列（不可是 NULL）。
func accBonusText(b world.AccessoryBonus) string {
	text := []byte{'{'}
	for i, v := range b.Slice() {
		if i > 0 {
			text = append(text, ',')
		}
		text = strconv.AppendInt(text, int64(v), 10)
	}
	return string(append(text, '}'))
}

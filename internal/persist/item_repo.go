package persist

import (
	"context"
	"strconv"
	"strings"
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
		 FROM character_items WHERE char_id = $1 ORDER BY id`, charID,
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

// SaveInventory 讓資料庫裡的背包和 inv 一樣。道具編號存在 obj_id，重新登入後快捷列才對得到同一件道具。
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

// saveInventoryTx 在既有交易內保存背包，供需要和其他資料列一起原子提交的流程使用（例如倉庫存取）。
func saveInventoryTx(ctx context.Context, tx pgx.Tx, charID int32, inv *world.Inventory, equip *world.Equipment) error {
	// 全部語句用 pgx.Batch 在同一個交易連線上一次送出，省掉每件道具一次網路往返。任何一筆失敗都會讓整個交易回滾。
	batch := &pgx.Batch{}
	queueInventory(batch, charID, inv, equip)
	return tx.SendBatch(ctx, batch).Close()
}

// queueInventory 讓資料庫裡的背包和 inv 一樣，只刪掉不見的、更新有變的、新增沒有的；兩次存檔之間通常只有幾件不同。
// 每次都整包重寫不只慢，id 也會用完：五千人在線時一天要用掉五千萬個。
func queueInventory(batch *pgx.Batch, charID int32, inv *world.Inventory, equip *world.Equipment) {
	query := syncItemsSQL
	if len(inv.Items) == 0 || !distinctItems(inv) {
		batch.Queue(`DELETE FROM character_items WHERE char_id = $1`, charID)
		query = insertItemsSQL
	}
	if len(inv.Items) == 0 {
		return
	}
	batch.Queue(query,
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

// distinctItems 回報每件道具都有自己的編號；正常一定有，沒有時分不出誰是誰，只能整包重寫。
func distinctItems(inv *world.Inventory) bool {
	seen := make(map[int32]struct{}, len(inv.Items))
	for _, it := range inv.Items {
		if it.ObjectID == 0 {
			return false
		}
		seen[it.ObjectID] = struct{}{}
	}
	return len(seen) == len(inv.Items)
}

// 每個陣列是一個欄位；陣列的陣列展開後會變成一長串，所以飾品加成用文字傳。
const (
	itemColumns = `item_id, count, enchant_lvl, bless, equipped, identified, equip_slot, durability,
	attr_enchant_kind, attr_enchant_level, inn_key_id, inn_npc_id, inn_hall, inn_due_time,
	charge_count, last_used_at, acc_bonus, remain_time`

	bagSQL = `WITH bag AS MATERIALIZED (
	SELECT item_id, count, enchant_lvl, bless, equipped, identified, equip_slot, obj_id, durability,
		attr_enchant_kind, attr_enchant_level, inn_key_id, inn_npc_id, inn_hall, inn_due_time,
		charge_count, last_used_at, acc_bonus::smallint[] AS acc_bonus, remain_time, nth
	FROM unnest(
		$2::int[], $3::int[], $4::smallint[], $5::smallint[], $6::bool[], $7::bool[], $8::smallint[], $9::int[], $10::smallint[],
		$11::smallint[], $12::smallint[], $13::int[], $14::int[], $15::bool[], $16::timestamptz[],
		$17::smallint[], $18::timestamptz[], $19::text[], $20::int[]
	) WITH ORDINALITY AS t(
		item_id, count, enchant_lvl, bless, equipped, identified, equip_slot, obj_id, durability,
		attr_enchant_kind, attr_enchant_level, inn_key_id, inn_npc_id, inn_hall, inn_due_time,
		charge_count, last_used_at, acc_bonus, remain_time, nth)
)`

	addItemsSQL = `
INSERT INTO character_items (char_id, obj_id, ` + itemColumns + `)
SELECT $1, obj_id, ` + itemColumns + ` FROM bag`

	// insertItemsSQL 把整個背包當成新的寫入，先前的要自己刪掉。
	insertItemsSQL = bagSQL + addItemsSQL + ` ORDER BY nth`
)

// syncItemsSQL 一個語句做完三件事，處理的是三群不同的資料列，互不影響。
var syncItemsSQL = bagSQL + `, gone AS (
	DELETE FROM character_items WHERE char_id = $1 AND obj_id NOT IN (SELECT obj_id FROM bag)
), changed AS (
	UPDATE character_items AS old SET (` + itemColumns + `) = ROW(` + columnsOf("bag") + `)
	FROM bag
	WHERE old.char_id = $1 AND old.obj_id = bag.obj_id AND (` + columnsOf("old") + `) IS DISTINCT FROM (` + columnsOf("bag") + `)
)` + addItemsSQL + `
WHERE obj_id NOT IN (SELECT obj_id FROM character_items WHERE char_id = $1)
ORDER BY nth`

// columnsOf 是指定資料表的 itemColumns。
func columnsOf(table string) string {
	return table + "." + strings.Join(strings.Fields(itemColumns), " "+table+".")
}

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

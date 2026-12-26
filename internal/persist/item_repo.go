package persist

import (
	"context"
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

// queueInventory 先刪掉舊資料再寫入目前背包。
func queueInventory(batch *pgx.Batch, charID int32, inv *world.Inventory, equip *world.Equipment) {
	batch.Queue(`DELETE FROM character_items WHERE char_id = $1`, charID)
	for _, item := range inv.Items {
		equipSlot := int16(0)
		if item.Equipped {
			// Find which slot this item is in
			for s := world.EquipSlot(1); s < world.SlotMax; s++ {
				if equip.Get(s) == item {
					equipSlot = int16(s)
					break
				}
			}
		}
		// 旅館鑰匙到期時間：0 → NULL，非零 → 轉換為 timestamptz
		var innDueTime interface{}
		if item.InnDueTime != 0 {
			innDueTime = time.Unix(item.InnDueTime, 0)
		}
		var lastUsedAt interface{}
		if item.LastUsedAt != 0 {
			lastUsedAt = time.Unix(item.LastUsedAt, 0)
		}
		batch.Queue(
			`INSERT INTO character_items (char_id, item_id, count, enchant_lvl, bless, equipped, identified, equip_slot, obj_id, durability, attr_enchant_kind, attr_enchant_level, inn_key_id, inn_npc_id, inn_hall, inn_due_time, charge_count, last_used_at, acc_bonus, remain_time)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)`,
			charID, item.ItemID, item.Count, int16(item.EnchantLvl), int16(item.Bless),
			item.Equipped, item.Identified, equipSlot, item.ObjectID, int16(item.Durability),
			int16(item.AttrEnchantKind), int16(item.AttrEnchantLevel),
			item.InnKeyID, item.InnNpcID, item.InnHall, innDueTime,
			item.ChargeCount, lastUsedAt, accBonusOrEmpty(item.Acc), item.RemainTime,
		)
	}
}

// accBonusOrEmpty 把飾品加成轉成要寫入的陣列；沒有加成寫空陣列（不可是 NULL）。
func accBonusOrEmpty(b world.AccessoryBonus) []int16 {
	if s := b.Slice(); s != nil {
		return s
	}
	return []int16{}
}

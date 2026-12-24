package persist

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Furniture 是擺在血盟小屋裡的一件家具。
type Furniture struct {
	ItemObjID int32 // 對應的道具（character_items.obj_id）
	NpcID     int32
	X, Y      int32
	MapID     int16
}

// FurnitureRepo 保存擺出來的家具。
type FurnitureRepo struct {
	db *DB
}

func NewFurnitureRepo(db *DB) *FurnitureRepo {
	return &FurnitureRepo{db: db}
}

// LoadAll 載入所有擺著的家具。道具已經不在的（角色刪除，或道具還沒存檔就當機）會先清掉，
// 否則沒有人能把它收回來。
func (r *FurnitureRepo) LoadAll(ctx context.Context) ([]Furniture, error) {
	_, err := r.db.Pool.Exec(ctx,
		`DELETE FROM furniture f WHERE NOT EXISTS (SELECT 1 FROM character_items i WHERE i.obj_id = f.item_obj_id)`)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Pool.Query(ctx, `SELECT item_obj_id, npc_id, x, y, map_id FROM furniture ORDER BY item_obj_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Furniture])
}

// Save 記下一件家具的位置，已存在就覆寫。
func (r *FurnitureRepo) Save(ctx context.Context, f Furniture) error {
	_, err := r.db.Pool.Exec(ctx,
		`INSERT INTO furniture (item_obj_id, npc_id, x, y, map_id) VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (item_obj_id) DO UPDATE SET npc_id = $2, x = $3, y = $4, map_id = $5`,
		f.ItemObjID, f.NpcID, f.X, f.Y, f.MapID)
	return err
}

// Delete 移除已收回的家具。
func (r *FurnitureRepo) Delete(ctx context.Context, itemObjID int32) error {
	_, err := r.db.Pool.Exec(ctx, `DELETE FROM furniture WHERE item_obj_id = $1`, itemObjID)
	return err
}

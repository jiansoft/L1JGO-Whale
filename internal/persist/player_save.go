package persist

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"github.com/l1jgo/server/internal/world"
)

// PlayerSave 是存一位玩家時要寫入的全部內容。
type PlayerSave struct {
	Character *CharacterRow
	CharID    int32
	Offline   bool // 同時記錄角色下線
	Relaxed   bool // 不等資料庫寫進硬碟就回來，由資料庫稍後（不到一秒）一起寫；電腦當機時會回到上一次存檔
	Inventory *world.Inventory
	Equip     *world.Equipment
	Bookmarks []BookmarkRow
	Spells    []int32
	MapTimes  map[int]int // 沒有用過限時地圖就不寫
	Buffs     []BuffRow   // 沒有 buff 也會寫入，清掉上一次留下的紀錄
}

// savePlayerSQL 把一位玩家在 characters 裡的欄位一次更新完。
const savePlayerSQL = `UPDATE characters SET ` + characterColumns + `,
	bookmarks = $39, known_spells = $40,
	map_times = CASE WHEN $42 THEN map_times ELSE $41::jsonb END,
	online_status = online_status AND NOT $43::boolean
WHERE name = $38`

// SavePlayer 在一個交易裡寫入一位玩家的全部內容，只來回資料庫一次：不是全部存好，就是全部沒存。
// 遊戲主迴圈會等它做完，分成好幾次寫時，大部分的時間都在等資料庫把每一次寫進磁碟。
func (r *CharacterRepo) SavePlayer(ctx context.Context, p *PlayerSave) error {
	values := characterValues(p.Character)
	for _, v := range []any{p.Bookmarks, spellsOrEmpty(p.Spells), p.MapTimes} {
		data, _ := json.Marshal(v) // 都是數字和文字，不會失敗
		values = append(values, data)
	}
	batch := &pgx.Batch{}
	if p.Relaxed {
		batch.Queue(`SELECT set_config('synchronous_commit', 'off', true)`) // 只影響這個交易
	}
	batch.Queue(savePlayerSQL, append(values, len(p.MapTimes) == 0, p.Offline)...)
	queueInventory(batch, p.CharID, p.Inventory, p.Equip)
	queueBuffs(batch, p.CharID, p.Buffs)
	return r.db.Pool.SendBatch(ctx, batch).Close() // 一次送出的語句是同一個交易
}

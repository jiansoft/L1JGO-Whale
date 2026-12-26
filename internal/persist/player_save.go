package persist

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"github.com/l1jgo/server/internal/world"
)

// PlayerSave 是存一位玩家時要寫入的全部內容。
type PlayerSave struct {
	CharID    int32
	Character *CharacterRow
	Offline   bool // 同時記錄角色下線
	Inventory *world.Inventory
	Equip     *world.Equipment
	Bookmarks []BookmarkRow
	Spells    []int32
	MapTimes  map[int]int // 沒有用過限時地圖就不寫
	Buffs     []BuffRow   // 沒有 buff 也會寫入，清掉上一次留下的紀錄
}

// SavePlayer 在一個交易裡寫入一位玩家的全部內容，只來回資料庫一次：不是全部存好，就是全部沒存。
// 遊戲主迴圈會等它做完，分成好幾次寫時，大部分的時間都在等資料庫把每一次寫進磁碟。
func (r *CharacterRepo) SavePlayer(ctx context.Context, p *PlayerSave) error {
	id, name := p.CharID, p.Character.Name
	batch := &pgx.Batch{}
	queueCharacter(batch, p.Character)
	columns := []struct {
		sql   string
		value any
		skip  bool
	}{
		{saveBookmarksSQL, p.Bookmarks, false},
		{saveSpellsSQL, spellsOrEmpty(p.Spells), false},
		{saveMapTimesSQL, p.MapTimes, len(p.MapTimes) == 0},
	}
	for _, c := range columns {
		if c.skip {
			continue
		}
		data, err := json.Marshal(c.value)
		if err != nil {
			return err
		}
		batch.Queue(c.sql, data, name)
	}
	if p.Offline {
		batch.Queue(setOnlineSQL, id, false)
	}
	queueInventory(batch, id, p.Inventory, p.Equip)
	queueBuffs(batch, id, p.Buffs)
	return r.db.Pool.SendBatch(ctx, batch).Close() // 一次送出的語句是同一個交易
}

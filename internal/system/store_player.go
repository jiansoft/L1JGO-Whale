package system

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const storeTimeout = 5 * time.Second

// playerStore 把一位玩家寫進資料庫，自動存檔、下線與關機共用。同時存不同的玩家是安全的。
type playerStore struct {
	chars *persist.CharacterRepo
	items *persist.ItemRepo
	buffs *persist.BuffRepo
	log   *zap.Logger

	relaxed bool // 見 persist.PlayerSave.Relaxed
}

// store 寫入一位玩家；inventory 是要寫入的背包，offline 代表同時記錄角色下線。
// 平常一次寫完。資料庫不接受其中一項時改成一項一項寫，不要因此連經驗和道具都沒存到；
// 資料庫連不上時馬上放棄，主迴圈在等，一項一項試只會等更久。
// 角色或背包沒存到才回傳錯誤，其他的只寫日誌。
func (s playerStore) store(p *world.PlayerInfo, inventory *world.Inventory, offline bool) error {
	row := &persist.PlayerSave{
		CharID: p.CharID, Offline: offline, Relaxed: s.relaxed, Character: handler.CharacterSaveRow(p), Inventory: inventory, Equip: &p.Equip,
		Bookmarks: bookmarksToRows(p.Bookmarks), Spells: p.KnownSpells, MapTimes: p.MapTimeUsed, Buffs: handler.BuffRowsFromPlayer(p),
	}
	if s.items != nil && s.buffs != nil {
		ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
		err := s.chars.SavePlayer(ctx, row)
		cancel()
		if err == nil {
			return nil
		}
		if refused := (*pgconn.PgError)(nil); !errors.As(err, &refused) {
			s.log.Error("存檔失敗，資料庫沒有回應", zap.String("name", p.Name), zap.Error(err))
			return err
		}
		s.log.Warn("一次存檔失敗，改成一項一項存", zap.String("name", p.Name), zap.Error(err))
	}
	return s.storeEach(p.Name, row)
}

// storeEach 一項一項寫入，每一項失敗都不影響其他項。
func (s playerStore) storeEach(name string, row *persist.PlayerSave) error {
	try := func(what string, save func(ctx context.Context) error) error {
		ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
		defer cancel()
		err := save(ctx)
		if err != nil {
			s.log.Error("存檔"+what+"失敗", zap.String("name", name), zap.Error(err))
		}
		return err
	}
	err := try("角色", func(ctx context.Context) error { return s.chars.SaveCharacter(ctx, row.Character) })
	if s.items != nil {
		err = errors.Join(err, try("背包", func(ctx context.Context) error {
			return s.items.SaveInventory(ctx, row.CharID, row.Inventory, row.Equip)
		}))
	}
	_ = try("書籤", func(ctx context.Context) error { return s.chars.SaveBookmarks(ctx, name, row.Bookmarks) })
	_ = try("魔法書", func(ctx context.Context) error { return s.chars.SaveKnownSpells(ctx, name, row.Spells) })
	if len(row.MapTimes) > 0 {
		_ = try("限時地圖時間", func(ctx context.Context) error { return s.chars.SaveMapTimes(ctx, name, row.MapTimes) })
	}
	if s.buffs != nil {
		_ = try("buff", func(ctx context.Context) error { return s.buffs.SaveBuffs(ctx, row.CharID, row.Buffs) })
	}
	if row.Offline {
		_ = try("下線狀態", func(ctx context.Context) error { return s.chars.SetOnline(ctx, row.CharID, false) })
	}
	return err
}

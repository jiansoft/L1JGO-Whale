package system

import (
	"testing"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// 資料庫不接受其中一項時，其他的還是要存到；資料庫連不上時馬上放棄，不要一項一項試。
func TestStorePlayerKeepsTheRest(t *testing.T) {
	db := newFlowDB(t)
	w := newFullWorld(t)
	ctx := t.Context()
	chars, items, buffs := persist.NewCharacterRepo(db), persist.NewItemRepo(db), persist.NewBuffRepo(db)
	if _, err := persist.NewAccountRepo(db).Create(ctx, "keep", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	row := &persist.CharacterRow{AccountName: "keep", Name: "書籤壞掉", Level: 1}
	if err := chars.Create(ctx, row); err != nil {
		t.Fatal(err)
	}
	p := w.player(t, row.ID, row.Name)
	p.Exp, p.KnownSpells, p.MapTimeUsed = 777, []int32{4}, map[int]int{1: 30}
	give(t, w.deps, p, world.AdenaItemID, 500)
	p.Bookmarks = []world.Bookmark{{ID: 1, Name: "\x00"}} // JSONB 不接受 NUL
	core, logs := observer.New(zap.WarnLevel)
	store := playerStore{chars: chars, items: items, buffs: buffs, log: zap.New(core)}

	if err := store.store(p, p.Inv, true); err != nil {
		t.Fatalf("角色和背包都存到了，不算失敗：%v", err)
	}
	if logs.FilterMessage("一次存檔失敗，改成一項一項存").Len() != 1 || logs.FilterMessage("存檔書籤失敗").Len() != 1 || logs.Len() != 2 {
		t.Errorf("要說明是哪一項沒存到：%v", logs.All())
	}
	saved, err := chars.LoadByName(ctx, row.Name)
	if err != nil || saved.Exp != 777 {
		t.Errorf("經驗沒存到：%+v %v", saved, err)
	}
	if rows, err := items.LoadByCharID(ctx, row.ID); err != nil || len(rows) != 1 || rows[0].Count != 500 {
		t.Errorf("金幣沒存到：%+v %v", rows, err)
	}
	if spells, err := chars.LoadKnownSpells(ctx, row.Name); err != nil || len(spells) != 1 {
		t.Errorf("魔法沒存到：%v %v", spells, err)
	}

	logs.TakeAll()
	gone := closedDB(t)
	store.chars, store.items, store.buffs = persist.NewCharacterRepo(gone), persist.NewItemRepo(gone), persist.NewBuffRepo(gone)
	if store.store(p, p.Inv, false) == nil || logs.Len() != 1 {
		t.Errorf("連不上資料庫要回傳錯誤，而且只試一次：%v", logs.All())
	}
}

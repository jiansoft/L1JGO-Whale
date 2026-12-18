package system

// 角色資料：升級配點、自動存檔。

import (
	"testing"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// TestAllocStatCapUsesBaseStats 能力上限看基礎值；裝備與 buff 的加成不佔額度。
func TestAllocStatCapUsesBaseStats(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	alloc := NewStatAllocSystem(w.deps)
	stats := []struct {
		name string
		at   func() *int16
	}{
		{"str", func() *int16 { return &p.Str }}, {"dex", func() *int16 { return &p.Dex }},
		{"con", func() *int16 { return &p.Con }}, {"wis", func() *int16 { return &p.Wis }},
		{"int", func() *int16 { return &p.Intel }}, {"cha", func() *int16 { return &p.Cha }},
	}
	for _, stat := range stats {
		resetPlayer(p, 1)
		p.Level, p.BonusStats = 80, 0
		p.Str, p.Dex, p.Con, p.Wis, p.Intel, p.Cha = 18, 18, 18, 18, 18, 18
		p.EquipBonuses = world.EquipStats{}

		// 基礎值 34，加成 +5：還能再點一次
		*stat.at() = 39
		switch stat.name {
		case "str":
			p.EquipBonuses.AddStr = 5
		case "dex":
			p.EquipBonuses.AddDex = 5
		case "con":
			p.EquipBonuses.AddCon = 5
		case "wis":
			p.EquipBonuses.AddWis = 5
		case "int":
			p.EquipBonuses.AddInt = 5
		case "cha":
			p.EquipBonuses.AddCha = 5
		}
		alloc.AllocStat(p.Session, p, stat.name)
		if *stat.at() != 40 || p.BonusStats != 1 {
			t.Fatalf("%s：基礎 34 應可配點，值 %d 已用 %d", stat.name, *stat.at(), p.BonusStats)
		}
		// 基礎值已到 35
		alloc.AllocStat(p.Session, p, stat.name)
		if *stat.at() != 40 || p.BonusStats != 1 {
			t.Fatalf("%s：基礎 35 不可再加", stat.name)
		}
		w.drain()
	}

	// 沒有剩餘點數、名稱錯誤
	p.BonusStats = p.Level - 50
	alloc.AllocStat(p.Session, p, "str")
	p.BonusStats = 0
	alloc.AllocStat(p.Session, p, "luk")
	if p.BonusStats != 0 {
		t.Fatal("不應配點")
	}
}

func TestAutoSaveWritesDirtyPlayersOnly(t *testing.T) {
	db := newFlowDB(t)
	w := newFullWorld(t)
	chars, items, accounts := persist.NewCharacterRepo(db), persist.NewItemRepo(db), persist.NewAccountRepo(db)
	ctx := t.Context()
	saved := func(name string) *world.PlayerInfo {
		if _, err := accounts.Create(ctx, name, "pw-123456", "", ""); err != nil {
			t.Fatal(err)
		}
		row := &persist.CharacterRow{AccountName: name, Name: name, Level: 1}
		if err := chars.Create(ctx, row); err != nil {
			t.Fatal(err)
		}
		return w.player(t, row.ID, name)
	}
	dirty, clean := saved("甲"), saved("乙")
	sys := NewPersistenceSystem(w.deps.World, chars, items, persist.NewBuffRepo(db), persist.NewWALRepo(db), w.deps.Log, 2)

	dirty.Level, dirty.Dirty = 55, true
	clean.Level = 66
	// 已經存過且之後沒有變動的背包
	clean.SavedInventory = inventoryFingerprint(w.deps.World.InventoryForSave(clean), &clean.Equip)
	dirty.KnownSpells = []int32{4}
	dirty.Bookmarks = []world.Bookmark{{ID: 1, Name: "家", X: 1, Y: 2, MapID: 4}}
	dirty.MapTimeUsed = map[int]int{1: 30}
	give(t, w.deps, dirty, world.AdenaItemID, 123)

	level := func(name string) int16 {
		row, err := chars.LoadByName(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		return row.Level
	}
	// 一輪 2 ticks、2 位玩家：每 tick 依 CharID 輪到一位
	sys.Update(0)
	if level("甲") != 55 || dirty.Dirty {
		t.Fatal("第一個 tick 應輪到 CharID 較小的甲")
	}
	sys.Update(0)
	if level("甲") != 55 || level("乙") != 1 || dirty.Dirty {
		t.Fatalf("自動存檔只寫有變動的角色 %d %d", level("甲"), level("乙"))
	}
	bag, err := items.LoadByCharID(ctx, dirty.CharID)
	spells, err2 := chars.LoadKnownSpells(ctx, "甲")
	marks, err3 := chars.LoadBookmarks(ctx, "甲")
	if err != nil || err2 != nil || err3 != nil || len(bag) != 1 || bag[0].Count != 123 || len(spells) != 1 || len(marks) != 1 {
		t.Fatalf("背包 %v 魔法 %v 書籤 %v %v %v %v", bag, spells, marks, err, err2, err3)
	}

	// 關機存檔不看變動旗標
	sys.SaveAllPlayers()
	if level("乙") != 66 || clean.Dirty {
		t.Fatal("關機時應全部存檔")
	}
}

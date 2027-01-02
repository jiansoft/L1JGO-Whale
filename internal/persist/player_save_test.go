package persist

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/world"
)

// 定期存檔不等資料庫寫進硬碟，但寫的內容一樣，也不影響同一條連線之後的交易。
func TestRelaxedSaveIsStillSaved(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if _, err := NewAccountRepo(db).Create(ctx, "relaxed", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	chars := NewCharacterRepo(db)
	c := &CharacterRow{AccountName: "relaxed", Name: "不急", Level: 1}
	ok(t, chars.Create(ctx, c))
	c.Level = 33
	ok(t, chars.SavePlayer(ctx, &PlayerSave{CharID: c.ID, Character: c, Relaxed: true, Inventory: world.NewInventory(), Equip: &world.Equipment{}}))
	if got := must[*CharacterRow](t)(chars.LoadByName(ctx, c.Name)); got.Level != 33 {
		t.Errorf("等級 %d", got.Level)
	}
	for range 20 { // 連線池裡的每一條都看看
		var mode string
		ok(t, db.Pool.QueryRow(ctx, `SHOW synchronous_commit`).Scan(&mode))
		if mode != "on" {
			t.Fatalf("之後的交易變成 %s", mode)
		}
	}
}

// 一次寫完的結果要和一項一項寫完全一樣；其中一項失敗時，全部都不可以寫進去。
func TestSavePlayerInOneTrip(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if _, err := NewAccountRepo(db).Create(ctx, "onetrip", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	chars, items, buffs := NewCharacterRepo(db), NewItemRepo(db), NewBuffRepo(db)
	each := &CharacterRow{AccountName: "onetrip", Name: "一項一項", Level: 1}
	once := &CharacterRow{AccountName: "onetrip", Name: "一次寫完", Level: 1}
	ok(t, chars.Create(ctx, each))
	ok(t, chars.Create(ctx, once))
	save := func(c *CharacterRow, level int16, objID int32) *PlayerSave {
		row := *c
		row.Level, row.Exp, row.Title = level, 12345, "勇者"
		inv := world.NewInventory()
		sword := inv.AddItemWithID(objID, 40010, 3, "藥水", 0, 0, false, 1)
		sword.EnchantLvl = 4
		return &PlayerSave{
			CharID: c.ID, Character: &row, Offline: true, Inventory: inv, Equip: &world.Equipment{},
			Bookmarks: []BookmarkRow{{ID: 1, Name: "家", X: 32000, Y: 32001, MapID: 4}}, Spells: []int32{4, 7},
			MapTimes: map[int]int{2: 90}, Buffs: []BuffRow{{SkillID: 26, RemainingTime: 60, DeltaDex: 5}, {SkillID: 42, RemainingTime: 30, DeltaStr: 5}},
		}
	}

	a, b := save(each, 9, 730000001), save(once, 9, 730000002)
	ok(t, chars.SetOnline(ctx, each.ID, true))
	ok(t, chars.SetOnline(ctx, once.ID, true))
	ok(t, chars.SaveCharacter(ctx, a.Character))
	ok(t, chars.SaveBookmarks(ctx, each.Name, a.Bookmarks))
	ok(t, chars.SaveKnownSpells(ctx, each.Name, a.Spells))
	ok(t, chars.SaveMapTimes(ctx, each.Name, a.MapTimes))
	ok(t, items.SaveInventory(ctx, each.ID, a.Inventory, a.Equip))
	ok(t, buffs.SaveBuffs(ctx, each.ID, a.Buffs))
	ok(t, chars.SetOnline(ctx, each.ID, false))
	ok(t, chars.SavePlayer(ctx, b))
	stored := func(id int32) (rows []map[string]any) {
		t.Helper()
		for table, key := range map[string]string{"characters": "id", "character_items": "char_id", "character_buffs": "char_id"} {
			var raw []byte
			if err := db.Pool.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(t) - '{id,char_id,obj_id,name,created_at,birthday,updated_at}'::text[] ORDER BY to_jsonb(t)->>'skill_id'), '[]') FROM `+table+` t WHERE `+key+` = $1`, id).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			var part []map[string]any
			ok(t, json.Unmarshal(raw, &part))
			rows = append(rows, map[string]any{table: part})
		}
		return rows
	}
	byTable := func(id int32) map[string]any {
		all := map[string]any{}
		for _, row := range stored(id) {
			for table, part := range row {
				all[table] = part
			}
		}
		return all
	}
	want, got := byTable(each.ID), byTable(once.ID)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("一次寫完的結果不一樣\n一次 %v\n逐項 %v", got, want)
	}

	// 沒有 buff、沒有學過魔法也要寫入，清掉上一次的；其中一項失敗時整筆不算數
	restore := failOn(t, db, "character_items", "INSERT", "NEW.obj_id = 730000009")
	defer restore()
	bad := save(once, 50, 730000009)
	bad.Buffs, bad.Spells, bad.MapTimes = nil, nil, nil
	if err := chars.SavePlayer(ctx, bad); err == nil {
		t.Fatal("道具寫不進去要回傳錯誤")
	}
	if now := byTable(once.ID); !reflect.DeepEqual(now, got) {
		t.Fatalf("失敗時不可以只存一半：%v", now)
	}
	good := save(once, 50, 730000003)
	good.Buffs, good.Spells, good.MapTimes = nil, nil, nil
	ok(t, chars.SavePlayer(ctx, good))
	if spells := must[[]int32](t)(chars.LoadKnownSpells(ctx, once.Name)); len(spells) != 0 {
		t.Errorf("魔法沒有清掉：%v", spells)
	}
	if left := must[[]BuffRow](t)(buffs.LoadByCharID(ctx, once.ID)); len(left) != 0 {
		t.Errorf("buff 沒有清掉：%v", left)
	}

	gone, cancel := context.WithCancel(ctx)
	cancel()
	if chars.SavePlayer(gone, good) == nil {
		t.Error("取消後要回傳錯誤")
	}
}

// 增益存檔：還在的更新、新的加入、沒有的刪掉；還在的不可以刪掉重寫。
func TestBuffsAreUpdatedInPlace(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if _, err := NewAccountRepo(db).Create(ctx, "buffs", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	c := &CharacterRow{AccountName: "buffs", Name: "增益", Level: 1}
	ok(t, NewCharacterRepo(db).Create(ctx, c))
	repo := NewBuffRepo(db)
	ok(t, repo.SaveBuffs(ctx, c.ID, []BuffRow{{SkillID: 1, RemainingTime: 100}, {SkillID: 2, RemainingTime: 50}}))
	for _, sql := range []string{
		`CREATE FUNCTION no_delete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION '還在的增益被刪掉重寫'; END $$`,
		`CREATE TRIGGER keep BEFORE DELETE ON character_buffs FOR EACH ROW WHEN (OLD.skill_id = 1) EXECUTE FUNCTION no_delete()`,
	} {
		if _, err := db.Pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	full := BuffRow{CharID: c.ID, SkillID: 1, RemainingTime: 40, PolyID: 2, DeltaAC: 3, DeltaStr: 4, DeltaDex: 5, DeltaCon: 6, DeltaWis: 7, DeltaIntel: 8, DeltaCha: 9,
		DeltaMaxHP: 10, DeltaMaxMP: 11, DeltaHitMod: 12, DeltaDmgMod: 13, DeltaSP: 14, DeltaMR: 15, DeltaHPR: 16, DeltaMPR: 17, DeltaBowHit: 18, DeltaBowDmg: 19,
		DeltaFireRes: 20, DeltaWaterRes: 21, DeltaWindRes: 22, DeltaEarthRes: 23, DeltaDodge: 24, SetMoveSpeed: 1, SetBraveSpeed: 2}
	ok(t, repo.SaveBuffs(ctx, c.ID, []BuffRow{full, {SkillID: 3, RemainingTime: 9}}))
	got := must[[]BuffRow](t)(repo.LoadByCharID(ctx, c.ID))
	slices.SortFunc(got, func(a, b BuffRow) int { return int(a.SkillID - b.SkillID) })
	if want := []BuffRow{full, {CharID: c.ID, SkillID: 3, RemainingTime: 9}}; !slices.Equal(got, want) {
		t.Errorf("存到 %+v\n應該是 %+v", got, want)
	}
}

// 只清過期的血盟倉庫紀錄，不管是哪個血盟的。
func TestPurgeClanWarehouseHistory(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if _, err := db.Pool.Exec(ctx, `INSERT INTO clan_warehouse_history (clan_id, char_name, type, item_name, item_count, record_time)
		SELECT clan, '甲', 0, '水', 1, NOW() - days * INTERVAL '1 day' FROM unnest(ARRAY[1, 2]) AS clan, unnest(ARRAY[0, 6, 8, 30]) AS days`); err != nil {
		t.Fatal(err)
	}
	if n := must[int64](t)(NewWarehouseRepo(db).PurgeClanWarehouseHistory(ctx, time.Now().AddDate(0, 0, -7))); n != 4 {
		t.Errorf("清了 %d 筆", n)
	}
	if left := count(t, db, `SELECT COUNT(*) FROM clan_warehouse_history`); left != 4 {
		t.Errorf("剩 %d 筆", left)
	}
}

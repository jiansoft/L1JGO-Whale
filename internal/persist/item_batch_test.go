package persist

import (
	"reflect"
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 整份背包用 pgx.Batch 一次寫入：大量道具全數寫入；任一筆失敗整份回滾，保留上次的存檔。
func TestSaveInventoryBatch(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if _, err := NewAccountRepo(db).Create(ctx, "batch", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	hero := &CharacterRow{AccountName: "batch", Name: "批次", Level: 1}
	ok(t, NewCharacterRepo(db).Create(ctx, hero))
	items := NewItemRepo(db)

	inv := world.NewInventory()
	for i := range int32(250) {
		inv.AddItemWithID(700_000_000+i, 40010, 1, "藥水", 0, 0, false, 1)
	}
	ok(t, items.SaveInventory(ctx, hero.ID, inv, &world.Equipment{}))
	if rows := must[[]ItemRow](t)(items.LoadByCharID(ctx, hero.ID)); len(rows) != 250 {
		t.Fatalf("寫入 %d 件，預期 250", len(rows))
	}

	// 第 3 件寫入失敗：前面的刪除與寫入都要回滾
	smaller := world.NewInventory()
	for i := range int32(5) {
		smaller.AddItemWithID(710_000_000+i, 40010, 1, "藥水", 0, 0, false, 1)
	}
	restore := failOn(t, db, "character_items", "INSERT", "NEW.obj_id = 710000002")
	if err := items.SaveInventory(ctx, hero.ID, smaller, &world.Equipment{}); err == nil {
		t.Fatal("中途失敗應回傳錯誤")
	}
	restore()
	if rows := must[[]ItemRow](t)(items.LoadByCharID(ctx, hero.ID)); len(rows) != 250 {
		t.Fatalf("失敗後應保留上次存檔，剩 %d 件", len(rows))
	}
}

// 每次存檔只寫有變的道具：沒變的留在原來那一列，不會一直用掉新的 id；任何一個欄位變了都要存到。
func TestSaveInventoryWritesOnlyChanges(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if _, err := NewAccountRepo(db).Create(ctx, "changes", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	chars, items := NewCharacterRepo(db), NewItemRepo(db)
	hero, other := &CharacterRow{AccountName: "changes", Name: "有變的", Level: 1}, &CharacterRow{AccountName: "changes", Name: "別人", Level: 1}
	ok(t, chars.Create(ctx, hero))
	ok(t, chars.Create(ctx, other))
	mine := world.NewInventory()
	for i := range int32(5) {
		mine.Items = append(mine.Items, &world.InvItem{ObjectID: 750_000_001 + i, ItemID: 20001, Count: 1, Bless: 1})
	}
	theirs := &world.Inventory{Items: []*world.InvItem{{ObjectID: 760_000_001, ItemID: 40010, Count: 9}}}
	equip := &world.Equipment{}
	ok(t, items.SaveInventory(ctx, hero.ID, mine, equip))
	ok(t, items.SaveInventory(ctx, other.ID, theirs, &world.Equipment{}))
	load := func(charID int32) []ItemRow { return must[[]ItemRow](t)(items.LoadByCharID(ctx, charID)) }
	// written 是從上一次呼叫到現在，寫過的列數與用掉的 id
	var version, serial int64
	written := func() (rows int, ids int64) {
		var last, newest int64
		ok(t, db.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE xmin::text::bigint > $1), max(xmin::text::bigint), (SELECT last_value FROM character_items_id_seq)
			FROM character_items`, version).Scan(&rows, &newest, &last))
		ids, version, serial = last-serial, newest, last
		return rows, ids
	}
	written()
	first := load(hero.ID)

	it := mine.Items[1]
	for name, change := range map[string]func(){
		"沒有變":    func() {},
		"種類":     func() { it.ItemID = 20002 },
		"數量":     func() { it.Count = 2 },
		"強化":     func() { it.EnchantLvl = -1 },
		"祝福":     func() { it.Bless = 129 },
		"裝備":     func() { it.Equipped = true },
		"鑑定":     func() { it.Identified = true },
		"損壞":     func() { it.Durability = 3 },
		"屬性":     func() { it.AttrEnchantKind = 2 },
		"屬性階段":   func() { it.AttrEnchantLevel = 3 },
		"房間鑰匙":   func() { it.InnKeyID = 7 },
		"旅館":     func() { it.InnNpcID = 8 },
		"會議室":    func() { it.InnHall = true },
		"租約":     func() { it.InnDueTime = 1_700_000_000 },
		"充能":     func() { it.ChargeCount = 5 },
		"上次使用時間": func() { it.LastUsedAt = 1_700_000_100 },
		"飾品加成":   func() { it.Acc.MDef = 4 },
		"剩餘秒數":   func() { it.RemainTime = 60 },
	} {
		change()
		ok(t, chars.SavePlayer(ctx, &PlayerSave{CharID: hero.ID, Character: must[*CharacterRow](t)(chars.LoadByName(ctx, hero.Name)), Inventory: mine, Equip: equip}))
		want := 1
		if name == "沒有變" {
			want = 0
		}
		if rows, ids := written(); rows != want || ids != 0 {
			t.Errorf("%s：寫了 %d 列、用掉 %d 個 id，應該是 %d 與 0", name, rows, ids, want)
		}
	}
	equip.Set(world.SlotWeapon, it)
	ok(t, items.SaveInventory(ctx, hero.ID, mine, equip))
	if rows, _ := written(); rows != 1 {
		t.Errorf("換裝備位置寫了 %d 列，應該是 1", rows)
	}
	want := first[1]
	want.ItemID, want.Count, want.EnchantLvl, want.Bless, want.Equipped, want.Identified, want.EquipSlot = 20002, 2, -1, 129, true, true, int16(world.SlotWeapon)
	want.Durability, want.AttrEnchantKind, want.AttrEnchantLevel, want.InnKeyID, want.InnNpcID, want.InnHall = 3, 2, 3, 7, 8, true
	want.InnDueTime, want.ChargeCount, want.LastUsedAt, want.RemainTime = 1_700_000_000, 5, 1_700_000_100, 60
	want.AccBonus = it.Acc.Slice()
	if got := load(hero.ID); !reflect.DeepEqual(got, []ItemRow{first[0], want, first[2], first[3], first[4]}) {
		t.Errorf("只有第二件有變，而且順序不變：\n%+v", got)
	}

	// 少一件、多一件，別人的背包不受影響
	added := &world.InvItem{ObjectID: 750_000_009, ItemID: 40010, Count: 3}
	mine.Items = append(mine.Items[:2:2], mine.Items[3], mine.Items[4], added)
	ok(t, items.SaveInventory(ctx, hero.ID, mine, equip))
	if rows, ids := written(); rows != 1 || ids != 1 {
		t.Errorf("只多一件，寫了 %d 列、用掉 %d 個 id", rows, ids)
	}
	got := load(hero.ID)
	if len(got) != 5 || got[2].ID != first[3].ID || got[4].ObjID != added.ObjectID || got[4].Count != 3 || len(load(other.ID)) != 1 {
		t.Errorf("背包應該少掉第三件、最後多一件：%+v", got)
	}

	// 編號重複或沒有編號時分不出誰是誰，一件都不能少
	for _, id := range []int32{added.ObjectID, 0} {
		mine.Items = append(mine.Items, &world.InvItem{ObjectID: id, ItemID: 40011, Count: 1})
		for range 2 {
			ok(t, items.SaveInventory(ctx, hero.ID, mine, equip))
			if got := load(hero.ID); len(got) != len(mine.Items) {
				t.Errorf("編號 %d：存了 %d 件，讀出來 %d 件", id, len(mine.Items), len(got))
			}
		}
	}
	ok(t, items.SaveInventory(ctx, hero.ID, world.NewInventory(), equip))
	if n := len(load(hero.ID)); n != 0 || len(load(other.ID)) != 1 {
		t.Errorf("背包清空後還剩 %d 件", n)
	}
}

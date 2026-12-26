package persist

import (
	"reflect"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/world"
)

// 每個欄位都填不一樣的值，存進去再讀回來要一模一樣：語句裡的順序寫錯時，數字會跑到別的欄位。
func TestSavePlayerKeepsEveryField(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if _, err := NewAccountRepo(db).Create(ctx, "fields", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	chars, items := NewCharacterRepo(db), NewItemRepo(db)
	hero := &CharacterRow{AccountName: "fields", Name: "每個欄位", Level: 1}
	ok(t, chars.Create(ctx, hero))
	row := *must[*CharacterRow](t)(chars.LoadByName(ctx, hero.Name))
	created := row
	fields := reflect.ValueOf(&row).Elem()
	for i := range fields.NumField() {
		if f := fields.Field(i); f.CanInt() {
			f.SetInt(int64(100 + i))
		}
	}
	killed, elf := time.Unix(1_700_000_000, 0), time.Unix(1_700_000_100, 0)
	row.Title, row.ClanName, row.InitialStats, row.LastPK, row.LastElfPK = "稱號", "血盟", []int16{1, 2, 3, 4, 5, 6}, &killed, &elf
	// 創角後不會變，或另外存的
	row.ID, row.ClassType, row.Sex, row.ClassID, row.AccessLevel, row.Birthday = created.ID, created.ClassType, created.Sex, created.ClassID, created.AccessLevel, created.Birthday
	row.AC, row.HomeTownID = created.AC, 3

	plain := &world.InvItem{ObjectID: 740000001, ItemID: 40010, Count: 250}
	sword := &world.InvItem{
		ObjectID: 740000002, ItemID: 41, Count: 1, EnchantLvl: -3, Bless: 129, Equipped: true, Identified: true, Durability: 5,
		AttrEnchantKind: 8, AttrEnchantLevel: 4, InnKeyID: 11, InnNpcID: 12, InnHall: true, InnDueTime: 1_700_000_200,
		ChargeCount: 13, LastUsedAt: 1_700_000_300, RemainTime: 14, Acc: world.AccessoryBonus{EarthMR: 1, FireMR: -2, WaterMR: 3, WindMR: 4, HPR: 5, MPR: 6, HP: 7, MP: 8, MDef: 9, SP: 10},
	}
	ring := &world.InvItem{ObjectID: 740000003, ItemID: 20280, Count: 1, Equipped: true}
	equip := &world.Equipment{}
	equip.Set(world.SlotWeapon, sword)
	equip.Set(world.SlotRing2, ring)
	inv := &world.Inventory{Items: []*world.InvItem{sword, plain, ring}}
	ok(t, chars.SavePlayer(ctx, &PlayerSave{CharID: hero.ID, Character: &row, Inventory: inv, Equip: equip, MapTimes: map[int]int{53: 70}}))

	got := must[*CharacterRow](t)(chars.LoadByName(ctx, hero.Name))
	for _, at := range []*time.Time{got.LastPK, got.LastElfPK} {
		if at != nil {
			*at = at.Local()
		}
	}
	for i := range fields.NumField() {
		if want, have := fields.Field(i).Interface(), reflect.ValueOf(got).Elem().Field(i).Interface(); !reflect.DeepEqual(have, want) {
			t.Errorf("%s 存進去是 %v，讀出來是 %v", fields.Type().Field(i).Name, want, have)
		}
	}
	if times := must[map[int]int](t)(chars.LoadMapTimes(ctx, hero.Name)); times[53] != 70 {
		t.Errorf("限時地圖讀出來是 %v", times)
	}

	want := []ItemRow{
		{
			ObjID: 740000002, ItemID: 41, Count: 1, EnchantLvl: -3, Bless: 129, Equipped: true, Identified: true, EquipSlot: int16(world.SlotWeapon), Durability: 5,
			AttrEnchantKind: 8, AttrEnchantLevel: 4, InnKeyID: 11, InnNpcID: 12, InnHall: true, InnDueTime: 1_700_000_200,
			ChargeCount: 13, LastUsedAt: 1_700_000_300, RemainTime: 14, AccBonus: []int16{1, -2, 3, 4, 5, 6, 7, 8, 9, 10},
		},
		{ObjID: 740000001, ItemID: 40010, Count: 250, AccBonus: []int16{}},
		{ObjID: 740000003, ItemID: 20280, Count: 1, Equipped: true, EquipSlot: int16(world.SlotRing2), AccBonus: []int16{}},
	}
	have := must[[]ItemRow](t)(items.LoadByCharID(ctx, hero.ID))
	for i := range have {
		if i > 0 && have[i].ID <= have[i-1].ID {
			t.Errorf("道具的順序和背包不一樣：%v", have)
		}
		have[i].ID, have[i].CharID = 0, 0
	}
	if !reflect.DeepEqual(have, want) {
		t.Errorf("道具讀出來是\n%+v\n應該是\n%+v", have, want)
	}
	var unset int
	ok(t, db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM character_items WHERE char_id = $1 AND inn_due_time IS NULL AND last_used_at IS NULL`, hero.ID).Scan(&unset))
	if unset != 2 {
		t.Errorf("沒有設定時間的道具應該有 2 件，資料庫裡有 %d 件", unset)
	}

	// 沒有紀錄限時地圖時留著原本的；背包清空也要存得進去
	ok(t, chars.SavePlayer(ctx, &PlayerSave{CharID: hero.ID, Character: &row, Inventory: world.NewInventory(), Equip: &world.Equipment{}}))
	if times := must[map[int]int](t)(chars.LoadMapTimes(ctx, hero.Name)); times[53] != 70 {
		t.Errorf("沒有新的紀錄，限時地圖卻變成 %v", times)
	}
	if left := must[[]ItemRow](t)(items.LoadByCharID(ctx, hero.ID)); len(left) != 0 {
		t.Errorf("背包清空後資料庫還有 %d 件", len(left))
	}
}

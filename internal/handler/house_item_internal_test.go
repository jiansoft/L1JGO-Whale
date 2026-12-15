package handler

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// 每個住宅編號區段對應到正確的城鎮、傳送點與地下室。
func TestHouseLocationsByTown(t *testing.T) {
	houses, err := data.LoadHouseTable("../../data/yaml/house_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	deps := &Deps{Houses: houses}
	for town, id := range map[string]int32{"奇岩": 262145, "海音": 327681, "亞丁": 458753, "古魯丁": 524289} {
		if got := houseTownName(id); got != town {
			t.Errorf("houseTownName(%d)=%q 應為 %q", id, got, town)
		}
		for n := range 4 {
			if x, y, m := getHouseTeleportLoc(id, n); n == 0 && (x == 0 || y == 0 || m < 0) {
				t.Errorf("%s 缺傳送點", town)
			}
		}
		if x, _, _ := getBasementLoc(id, &data.HouseLocation{HouseID: id, HomeX: 1, HomeY: 2, MapID: 3}); x == 0 {
			t.Errorf("%s 地下室座標為 0", town)
		}
		if getHouseName(id, deps) == "" {
			t.Errorf("%s 小屋沒有名稱", town)
		}
	}
	if houseTownName(1) != "" || getHouseName(1, deps) == "" {
		t.Error("未知住宅的名稱處理錯誤")
	}
	if x, y, _ := getHouseTeleportLoc(1, 0); x != 0 || y != 0 {
		t.Error("未知住宅不應有傳送點")
	}
	if x, _, _ := getHouseTeleportLoc(262145, 99); x != 0 {
		t.Error("超出範圍的傳送點應為 0")
	}
	if houseArea(&data.HouseLocation{X1: 1, Y1: 1, X2: 3, Y2: 3, X3: 5, Y3: 5, X4: 6, Y4: 6}) != 13 {
		t.Error("兩塊區域面積計算錯誤")
	}
	if houseArea(&data.HouseLocation{X1: 5, Y1: 5, X2: 1, Y2: 1}) < 0 {
		t.Error("面積不可為負")
	}
}

// 裝備的每一項加成都要寫進狀態封包；所有道具都能組出狀態資料。
func TestItemStatusBytesCoverAllBonuses(t *testing.T) {
	info := &data.ItemInfo{ItemID: 1, Category: data.CategoryArmor, Type: "amulet", HitMod: 1, DmgMod: 2, AC: -1,
		AddStr: 1, AddDex: 2, AddCon: 3, AddInt: 4, AddWis: 5, AddCha: 6, AddHP: 7, AddMP: 8, AddSP: 9, AddHPR: 10, AddMPR: 11, MDef: 12}
	item := &world.InvItem{ItemID: 1, Count: 1, EnchantLvl: 3, Identified: true}
	plain := *info
	plain.AddStr, plain.AddDex, plain.AddCon, plain.AddWis, plain.AddSP, plain.AddHPR, plain.AddMPR, plain.HitMod = 0, 0, 0, 0, 0, 0, 0, 0
	if full, less := len(appendEquipSuffix(nil, item, info)), len(appendEquipSuffix(nil, item, &plain)); full-less < 16 {
		t.Errorf("加成欄位長度差 %d", full-less)
	}
	for _, bless := range []byte{0, 1, 2, 128, 129, 130, 131, 132, 192} {
		item.Bless = bless
		itemStatusX(item, info)
		if buildViewName(item, info) == "" {
			t.Fatal("道具名稱不可為空")
		}
	}

	const dir = "../../data/yaml/"
	items, err := data.LoadItemTable(dir+"weapon_list.yaml", dir+"armor_list.yaml", dir+"etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for id := int32(1); id < 300000; id++ {
		if it := items.Get(id); it != nil {
			buildShopStatusBytes(it)
			buildStatusBytes(&world.InvItem{ItemID: id, Count: 1, EnchantLvl: 1, Equipped: true, Identified: true}, it)
		}
	}

	player := &world.PlayerInfo{ItemDelays: map[int]time.Time{}}
	now := time.Now()
	player.ItemDelays[3] = now.Add(time.Second)
	if !hasItemDelay(player, 3, now) || hasItemDelay(player, 4, now) || hasItemDelay(player, 3, now.Add(time.Minute)) {
		t.Error("道具冷卻判斷錯誤")
	}
	if !checkClassBitmask(0, 0) && !checkClassBitmask(1, 2) {
		t.Error("職業遮罩判斷錯誤")
	}
}

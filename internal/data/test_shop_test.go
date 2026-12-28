package data

import (
	"strings"
	"testing"
)

// 關掉之後，沒有任何「古代」商人站在外面，也沒有他們的商店；其他人都還在。
func TestCloseTestShops(t *testing.T) {
	npcs, err := LoadNpcTable("../../data/yaml/npc_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spawns, err := LoadSpawnList("../../data/yaml/spawn_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	shops, err := LoadShopTable("../../data/yaml/shop_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	merchant := func(id int32) bool {
		n := npcs.Get(id)
		return n != nil && strings.HasPrefix(n.Name, "古代") && strings.HasSuffix(n.Name, "商人")
	}
	stalls := 0
	for _, s := range spawns {
		if merchant(s.NpcID) {
			stalls++
			for _, item := range shops.Get(s.NpcID).SellingItems {
				if item.SellingPrice != 1 {
					t.Errorf("%d 賣的道具 %d 要 %d 元，不是測試用的商店", s.NpcID, item.ItemID, item.SellingPrice)
				}
			}
		}
	}
	if stalls != len(testShops) {
		t.Fatalf("外面有 %d 個古代商人，清單裡卻有 %d 個", stalls, len(testShops))
	}
	before, stores := len(spawns), shops.Count()
	left := CloseTestShops(spawns, shops)
	for _, s := range left {
		if merchant(s.NpcID) {
			t.Errorf("%d 還站在外面", s.NpcID)
		}
	}
	if len(left) != before-stalls || shops.Count() != stores-stalls {
		t.Errorf("拿掉 %d 個出生點、%d 間商店，應該都是 %d", before-len(left), stores-shops.Count(), stalls)
	}
}

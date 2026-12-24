package data

import "testing"

// 商店賣的道具都要有道具資料，否則客戶端只會看到編號，買了也沒反應。
func TestShopItemsExist(t *testing.T) {
	const dir = "../../data/yaml/"
	items, err := LoadItemTable(dir+"weapon_list.yaml", dir+"armor_list.yaml", dir+"etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	shops, err := LoadShopTable(dir + "shop_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for npcID, shop := range shops.shops {
		for _, list := range [][]*ShopItem{shop.SellingItems, shop.PurchasingItems} {
			for _, it := range list {
				if items.Get(it.ItemID) == nil {
					t.Errorf("商店 %d 的道具 %d 不存在", npcID, it.ItemID)
				}
			}
		}
	}

	// 補上的道具數值照 l1j-tw
	ring := items.Get(21092)
	if ring.AddHPR != 1 || ring.AddMPR != 1 || ring.MDef != 2 || ring.WeightReduction != 3 || ring.Graded || !ring.Tradeable {
		t.Errorf("新生戒指 %+v", ring)
	}
	helm := items.Get(21108)
	if helm.AC != -9 || helm.AddStr != 1 || helm.AddInt != 1 || helm.Tradeable {
		t.Errorf("霸王頭盔 %+v", helm)
	}
	stat := map[int32]func(*ItemInfo) int{
		21028: func(i *ItemInfo) int { return int(i.AddStr) }, 21029: func(i *ItemInfo) int { return int(i.AddDex) },
		21030: func(i *ItemInfo) int { return int(i.AddCha) }, 21031: func(i *ItemInfo) int { return int(i.AddInt) },
		21032: func(i *ItemInfo) int { return int(i.AddCon) }, 21033: func(i *ItemInfo) int { return int(i.AddWis) },
	}
	for id, add := range stat {
		if it := items.Get(id); add(it) != 1 || it.Tradeable || it.SafeEnchant != 4 {
			t.Errorf("T 恤 %d %+v", id, it)
		}
	}
}

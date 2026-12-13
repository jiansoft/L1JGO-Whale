package data

import "testing"

func TestDragonArmorMakingRecipesMatchGameData(t *testing.T) {
	making, err := LoadItemMakingTable("../../data/yaml/item_making_list.yaml")
	if err != nil {
		t.Fatalf("載入 item_making_list.yaml 失敗: %v", err)
	}
	items, err := LoadItemTable("../../data/yaml/weapon_list.yaml", "../../data/yaml/armor_list.yaml", "../../data/yaml/etcitem_list.yaml")
	if err != nil {
		t.Fatalf("載入物品表失敗: %v", err)
	}
	npcs, err := LoadNpcTable("../../data/yaml/npc_list.yaml")
	if err != nil {
		t.Fatalf("載入 NPC 表失敗: %v", err)
	}

	want := []struct {
		npcID  int32
		action string
		outID  int32
		heart  int32
	}{
		{81282, "request elite antharas plate armor", 21200, 40346},
		{81282, "request elite fafurion plate armor", 21204, 40362},
		{81282, "request elite lindvior plate armor", 21208, 40370},
		{81282, "request elite valakas plate armor", 21212, 40354},
		{81283, "request elite antharas robe", 21201, 40346},
		{81283, "request elite fafurion robe", 21205, 40362},
		{81283, "request elite lindvior robe", 21209, 40370},
		{81283, "request elite valakas robe", 21213, 40354},
		{81284, "request elite antharas leather armor", 21202, 40346},
		{81284, "request elite fafurion leather armor", 21206, 40362},
		{81284, "request elite lindvior leather armor", 21210, 40370},
		{81284, "request elite valakas leather armor", 21214, 40354},
		{81285, "request elite antharas scale armor", 21203, 40346},
		{81285, "request elite fafurion scale armor", 21207, 40362},
		{81285, "request elite lindvior scale armor", 21211, 40370},
		{81285, "request elite valakas scale armor", 21215, 40354},
	}

	for _, tc := range want {
		if npcs.Get(tc.npcID) == nil {
			t.Fatalf("NPC 表缺少龍甲工匠 %d", tc.npcID)
		}
		r := making.GetByNpcAction(tc.npcID, tc.action)
		if r == nil {
			t.Fatalf("缺少配方 npc=%d action=%q", tc.npcID, tc.action)
		}
		if len(r.Items) != 1 || r.Items[0].ItemID != tc.outID {
			t.Fatalf("配方 %q 成品 = %+v，want item_id=%d", tc.action, r.Items, tc.outID)
		}
		outInfo := items.Get(tc.outID)
		if outInfo == nil {
			t.Fatalf("物品表缺少成品 %d", tc.outID)
		}
		if outInfo.Name != r.Note {
			t.Fatalf("配方 %q note=%q 與物品名 %q 不符", tc.action, r.Note, outInfo.Name)
		}
		hasHeart := false
		for _, mat := range r.Materials {
			if items.Get(mat.ItemID) == nil {
				t.Fatalf("配方 %q 材料 %d 不存在於物品表", tc.action, mat.ItemID)
			}
			if mat.ItemID == tc.heart && mat.Amount == 2 {
				hasHeart = true
			}
		}
		if !hasHeart {
			t.Fatalf("配方 %q 缺少對應龍之心 %d × 2", tc.action, tc.heart)
		}
	}
}

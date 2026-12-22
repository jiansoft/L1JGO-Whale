package data

import "testing"

func TestTowns(t *testing.T) {
	towns := load(t, LoadTownTable, "town_list.yaml")
	npcs := load(t, LoadNpcTable, "npc_list.yaml")
	if towns.Count() != 10 {
		t.Fatalf("有居民制度的村莊是 10 個：%d", towns.Count())
	}
	for _, town := range towns.towns {
		if towns.Get(town.ID).Name != town.Name || towns.ByMaster(town.Master).ID != town.ID || towns.ByAdviser(town.Adviser).ID != town.ID {
			t.Errorf("%s 查不到", town.Name)
		}
		for _, id := range append([]int32{town.Master, town.Adviser}, town.Shops...) {
			if npcs.Get(id) == nil {
				t.Errorf("%s 的 NPC %d 不存在", town.Name, id)
			}
		}
		for _, id := range town.Shops {
			if towns.ByShop(id).ID != town.ID {
				t.Errorf("商人 %d 不屬於 %s", id, town.Name)
			}
		}
	}
	var none *TownTable
	if none.Get(1) != nil || none.ByMaster(1) != nil || none.ByAdviser(1) != nil || none.ByShop(1) != nil || none.Count() != 0 {
		t.Fatal("沒有資料表時查不到任何村莊")
	}
	home := [][2]int32{{1, 1}}
	for _, bad := range [][]Town{{{ID: 1}}, {{ID: 1, Return: home}, {ID: 1, Return: home}}} {
		if _, err := NewTownTable(bad); err == nil {
			t.Errorf("%+v 應該回報錯誤", bad)
		}
	}
	if npcs.Get(45226).Karma != 2 || npcs.Get(45315).Karma != -2 {
		t.Fatal("友好度沒有載入")
	}
}

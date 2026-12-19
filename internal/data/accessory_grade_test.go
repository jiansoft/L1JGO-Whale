package data

import "testing"

// 可強化的飾品要帶出 Java armor.grade；一般防具與武器沒有等級。
func TestAccessoryGradesLoaded(t *testing.T) {
	items, err := LoadItemTable("../../data/yaml/weapon_list.yaml", "../../data/yaml/armor_list.yaml", "../../data/yaml/etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int32]int{20250: 0, 20254: 1, 20244: 2} {
		info := items.Get(id)
		if info == nil || !info.Graded || info.Grade != want {
			t.Errorf("%d 等級 %+v，要 %d", id, info, want)
		}
	}
	if info := items.Get(20001); info == nil || info.Graded {
		t.Errorf("皮帽子沒有飾品等級：%+v", info)
	}
}

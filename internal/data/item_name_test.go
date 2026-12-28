package data

import (
	"testing"

	"golang.org/x/text/encoding/traditionalchinese"
)

// 客戶端用 Big5 顯示名稱，道具名稱裡不能有 Big5 沒有的字（例如簡體字），不然會變成亂碼。
func TestItemNamesFitBig5(t *testing.T) {
	items, err := LoadItemTable("../../data/yaml/weapon_list.yaml", "../../data/yaml/armor_list.yaml", "../../data/yaml/etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range items.items {
		if _, err := traditionalchinese.Big5.NewEncoder().String(info.Name); err != nil {
			t.Errorf("道具 %d 的名稱「%s」有 Big5 沒有的字", info.ItemID, info.Name)
		}
	}
}

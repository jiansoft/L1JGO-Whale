package data

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// SetItem 是套裝裡的一項道具。
type SetItem struct {
	ItemID  int32 `yaml:"item_id"`
	Count   int32 `yaml:"count"` // 預設 1
	Enchant int8  `yaml:"enchant"`
}

// ItemSetTable 是 GM 指令 .itemset 可以給的套裝；nil 代表沒有任何套裝。
type ItemSetTable struct {
	names []string
	sets  map[string][]SetItem // 小寫名稱 → 道具
}

// LoadItemSetTable 從 YAML 載入套裝；道具不存在、名稱重複或沒有道具時回傳錯誤。
func LoadItemSetTable(path string, items *ItemTable) (*ItemSetTable, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("讀取 GM 套裝: %w", err)
	}
	var file struct {
		Sets []struct {
			Name  string    `yaml:"name"`
			Items []SetItem `yaml:"items"`
		} `yaml:"sets"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("解析 GM 套裝: %w", err)
	}
	t := &ItemSetTable{sets: map[string][]SetItem{}}
	for _, set := range file.Sets {
		key := strings.ToLower(set.Name)
		if key == "" || len(set.Items) == 0 || t.sets[key] != nil {
			return nil, fmt.Errorf("GM 套裝 %q 沒有名稱、沒有道具或名稱重複", set.Name)
		}
		for i := range set.Items {
			it := &set.Items[i]
			if items.Get(it.ItemID) == nil {
				return nil, fmt.Errorf("GM 套裝 %q: 找不到道具 %d", set.Name, it.ItemID)
			}
			it.Count = max(it.Count, 1)
		}
		t.names = append(t.names, set.Name)
		t.sets[key] = set.Items
	}
	return t, nil
}

// Names 依設定檔的順序列出套裝名稱。
func (t *ItemSetTable) Names() []string {
	if t == nil {
		return nil
	}
	return t.names
}

// Get 回傳套裝的道具，名稱不分大小寫；沒有這個套裝時回傳 nil。
func (t *ItemSetTable) Get(name string) []SetItem {
	if t == nil {
		return nil
	}
	return t.sets[strings.ToLower(name)]
}

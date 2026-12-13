package data

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// beginnerClasses 對應 PlayerInfo.ClassType（0=王族 … 6=幻術師）。
var beginnerClasses = []string{"prince", "knight", "elf", "wizard", "darkelf", "dragonknight", "illusionist"}

// BeginnerItem 是新角色的一項初始道具。
type BeginnerItem struct {
	ItemID      int32  `yaml:"item_id"`
	Count       int32  `yaml:"count"`
	Class       string `yaml:"class"` // all 或職業名稱
	Enchant     int16  `yaml:"enchant"`
	ChargeCount int16  `yaml:"charge_count"`
}

// BeginnerItemTable 是新角色的初始道具清單（Java: beginner）。
type BeginnerItemTable struct {
	items []BeginnerItem
}

// ForClass 回傳指定職業的初始道具（含所有職業共用的）。
func (t *BeginnerItemTable) ForClass(classType int16) []BeginnerItem {
	if t == nil {
		return nil
	}
	class := ""
	if int(classType) >= 0 && int(classType) < len(beginnerClasses) {
		class = beginnerClasses[classType]
	}
	var out []BeginnerItem
	for _, it := range t.items {
		if it.Class == "all" || it.Class == class {
			out = append(out, it)
		}
	}
	return out
}

// LoadBeginnerItemTable 載入 beginner_items.yaml，並確認道具都存在。
func LoadBeginnerItemTable(path string, items *ItemTable) (*BeginnerItemTable, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read beginner_items: %w", err)
	}
	var file struct {
		Items []BeginnerItem `yaml:"items"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("parse beginner_items: %w", err)
	}
	for _, it := range file.Items {
		if items != nil && items.Get(it.ItemID) == nil {
			return nil, fmt.Errorf("beginner_items: 找不到道具 %d", it.ItemID)
		}
		if it.Count <= 0 {
			return nil, fmt.Errorf("beginner_items: 道具 %d 數量必須大於 0", it.ItemID)
		}
	}
	return &BeginnerItemTable{items: file.Items}, nil
}

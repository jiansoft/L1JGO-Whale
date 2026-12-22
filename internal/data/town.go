package data

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Town 是有居民制度的村莊（Java: L1TownLocation）。
type Town struct {
	ID      int32      `yaml:"id"`
	Name    string     `yaml:"name"`
	MapID   int16      `yaml:"map_id"`
	Return  [][2]int32 `yaml:"return"`  // 傳送回村莊的落點
	Master  int32      `yaml:"master"`  // 村莊管理人
	Adviser int32      `yaml:"adviser"` // 副村長
	Shops   []int32    `yaml:"shops"`   // 營業額算在這個村莊的商人
}

// TownTable 是村莊索引表；nil 代表沒有任何村莊。
type TownTable struct {
	towns     []Town
	byID      map[int32]*Town
	byMaster  map[int32]*Town
	byAdviser map[int32]*Town
	byShop    map[int32]*Town
}

// LoadTownTable 從 YAML 載入村莊。
func LoadTownTable(path string) (*TownTable, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("讀取村莊資料: %w", err)
	}
	var file struct {
		Towns []Town `yaml:"towns"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("解析村莊資料: %w", err)
	}
	return NewTownTable(file.Towns)
}

// NewTownTable 建立索引；村莊沒有落點或編號重複時回傳錯誤。
func NewTownTable(towns []Town) (*TownTable, error) {
	t := &TownTable{
		towns: towns,
		byID:  map[int32]*Town{}, byMaster: map[int32]*Town{}, byAdviser: map[int32]*Town{}, byShop: map[int32]*Town{},
	}
	for i := range towns {
		town := &towns[i]
		if len(town.Return) == 0 || t.byID[town.ID] != nil {
			return nil, fmt.Errorf("村莊 %d 沒有落點或編號重複", town.ID)
		}
		t.byID[town.ID] = town
		t.byMaster[town.Master] = town
		t.byAdviser[town.Adviser] = town
		for _, npcID := range town.Shops {
			t.byShop[npcID] = town
		}
	}
	return t, nil
}

// Get 依編號查詢，沒有時回傳 nil。
func (t *TownTable) Get(id int32) *Town {
	if t == nil {
		return nil
	}
	return t.byID[id]
}

// ByMaster 依村莊管理人的 NPC 編號查詢，沒有時回傳 nil。
func (t *TownTable) ByMaster(npcID int32) *Town {
	if t == nil {
		return nil
	}
	return t.byMaster[npcID]
}

// ByAdviser 依副村長的 NPC 編號查詢，沒有時回傳 nil。
func (t *TownTable) ByAdviser(npcID int32) *Town {
	if t == nil {
		return nil
	}
	return t.byAdviser[npcID]
}

// ByShop 依商人的 NPC 編號查詢，沒有時回傳 nil。
func (t *TownTable) ByShop(npcID int32) *Town {
	if t == nil {
		return nil
	}
	return t.byShop[npcID]
}

// Count 回傳村莊數量。
func (t *TownTable) Count() int {
	if t == nil {
		return 0
	}
	return len(t.towns)
}

package data

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// LoginRelocation 是在某張地圖登出後，下次登入的位置（Java: getback_restart）。
type LoginRelocation struct {
	Area  int16 `yaml:"area"`
	X     int32 `yaml:"x"`
	Y     int32 `yaml:"y"`
	MapID int16 `yaml:"map_id"`
}

// LoginRelocationTable 以登出地圖查詢登入位置。
type LoginRelocationTable struct {
	byArea map[int16]LoginRelocation
}

// Get 回傳在 mapID 登出時的登入位置。
func (t *LoginRelocationTable) Get(mapID int16) (LoginRelocation, bool) {
	if t == nil {
		return LoginRelocation{}, false
	}
	r, ok := t.byArea[mapID]
	return r, ok
}

// Count 回傳設定筆數。
func (t *LoginRelocationTable) Count() int { return len(t.byArea) }

// LoadLoginRelocationTable 載入 getback_restart.yaml。
func LoadLoginRelocationTable(path string) (*LoginRelocationTable, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read getback_restart: %w", err)
	}
	var file struct {
		Relocations []LoginRelocation `yaml:"relocations"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("parse getback_restart: %w", err)
	}
	t := &LoginRelocationTable{byArea: make(map[int16]LoginRelocation, len(file.Relocations))}
	for _, r := range file.Relocations {
		t.byArea[r.Area] = r
	}
	return t, nil
}

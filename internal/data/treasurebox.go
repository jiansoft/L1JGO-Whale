package data

import (
	"fmt"
	"math/rand"
	"os"

	"gopkg.in/yaml.v3"
)

// TreasureItem 是寶箱內的一項道具。
type TreasureItem struct {
	ItemID int32 `yaml:"item_id"`
	Count  int32 `yaml:"count"`
	Chance int32 `yaml:"chance,omitempty"` // 百萬分率，只有隨機寶箱使用
}

// TreasureBox 是一種寶箱（Java: L1TreasureBox）。
// Random 為真時依機率抽一項，否則全部給予。
type TreasureBox struct {
	BoxID  int32          `yaml:"box_id"`
	Random bool           `yaml:"random,omitempty"`
	Items  []TreasureItem `yaml:"items,flow"`
}

// TreasureBoxTable 依寶箱道具 ID 索引。
type TreasureBoxTable struct {
	boxes map[int32]*TreasureBox
}

type treasureBoxFile struct {
	Boxes []TreasureBox `yaml:"boxes"`
}

// LoadTreasureBoxTable 載入寶箱資料。
func LoadTreasureBoxTable(path string) (*TreasureBoxTable, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read treasure_box: %w", err)
	}
	var f treasureBoxFile
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parse treasure_box: %w", err)
	}
	return NewTreasureBoxTable(f.Boxes)
}

// NewTreasureBoxTable 建立寶箱表；隨機寶箱必須有正的機率總和。
func NewTreasureBoxTable(boxes []TreasureBox) (*TreasureBoxTable, error) {
	t := &TreasureBoxTable{boxes: make(map[int32]*TreasureBox, len(boxes))}
	for i := range boxes {
		b := &boxes[i]
		if len(b.Items) == 0 || b.Random && b.totalChance() <= 0 {
			return nil, fmt.Errorf("寶箱 %d 沒有可以開出的道具", b.BoxID)
		}
		t.boxes[b.BoxID] = b
	}
	return t, nil
}

// Get 回傳寶箱，沒有則為 nil。
func (t *TreasureBoxTable) Get(boxID int32) *TreasureBox {
	if t == nil {
		return nil
	}
	return t.boxes[boxID]
}

// All 回傳所有寶箱，供資料檢查使用。
func (t *TreasureBoxTable) All() map[int32]*TreasureBox { return t.boxes }

// Count 回傳寶箱種類數。
func (t *TreasureBoxTable) Count() int {
	if t == nil {
		return 0
	}
	return len(t.boxes)
}

// Open 決定這次開出的道具。
func (b *TreasureBox) Open() []TreasureItem {
	if !b.Random {
		return b.Items
	}
	sum := b.totalChance()
	if sum <= 0 {
		return nil
	}
	return []TreasureItem{b.pick(rand.Int31n(sum))}
}

func (b *TreasureBox) totalChance() (sum int32) {
	for _, it := range b.Items {
		sum += it.Chance
	}
	return sum
}

// pick 依累積機率選出一項；roll 介於 0 與機率總和之間。
func (b *TreasureBox) pick(roll int32) TreasureItem {
	last := len(b.Items) - 1
	for _, it := range b.Items[:last] {
		if roll < it.Chance {
			return it
		}
		roll -= it.Chance
	}
	return b.Items[last]
}

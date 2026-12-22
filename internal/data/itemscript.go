package data

import (
	"errors"
	"fmt"
)

// ItemCombine 是把道具用在另一件道具上的合成：成功時目標換成 result（Java: C_ItemUSe 的 use_type=choice 道具）。
type ItemCombine struct {
	ItemID   int32  `yaml:"item"`
	Target   int32  `yaml:"target"`
	Result   int32  `yaml:"result"`
	Chance   int    `yaml:"chance,omitempty"`    // 成功率百分比，省略為必定成功
	Keep     bool   `yaml:"keep,omitempty"`      // 失敗時保留目標，只消耗道具
	OkMsg    uint16 `yaml:"ok_msg,omitempty"`    // 成功訊息，附上目標名稱
	FailMsg  uint16 `yaml:"fail_msg,omitempty"`  // 失敗訊息，附上目標名稱
	FailItem bool   `yaml:"fail_item,omitempty"` // 失敗訊息改附上使用的道具名稱
}

// itemScripts 索引使用道具時執行的腳本與合成。
type itemScripts struct {
	scripts  map[int32]*NpcScript
	combines map[int32][]ItemCombine
}

func newItemScripts(scripts []NpcScript, combines []ItemCombine) (itemScripts, error) {
	t := itemScripts{scripts: make(map[int32]*NpcScript), combines: make(map[int32][]ItemCombine)}
	for i := range scripts {
		s := &scripts[i]
		if len(s.ItemIDs) == 0 {
			return t, errors.New("道具腳本要有 item_ids")
		}
		if err := s.prepare(); err != nil {
			return t, fmt.Errorf("道具 %v 的腳本: %w", s.ItemIDs, err)
		}
		for _, id := range s.ItemIDs {
			if t.scripts[id] != nil {
				return t, fmt.Errorf("道具 %d 的腳本重複", id)
			}
			t.scripts[id] = s
		}
	}
	for _, c := range combines {
		if t.scripts[c.ItemID] != nil {
			return t, fmt.Errorf("道具 %d 同時有腳本與合成", c.ItemID)
		}
		t.combines[c.ItemID] = append(t.combines[c.ItemID], c)
	}
	return t, nil
}

// ForItem 回傳使用道具時執行的腳本，沒有則回傳 nil。
func (t *NpcScriptTable) ForItem(itemID int32) *NpcScript {
	if t == nil {
		return nil
	}
	return t.items.scripts[itemID]
}

// Combines 回傳道具可以做的合成。
func (t *NpcScriptTable) Combines(itemID int32) []ItemCombine {
	if t == nil {
		return nil
	}
	return t.items.combines[itemID]
}

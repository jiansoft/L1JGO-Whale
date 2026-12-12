package webui

import (
	"encoding/binary"
	"strings"
)

// spellIconFile 是客戶端的法術圖示對照表：uint16 little-endian 陣列，
// 第 N 個（從 1 起算）是 skill_id=N 的圖示編號，0 表示沒有。
// 圖示本身是一般的 .tbt，與道具圖示同一組編號。
const spellIconFile = "spellicon.idx"

func parseSpellIcons(raw []byte) []int32 {
	ids := make([]int32, len(raw)/2)
	for i := range ids {
		ids[i] = int32(binary.LittleEndian.Uint16(raw[i*2:]))
	}
	return ids
}

// skillBookPrefixes 是名稱格式為「前綴(技能名)」的技能書道具。
var skillBookPrefixes = []string{"技術書(", "龍騎士書板(", "記憶水晶("}

// fallbackItemIcons 建立「名稱 → 道具圖示」對照，供法術表沒有的 buff 使用：
// 技能書以技能名為鍵，其他道具（藥水等）以道具名為鍵。
func fallbackItemIcons(items map[int32]itemTemplate) map[string]int32 {
	out := map[string]int32{}
	ids := map[string]int32{} // 同名取 item_id 最小者，避免 map 迭代順序造成結果不定
	for id, it := range items {
		name := it.Name
		for _, prefix := range skillBookPrefixes {
			if inner, ok := strings.CutPrefix(name, prefix); ok {
				name = strings.TrimSuffix(inner, ")")
			}
		}
		if prev, ok := ids[name]; !ok || id < prev {
			ids[name], out[name] = id, it.InvGfx
		}
	}
	return out
}

// buffIcon 回傳 buff 的圖示編號；法術表優先，其次用同名道具，找不到回傳 0。
func (gd *gameData) buffIcon(skillID int32, spells []int32) int32 {
	if i := int(skillID) - 1; i >= 0 && i < len(spells) && spells[i] != 0 {
		return spells[i]
	}
	return gd.itemIconByName[gd.buffName(skillID)]
}

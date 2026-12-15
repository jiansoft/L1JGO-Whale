package webui

// 道具分類：倉庫篩選與新增道具的查詢共用。
// 分類依武器／防具種類與道具型態切成十來類，名稱用遊戲內的叫法。

type itemGroup struct{ Key, Label string }

// itemGroups 依顯示順序排列；Key 是前後端共用的代號。
var itemGroups = []itemGroup{
	{"weapon", "武器"},
	{"helm", "頭盔"}, {"armor", "盔甲"}, {"tshirt", "T恤"}, {"cloak", "斗篷"}, {"glove", "手套"},
	{"boots", "長靴"}, {"shield", "盾牌"}, {"guarder", "臂甲"}, {"belt", "腰帶"},
	{"amulet", "項鍊"}, {"ring", "戒指"}, {"earring", "耳環"}, {"armor_other", "其他防具"},
	{"potion", "藥水"}, {"scroll", "卷軸"}, {"spellbook", "魔法書"}, {"material", "材料"},
	{"food", "食物"}, {"box", "寶箱"}, {"gem", "寶石"}, {"arrow", "箭矢"}, {"wand", "魔杖"},
	{"doll", "魔法娃娃"}, {"pet", "寵物道具"}, {"quest", "任務道具"}, {"furniture", "家具"},
	{"etc_other", "其他道具"},
}

var itemGroupLabels = func() map[string]string {
	m := make(map[string]string, len(itemGroups))
	for _, g := range itemGroups {
		m[g.Key] = g.Label
	}
	return m
}()

var armorGroups = map[string]string{
	"helm": "helm", "armor": "armor", "T": "tshirt", "cloak": "cloak", "glove": "glove", "boots": "boots",
	"shield": "shield", "guarder": "guarder", "belt": "belt", "amulet": "amulet", "ring": "ring",
	"earring": "earring", "earring2": "earring",
}

var etcGroups = map[string]string{
	"potion": "potion", "scroll": "scroll", "spellbook": "spellbook", "material": "material", "food": "food",
	"treasure_box": "box", "gem": "gem", "gemstone": "gem", "arrow": "arrow", "sting": "arrow", "wand": "wand",
	"magic_doll": "doll", "petitem": "pet", "questitem": "quest", "furniture": "furniture",
}

// groupOf 回傳道具所屬分類的代號。
func groupOf(t itemTemplate) string {
	switch t.Category {
	case "weapon":
		return "weapon"
	case "armor":
		if g, ok := armorGroups[t.Type]; ok {
			return g
		}
		return "armor_other"
	}
	if g, ok := etcGroups[t.ItemType]; ok {
		return g
	}
	return "etc_other"
}

// groupChip 是倉庫篩選列上的一顆按鈕。
type groupChip struct {
	Key, Label string
	Count      int
}

// groupChips 統計清單裡各分類的數量，依 itemGroups 的順序回傳有東西的分類。
func groupChips(counts map[string]int) []groupChip {
	var out []groupChip
	for _, g := range itemGroups {
		if n := counts[g.Key]; n > 0 {
			out = append(out, groupChip{g.Key, g.Label, n})
		}
	}
	return out
}

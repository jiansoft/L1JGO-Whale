package data

import "testing"

// 防具的安全強化值、魔防與可否交易對齊 l1j-tw 的 armor.sql；這裡挑每一類的代表。
func TestArmorAlignsWithJava(t *testing.T) {
	const dir = "../../data/yaml/"
	items, err := LoadItemTable(dir+"weapon_list.yaml", dir+"armor_list.yaml", dir+"etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		id        int32
		name      string
		safe      int
		mdef      int
		tradeable bool
	}{
		{20254, "魅力項鍊", -1, 0, true},
		{20320, "泰坦皮帶", -1, 0, true},
		{20289, "深淵戒指", -1, 0, true},
		{20296, "受詛咒的綠寶石戒指", -1, -10, true},
		{21081, "冰之女王的耳環LV.0", -1, 0, true},
		{20028, "修練者皮頭盔", 4, 0, false},
		{20017, "木乃伊王的王冠", 4, 0, true},
		{20048, "混沌頭盔", 0, 0, true},
		{21105, "古代神射臂甲", 0, 0, true},
		{21067, "萬聖節南瓜盔甲", 6, 0, true},
		{20049, "巨蟻女皇的金翅膀", 4, 15, true},
		{20117, "巴風特盔甲", 4, 0, true},
		{20031, "火焰之影頭盔", 0, 0, false},
		{21103, "龍鱗臂甲", 0, 0, true},
		{20461, "魔尊的耳环", -1, 0, true}, // 同編號在 l1j-tw 是木製的夾克，不照抄
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := items.Get(tt.id)
			if got == nil {
				t.Fatalf("道具表沒有 %d", tt.id)
			}
			if got.Name != tt.name || got.SafeEnchant != tt.safe || got.MDef != tt.mdef || got.Tradeable != tt.tradeable {
				t.Errorf("%d = %s 安全值 %d 魔防 %d 可交易 %v，應為 %s %d %d %v", tt.id,
					got.Name, got.SafeEnchant, got.MDef, got.Tradeable, tt.name, tt.safe, tt.mdef, tt.tradeable)
			}
		})
	}
}

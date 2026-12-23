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

// 防具能力、等級限制與可用職業對齊 l1j-tw 的 armor.sql；預期值直接取自該檔。
func TestArmorStatsAlignWithJava(t *testing.T) {
	const dir = "../../data/yaml/"
	items, err := LoadItemTable(dir+"weapon_list.yaml", dir+"armor_list.yaml", dir+"etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		id    int32
		name  string  // l1j-tw 的名稱，有幾件和這裡不同
		stats [17]int // 防禦、力體敏智精魅、血魔、回血回魔、魔攻、命中、傷害、弓命中、弓傷害、最低等級
		class string
	}{
		{20017, "木乃伊王的王冠", [17]int{-3, 2, 1, 1, 0, 0, -2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, "王"},
		{20024, "反王頭盔", [17]int{-3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, "王"},
		{20028, "象牙塔皮頭盔", [17]int{-1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, "王騎妖法黑龍幻"},
		{20050, "巨蟻女皇的銀翅膀", [17]int{0, 0, 0, 0, 0, 1, 0, 0, 50, 0, 3, 0, 0, 0, 0, 0, 0}, "妖法黑幻"},
		{20092, "古老的皮盔甲", [17]int{-14, 0, 0, 0, 0, 0, 0, 0, 0, 4, 8, 0, 0, 0, 0, 0, 45}, "妖黑龍幻"},
		{20100, "死亡騎士盔甲", [17]int{-7, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, "騎"},
		{20107, "巫妖斗篷", [17]int{-3, 0, 0, 0, 0, 0, 0, 0, 50, 0, 15, 0, 0, 0, 0, 0, 45}, "法幻"},
		{20113, "武官護鎧", [17]int{-4, 0, 0, 0, 0, 0, 0, 50, 0, 10, 0, 0, 0, 0, 0, 0, 40}, "騎龍幻"},
		{20152, "墮落長袍", [17]int{-13, 0, 0, 0, 0, 0, 0, 0, 100, 0, 5, 0, 0, 0, 0, 0, 45}, "法"},
		{20175, "水晶手套", [17]int{-3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, "騎龍"},
		{20190, "混沌手套", [17]int{-3, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 5, 0, 45}, "王騎妖法黑龍幻"},
		{20289, "深淵戒指", [17]int{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0}, "王騎妖法黑龍幻"},
		{20411, "苦痛項鍊", [17]int{0, 0, 0, 0, 0, 0, 0, 0, 0, -5, 0, 0, 0, 0, 0, 0, 0}, "王騎妖法黑龍幻"},
		{20320, "泰坦皮帶", [17]int{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, "騎龍"},
		{21051, "泡水的頭具", [17]int{-2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 35}, "王騎妖法黑龍幻"},
		{21059, "毒蛇之牙披肩", [17]int{-4, 0, 0, 0, 0, 0, 0, 10, 0, 3, 0, 0, 0, 0, 0, 0, 0}, "王騎妖法黑龍幻"},
		{21104, "水晶臂甲", [17]int{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 0, 0, 0}, "王騎龍幻"},
		{21105, "古代神射臂甲", [17]int{0, 0, 0, 0, 0, 0, 0, 80, 0, 0, 0, 0, 0, 0, 0, 1, 0}, "王騎妖法黑龍幻"},
		{120254, "魅力項鍊", [17]int{0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, "王騎妖法黑龍幻"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := items.Get(tt.id)
			if a == nil {
				t.Fatalf("道具表沒有 %d", tt.id)
			}
			got := [17]int{a.AC, a.AddStr, a.AddCon, a.AddDex, a.AddInt, a.AddWis, a.AddCha, a.AddHP, a.AddMP, a.AddHPR, a.AddMPR, a.AddSP,
				a.HitMod, a.DmgMod, a.BowHitMod, a.BowDmgMod, a.MinLevel}
			if got != tt.stats {
				t.Errorf("%d 能力 %v，應為 %v", tt.id, got, tt.stats)
			}
			var class string
			for i, ok := range []bool{a.UseRoyal, a.UseKnight, a.UseElf, a.UseMage, a.UseDarkElf, a.UseDragonKnight, a.UseIllusionist} {
				if ok {
					class += string([]rune("王騎妖法黑龍幻")[i])
				}
			}
			if class != tt.class {
				t.Errorf("%d 可用職業 %s，應為 %s", tt.id, class, tt.class)
			}
		})
	}
}

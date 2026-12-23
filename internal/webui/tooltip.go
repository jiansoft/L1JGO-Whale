package webui

import (
	"fmt"
	"strings"
)

type tipLine struct{ Label, Value string }

// tooltip 是道具浮動說明的內容；值都來自道具範本與該件道具的狀態。
type tooltip struct {
	Name    string
	Quality string // blessed / cursed / 空字串，對應名稱顏色
	Kind    string
	Base    []tipLine // 基本屬性
	Bonus   []string  // 附加能力
	Classes string
	State   string // 祝福、損壞、次數…
	ID      int32
}

var typeNames = map[string]string{
	"dagger": "匕首", "sword": "單手劍", "tohandsword": "雙手劍", "bow": "弓", "singlebow": "單手弓",
	"spear": "矛", "singlespear": "單手矛", "blunt": "單手鈍器", "tohandblunt": "雙手鈍器", "staff": "魔杖",
	"tohandstaff": "雙手魔杖", "claw": "鋼爪", "edoryu": "雙刀", "gauntlet": "鐵手甲", "arrow": "箭",
	"sting": "飛刀", "chainsword": "鎖鏈劍", "kiringku": "奇古獸",
	"helm": "頭盔", "armor": "盔甲", "T": "內衣", "cloak": "斗篷", "glove": "手套", "boots": "靴子",
	"shield": "盾牌", "guarder": "臂甲", "ring": "戒指", "amulet": "項鍊", "belt": "腰帶",
	"earring": "耳環", "earring2": "耳環", "pants": "褲子", "badge": "徽章", "pauldron": "盾甲",
	"talisman": "護身符", "talisman2": "護身符", "talisman3": "護身符",
	"runeword_left": "符石", "runeword_middle": "符石", "runeword_right": "符石", "rune2": "符石",
	"potion": "藥水", "scroll": "卷軸", "food": "食物", "material": "材料", "spellbook": "魔法書",
	"wand": "魔杖", "gem": "寶石", "light": "照明", "totem": "圖騰", "firework": "煙火", "quest": "任務道具",
	"other": "雜貨",
}

var materialNames = map[string]string{
	"liquid": "液體", "wax": "蠟", "veggy": "植物", "flesh": "肉", "paper": "紙", "cloth": "布",
	"leather": "皮革", "wood": "木", "bone": "骨", "dragonscale": "龍鱗", "iron": "鐵", "steel": "鋼",
	"copper": "銅", "silver": "銀", "gold": "金", "platinum": "白金", "mithril": "米索莉",
	"blackmithril": "黑色米索莉", "glass": "玻璃", "gemstone": "寶石", "mineral": "礦石", "oriharukon": "奧里哈魯根",
}

func translate(m map[string]string, key string) string {
	if v, ok := m[key]; ok {
		return v
	}
	return key
}

func buildTooltip(t itemTemplate, enchant, bless int16, notes string) *tooltip {
	tip := &tooltip{Name: displayName(t, enchant), State: notes, ID: t.ItemID}
	switch bless {
	case 0:
		tip.Quality = "blessed"
	case 2:
		tip.Quality = "cursed"
	}

	kind := t.Type
	if kind == "" {
		kind = t.UseType
	}
	if t.Category == "etc" && (kind == "" || kind == "normal") {
		kind = t.ItemType
	}
	parts := []string{translate(typeNames, kind)}
	if t.Material != "" && t.Material != "none" {
		parts = append(parts, translate(materialNames, t.Material))
	}
	tip.Kind = strings.Join(parts, " · ")

	base := func(label, value string) { tip.Base = append(tip.Base, tipLine{label, value}) }
	switch t.Category {
	case "weapon":
		base("攻擊力", fmt.Sprintf("%d / %d（小／大型）", t.DmgSmall, t.DmgLarge))
	case "armor":
		ac := t.AC
		if !isAccessory(t.Type) {
			ac -= int(enchant)
		}
		if ac != 0 {
			base("防禦 AC", fmt.Sprintf("%d", ac))
		}
	}
	switch {
	case t.Category == "etc":
	case t.SafeEnchant < 0:
		base("安定值", "不可衝裝")
	default:
		base("安定值", fmt.Sprintf("+%d", t.SafeEnchant))
	}
	if t.Weight > 0 {
		// 範本的重量單位是 1/1000
		base("重量", strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.3f", float64(t.Weight)/1000), "0"), "."))
	}
	if t.MinLevel > 0 {
		base("需求等級", fmt.Sprintf("%d 以上", t.MinLevel))
	}
	if t.MaxLevel > 0 {
		base("等級上限", fmt.Sprintf("%d 以下", t.MaxLevel))
	}

	for _, s := range []struct {
		name string
		v    int
	}{
		{"命中", t.HitModifier}, {"額外傷害", t.DmgModifier},
		{"力量", t.AddStr}, {"敏捷", t.AddDex}, {"體質", t.AddCon}, {"精神", t.AddWis}, {"智力", t.AddInt}, {"魅力", t.AddCha},
		{"HP", t.AddHP}, {"MP", t.AddMP}, {"HP 回復", t.AddHPR}, {"MP 回復", t.AddMPR}, {"魔攻 SP", t.AddSP}, {"魔防 MR", t.MDef},
		{"負重上限 %", t.WeightReduction}, {"魔法傷害", t.MagicDmgMod},
		{"火抗", t.DefFire}, {"水抗", t.DefWater}, {"風抗", t.DefWind}, {"地抗", t.DefEarth},
		{"暈眩耐性", t.RegistStun}, {"石化耐性", t.RegistStone}, {"睡眠耐性", t.RegistSleep},
		{"寒冰耐性", t.RegistFreeze}, {"支撐耐性", t.RegistSustain}, {"闇黑耐性", t.RegistBlind},
	} {
		if s.v != 0 {
			tip.Bonus = append(tip.Bonus, fmt.Sprintf("%s %+d", s.name, s.v))
		}
	}
	if t.HasteItem {
		tip.Bonus = append(tip.Bonus, "加速效果")
	}

	if t.Category != "etc" {
		var use []string
		for i, ok := range []bool{t.UseRoyal, t.UseKnight, t.UseElf, t.UseMage, t.UseDarkElf, t.UseDragonKnight, t.UseIllusionist} {
			if ok {
				use = append(use, classNames[i])
			}
		}
		switch len(use) {
		case 0, len(classNames):
			tip.Classes = "全職業"
		default:
			tip.Classes = strings.Join(use, "、")
		}
	}
	return tip
}

package webui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// itemTemplate 只取畫面需要的欄位（data/yaml/{weapon,armor,etcitem}_list.yaml）。
type itemTemplate struct {
	ItemID int32  `yaml:"item_id"`
	Name   string `yaml:"name"`
	Type   string `yaml:"type"`
	InvGfx int32  `yaml:"inv_gfx"`
	AC     int    `yaml:"ac"`
	AddStr int    `yaml:"add_str"`
	AddDex int    `yaml:"add_dex"`
	AddCon int    `yaml:"add_con"`
	AddWis int    `yaml:"add_wis"`
	AddInt int    `yaml:"add_int"`
	AddCha int    `yaml:"add_cha"`
	AddHP  int    `yaml:"add_hp"`
	AddMP  int    `yaml:"add_mp"`
	AddSP  int    `yaml:"add_sp"`
	MDef   int    `yaml:"m_def"`

	Material        string `yaml:"material"`
	ItemType        string `yaml:"item_type"`
	UseType         string `yaml:"use_type"`
	Weight          int    `yaml:"weight"`
	DmgSmall        int    `yaml:"dmg_small"`
	DmgLarge        int    `yaml:"dmg_large"`
	SafeEnchant     int    `yaml:"safe_enchant"`
	HitModifier     int    `yaml:"hit_modifier"`
	DmgModifier     int    `yaml:"dmg_modifier"`
	AddHPR          int    `yaml:"add_hpr"`
	AddMPR          int    `yaml:"add_mpr"`
	DefFire         int    `yaml:"defense_fire"`
	DefWater        int    `yaml:"defense_water"`
	DefWind         int    `yaml:"defense_wind"`
	DefEarth        int    `yaml:"defense_earth"`
	RegistStun      int    `yaml:"regist_stun"`
	RegistStone     int    `yaml:"regist_stone"`
	RegistSleep     int    `yaml:"regist_sleep"`
	RegistFreeze    int    `yaml:"regist_freeze"`
	RegistSustain   int    `yaml:"regist_sustain"`
	RegistBlind     int    `yaml:"regist_blind"`
	HasteItem       bool   `yaml:"haste_item"`
	MinLevel        int    `yaml:"min_level"`
	MaxLevel        int    `yaml:"max_level"`
	UseRoyal        bool   `yaml:"use_royal"`
	UseKnight       bool   `yaml:"use_knight"`
	UseElf          bool   `yaml:"use_elf"`
	UseMage         bool   `yaml:"use_mage"`
	UseDarkElf      bool   `yaml:"use_darkelf"`
	UseDragonKnight bool   `yaml:"use_dragonknight"`
	UseIllusionist  bool   `yaml:"use_illusionist"`
	Stackable       bool   `yaml:"stackable"`
	MaxChargeCount  int16  `yaml:"max_charge_count"`
	Bless           int16  `yaml:"bless"`       // 0=祝福、1=普通、2=詛咒
	ItemDescID      int32  `yaml:"itemdesc_id"` // 道具說明文字的編號（0 = 沒有說明）
	Category        string `yaml:"-"`           // weapon / armor / etc
}

type gameData struct {
	items  map[int32]itemTemplate
	skills map[int32]string
	maps   map[int32]string
	npcs   map[int32]string
	quests map[int32]string
	exp    map[int]int64 // 等級 → 累積經驗

	itemIconByName map[string]int32 // buff 圖示遞補用

	skillCat *skillCatalog // 魔法與技能圖鑑；測試用的精簡資料可以是 nil

	cat *catalog // 怪物與掉落圖鑑；測試用的精簡資料可以是 nil
}

func readYAML(dir, file string, out any) error {
	path := filepath.Join(dir, "data", "yaml", file)
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("讀取 %s: %w", path, err)
	}
	if err := yaml.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("解析 %s: %w", path, err)
	}
	return nil
}

func loadGameData(dir string) (*gameData, error) {
	gd := &gameData{
		items:  map[int32]itemTemplate{},
		skills: map[int32]string{},
		maps:   map[int32]string{},
		npcs:   map[int32]string{},
		quests: map[int32]string{},
	}

	var itemFile struct {
		Weapons []itemTemplate `yaml:"weapons"`
		Armors  []itemTemplate `yaml:"armors"`
		Items   []itemTemplate `yaml:"items"`
	}
	for _, f := range []string{"weapon_list.yaml", "armor_list.yaml", "etcitem_list.yaml"} {
		if err := readYAML(dir, f, &itemFile); err != nil {
			return nil, err
		}
	}
	for category, list := range map[string][]itemTemplate{
		"weapon": itemFile.Weapons, "armor": itemFile.Armors, "etc": itemFile.Items,
	} {
		for _, it := range list {
			it.Category = category
			gd.items[it.ItemID] = it
		}
	}

	gd.itemIconByName = fallbackItemIcons(gd.items)

	cat, err := loadCatalog(dir)
	if err != nil {
		return nil, err
	}
	gd.cat = cat

	sc, err := loadSkillCatalog(dir, gd.items)
	if err != nil {
		return nil, err
	}
	gd.skillCat = sc

	var names struct {
		Skills []struct {
			ID   int32  `yaml:"skill_id"`
			Name string `yaml:"name"`
		} `yaml:"skills"`
		Maps []struct {
			ID   int32  `yaml:"map_id"`
			Name string `yaml:"name"`
		} `yaml:"maps"`
		Npcs []struct {
			ID   int32  `yaml:"npc_id"`
			Name string `yaml:"name"`
		} `yaml:"npcs"`
		Quests []struct {
			ID   int32  `yaml:"quest_id"`
			Name string `yaml:"name"`
		} `yaml:"quests"`
	}
	for _, f := range []string{"skill_list.yaml", "map_list.yaml", "npc_list.yaml", "quests.yaml"} {
		if err := readYAML(dir, f, &names); err != nil {
			return nil, err
		}
	}
	for _, v := range names.Skills {
		gd.skills[v.ID] = v.Name
	}
	for _, v := range names.Maps {
		gd.maps[v.ID] = v.Name
	}
	for _, v := range names.Npcs {
		gd.npcs[v.ID] = v.Name
	}
	for _, v := range names.Quests {
		gd.quests[v.ID] = v.Name
	}

	lua, err := os.ReadFile(filepath.Join(dir, "scripts", "core", "tables.lua"))
	if err != nil {
		return nil, fmt.Errorf("讀取經驗表: %w", err)
	}
	gd.exp = parseExpTable(string(lua))
	return gd, nil
}

var expEntry = regexp.MustCompile(`\[(\d+)\]\s*=\s*(\d+)`)

// parseExpTable 取出 tables.lua 的 EXP_TABLE 區塊，避免在這裡複製一份經驗表。
func parseExpTable(lua string) map[int]int64 {
	table := map[int]int64{}
	_, body, ok := strings.Cut(lua, "EXP_TABLE = {")
	if !ok {
		return table
	}
	body, _, _ = strings.Cut(body, "}")
	for _, m := range expEntry.FindAllStringSubmatch(body, -1) {
		lv, err1 := strconv.Atoi(m[1])
		exp, err2 := strconv.ParseInt(m[2], 10, 64)
		if err1 == nil && err2 == nil {
			table[lv] = exp
		}
	}
	return table
}

// expPercent 回傳目前等級內的經驗百分比；查不到經驗表時回傳 false。
func (gd *gameData) expPercent(level int, exp int64) (float64, bool) {
	cur, ok1 := gd.exp[level]
	next, ok2 := gd.exp[level+1]
	if !ok1 || !ok2 || next <= cur {
		return 0, false
	}
	p := float64(exp-cur) / float64(next-cur) * 100
	return min(max(p, 0), 100), true
}

func lookup(m map[int32]string, id int32) string {
	if name, ok := m[id]; ok && name != "" {
		return name
	}
	return fmt.Sprintf("#%d", id)
}

func (gd *gameData) item(id int32) itemTemplate {
	if it, ok := gd.items[id]; ok {
		return it
	}
	return itemTemplate{ItemID: id, Name: fmt.Sprintf("未知道具 #%d", id), Category: "etc"}
}

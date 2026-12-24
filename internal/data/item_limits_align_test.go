package data

import (
	"math"
	"testing"
)

// 不可刪除與使用時限對齊 l1j-tw；預期值直接取自該專案的 weapon.sql、armor.sql、etcitem.sql。
func TestItemLimitsAlignWithJava(t *testing.T) {
	const dir = "../../data/yaml/"
	items, err := LoadItemTable(dir+"weapon_list.yaml", dir+"armor_list.yaml", dir+"etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		id         int32
		name       string
		cantDelete bool
		maxUseTime int32
	}{
		{65, "天空之劍", true, 0},
		{133, "古代人的智慧", true, 0},
		{231, "蒼天匕首", false, 300000},
		{279, "艾爾摩奇古獸", false, 360000},
		{21135, "艾爾摩皮盔甲", false, 360000},
		{40312, "旅館鑰匙", true, 0},
		{40533, "古代鑰匙(下半部)", true, 0},
		{41121, "火焰之影的契約書", true, 0},
		{35, "象牙塔單手劍", false, 0},
		{40308, "金幣", false, 0},
	} {
		got := items.Get(tt.id)
		if got == nil || got.Name != tt.name || got.CantDelete != tt.cantDelete || got.MaxUseTime != tt.maxUseTime {
			t.Errorf("道具 %d = %+v，應為 %s 不可刪除=%v 時限=%d", tt.id, got, tt.name, tt.cantDelete, tt.maxUseTime)
		}
	}
	var locked, timed int
	for _, info := range items.items {
		if info.CantDelete {
			locked++
		}
		if info.MaxUseTime > 0 {
			timed++
		}
	}
	if locked != 104 || timed != 11 {
		t.Errorf("不可刪除 %d 件、有時限 %d 件，應為 104、11", locked, timed)
	}
}

// 地圖的瞬移與離開限制對齊 l1j-tw 的 mapids.sql。
func TestMapTeleportFlagsAlignWithJava(t *testing.T) {
	maps, err := LoadMapData("../../data/yaml/map_list.yaml", "../../map")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		id                      int16
		teleportable, escapable bool
	}{
		{4, true, true},      // 亞丁大陸
		{5, false, true},     // 開往古魯丁的船
		{72, true, true},     // 水晶洞穴
		{88, false, true},    // 奇岩競技場
		{99, false, false},   // 管理者房間
		{240, false, true},   // 肯特城地監
		{602, true, true},    // 炎魔謁見所
		{1005, false, true},  // 安塔瑞斯棲息地
		{5300, false, false}, // 釣魚池
		{666, true, false},   // 地獄：Java 可以離開，這裡刻意不行
		// 這兩張只有進入的 NPC，不准離開會把玩家困住
		{1700, false, true},
		{6301, true, true},
	} {
		mi := maps.GetInfo(tt.id)
		if mi == nil || mi.Teleportable != tt.teleportable || mi.Escapable != tt.escapable {
			t.Errorf("地圖 %d = %+v，應為可瞬移=%v 可離開=%v", tt.id, mi, tt.teleportable, tt.escapable)
		}
	}
}

// 地圖的死亡懲罰對齊 l1j-tw 的 mapids.sql。
func TestMapDeathPenaltyAlignsWithJava(t *testing.T) {
	maps, err := LoadMapData("../../data/yaml/map_list.yaml", "../../map")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		first, last int16
		want        bool
	}{
		{4, 4, true},       // 亞丁大陸
		{1005, 1010, true}, // 安塔瑞斯棲息地
		{1011, 1016, true}, // 法利昂棲息地
		{1017, 1023, true}, // 林德拜爾棲息地
		{5131, 5134, true}, // 寵物戰戰場
		{5140, 5142, true}, // 幽靈之家
		{5300, 5302, true}, // 釣魚池
		{303, 303, false},  // 夢幻之島
		{5143, 5143, false},
		{5153, 5153, false}, // 死亡競賽
	} {
		for id := tt.first; id <= tt.last; id++ {
			if mi := maps.GetInfo(id); mi == nil || mi.Penalty != tt.want {
				t.Errorf("地圖 %d = %+v，死亡懲罰應為 %v", id, mi, tt.want)
			}
		}
	}
	free := 0
	for id := range int16(math.MaxInt16) {
		if mi := maps.GetInfo(id); mi != nil && !mi.Penalty {
			free++
		}
	}
	if free != 19 {
		t.Errorf("沒有死亡懲罰的地圖 %d 張，應為 19", free)
	}
}

// 地圖對寵物、魔杖、復活、道具與技能的限制對齊 l1j-tw 的 mapids.sql。
func TestMapRulesAlignWithJava(t *testing.T) {
	maps, err := LoadMapData("../../data/yaml/map_list.yaml", "../../map")
	if err != nil {
		t.Fatal(err)
	}
	type rules struct{ take, recall, wand, resurrect, item, skill bool }
	for id, want := range map[int16]rules{
		4:    {true, true, true, true, true, true},    // 亞丁大陸
		88:   {true, false, true, false, true, true},  // 奇岩競技場
		93:   {true, false, true, false, true, true},  // 肯特競技場
		340:  {false, false, false, true, true, true}, // 古魯丁商店村
		1003: {false, false, false, true, true, true}, // 貝希摩斯（複製）
		1005: {true, true, true, true, true, true},    // 安塔瑞斯棲息地
		5131: {true, true, true, true, false, false},  // 寵物戰戰場
		5140: {true, true, true, true, false, false},  // 幽靈之家
		5300: {false, false, false, true, true, true}, // 釣魚池
		666:  {true, true, true, true, false, false},  // 地獄：Java 可用道具與技能，這裡刻意不行
	} {
		m := maps.GetInfo(id)
		if m == nil {
			t.Fatalf("沒有地圖 %d", id)
		}
		if got := (rules{m.TakePets, m.RecallPets, m.Painwand, m.Resurrection, m.UsableItem, m.UsableSkill}); got != want {
			t.Errorf("地圖 %d = %+v，應為 %+v", id, got, want)
		}
	}
}

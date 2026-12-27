package data

import (
	"slices"
	"testing"
)

const realData = "../../data/yaml/"

func loadRealItems(t *testing.T) *ItemTable {
	t.Helper()
	items, err := LoadItemTable(realData+"weapon_list.yaml", realData+"armor_list.yaml", realData+"etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestBeginnerItemsRealData(t *testing.T) {
	table, err := LoadBeginnerItemTable(realData+"beginner_items.yaml", loadRealItems(t))
	if err != nil {
		t.Fatal(err)
	}
	for class := range int16(7) {
		got := table.ForClass(class)
		hasAdena := false
		for _, it := range got {
			if it.Class != "all" && it.Class != beginnerClasses[class] {
				t.Fatalf("職業 %d 拿到 %s 的道具 %d", class, it.Class, it.ItemID)
			}
			hasAdena = hasAdena || it.ItemID == 40308
		}
		if !hasAdena {
			t.Fatalf("職業 %d 沒有初始金幣", class)
		}
		if len(got) < 2 {
			t.Fatalf("職業 %d 只有 %d 筆初始道具", class, len(got))
		}
	}
	for _, it := range table.ForClass(99) {
		if it.Class != "all" {
			t.Fatalf("未知職業只能拿到共用道具: %+v", it)
		}
	}
	var nilTable *BeginnerItemTable
	if got := nilTable.ForClass(0); got != nil {
		t.Fatal("nil table 應回傳 nil")
	}
}

func TestLoginRelocationRealData(t *testing.T) {
	table, err := LoadLoginRelocationTable(realData + "getback_restart.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if table.Count() < 200 {
		t.Fatalf("登入傳送點只有 %d 筆", table.Count())
	}
	// 說話之島往古魯丁的船（map 5）→ 說話之島
	loc, ok := table.Get(5)
	if !ok || loc != (LoginRelocation{Area: 5, X: 32631, Y: 32983, MapID: 0}) {
		t.Fatalf("map 5 傳送點=%+v ok=%v", loc, ok)
	}
	if _, ok := table.Get(4); ok {
		t.Fatal("亞丁大陸不應有登入傳送點")
	}
}

// 任務副本在離線時就結束，登入時要回到副本的離開地點，否則會留在空的副本裡。
func TestLoginRelocationCoversQuestDungeons(t *testing.T) {
	table := load(t, LoadLoginRelocationTable, "getback_restart.yaml")
	for _, def := range load(t, LoadDungeonTable, "quest_dungeons.yaml").All() {
		if def.ID == 1001 { // 只有 GM 能進的框架驗證副本
			continue
		}
		exit := def.Exit.TeleportTo
		if got, ok := table.Get(def.MapID); !ok || got.X != exit.X || got.Y != exit.Y || got.MapID != exit.MapID {
			t.Errorf("%s（地圖 %d）的登入位置=%+v，應為 %+v", def.Name, def.MapID, got, exit)
		}
	}
}

func TestTimeSpawnActive(t *testing.T) {
	spawns, err := LoadTimeSpawns(realData + "time_spawn.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(spawns) != 4 {
		t.Fatalf("夜間怪物 %d 筆，want 4", len(spawns))
	}
	s := spawns[0]
	tests := []struct {
		hour, minute int
		want         bool
	}{
		{17, 59, false},
		{18, 0, true},
		{23, 30, true},
		{0, 0, true},
		{3, 59, true},
		{4, 0, false},
		{12, 0, false},
	}
	for _, tt := range tests {
		if got := s.Active(tt.hour*60 + tt.minute); got != tt.want {
			t.Fatalf("%02d:%02d Active=%v want %v", tt.hour, tt.minute, got, tt.want)
		}
	}
	day := TimeSpawn{start: 6 * 60, end: 18 * 60}
	if !day.Active(12*60) || day.Active(20*60) {
		t.Fatal("不跨午夜的時段判斷錯誤")
	}
}

// 八座城的侍從長都要出現，城主才領得到稅金；l1j-tw 台版沒有放出狄亞得的，是另外決定的。
func TestChamberlainsSpawn(t *testing.T) {
	spawns, err := LoadSpawnList(realData + "spawn_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for npcID, mapID := range map[int32]int16{70553: 15, 70822: 4, 70784: 29, 70623: 52, 70880: 64, 70665: 66, 70721: 300, 81155: 330} {
		if !slices.ContainsFunc(spawns, func(s SpawnEntry) bool { return s.NpcID == npcID && s.MapID == mapID && s.Count == 1 }) {
			t.Errorf("侍從長 %d 沒有出現在地圖 %d", npcID, mapID)
		}
	}
}

// 補充重生點與夜間怪物的 NPC 都要有樣板，否則啟動時會被略過。
func TestSpawnSupplementNpcsExist(t *testing.T) {
	npcs, err := LoadNpcTable(realData + "npc_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spawns, err := LoadSpawnList(realData + "spawn_supplement.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(spawns) == 0 {
		t.Fatal("補充重生點是空的")
	}
	for _, s := range spawns {
		if npcs.Get(s.NpcID) == nil {
			t.Fatalf("補充重生點 npc %d 沒有樣板", s.NpcID)
		}
		if s.Count <= 0 {
			t.Fatalf("補充重生點 npc %d count=%d", s.NpcID, s.Count)
		}
	}
	timed, err := LoadTimeSpawns(realData + "time_spawn.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range timed {
		if npcs.Get(s.NpcID) == nil {
			t.Fatalf("夜間怪物 npc %d 沒有樣板", s.NpcID)
		}
	}
}

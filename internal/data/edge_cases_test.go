package data

// 資料檔缺漏、格式錯誤與查不到時的行為。

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// yamlFile 寫一個暫時的資料檔，回傳它的路徑。
func yamlFile(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestBadDataFilesAreReported(t *testing.T) {
	const broken = "{"
	bosses := func(path string) error { _, err := LoadBossSpawnTable(path, time.Now()); return err }
	spawns := func(path string) error { _, err := LoadTimeSpawns(path); return err }
	for name, tt := range map[string]struct {
		load func(path string) error
		text string
	}{
		"新手道具格式錯":   {func(path string) error { _, err := LoadBeginnerItemTable(path, &ItemTable{}); return err }, broken},
		"王的週期沒有長度":  {bosses, "cycles: {快: {period: 0s}}"},
		"王的起算日看不懂":  {bosses, "cycles: {快: {period: 1h, base_date: 昨天}}"},
		"王的週期不存在":   {bosses, "spawns: [{npc_id: 1, cycle: 沒有}]"},
		"定時出現的開始時間": {spawns, `spawns: [{npc_id: 1, start: "25:00", end: "06:00"}]`},
		"定時出現的結束時間": {spawns, `spawns: [{npc_id: 1, start: "18:00", end: "晚上"}]`},
	} {
		if tt.load(yamlFile(t, "a.yaml", tt.text)) == nil {
			t.Errorf("%s：應該回報錯誤", name)
		}
	}

	// 這幾張表可以沒有檔案，但讀不到（例如路徑是資料夾）要回報
	for name, load := range map[string]func(string) error{
		"寶箱":     func(path string) error { _, err := LoadItemBoxTable(path); return err },
		"道具升級":   func(path string) error { _, err := LoadItemUpgradeTable(path); return err },
		"道具 VIP": func(path string) error { _, err := LoadItemVIPTable(path); return err },
		"怪物群組":   func(path string) error { _, err := LoadMobGroupTable(path); return err },
		"NPC 說話": func(path string) error { _, err := LoadNpcChatTable(path); return err },
	} {
		if load(t.TempDir()) == nil {
			t.Errorf("%s：讀不到檔案應該回報錯誤", name)
		}
	}

	for _, files := range []map[string]string{
		{"traps.yaml": broken},
		{"traps.yaml": "[]"},
		{"traps.yaml": "[]", "spawnlist_trap.yaml": broken},
	} {
		dir := t.TempDir()
		for name, text := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := LoadTrapData(dir); err == nil {
			t.Errorf("陷阱資料 %v 應該回報錯誤", files)
		}
	}
}

// 沒有載入的表當成空的，不會當掉。
func TestMissingTablesAreEmpty(t *testing.T) {
	var (
		smith    *FireSmithRecipeTable
		hierarch *HierarchTable
		dungeon  *DungeonTable
		solvent  *ResolventTable
		skill    *WeaponSkillTable
		npc      *NpcTemplate
		scripts  *NpcScriptTable
	)
	if smith.Get(1) != nil || hierarch.Get(1) != nil || dungeon.Get(1) != nil || dungeon.All() != nil || skill.Get(1) != nil ||
		scripts.ForItem(1) != nil || scripts.Combines(1) != nil {
		t.Error("空的表查到了東西")
	}
	if n := smith.Count() + hierarch.Count() + dungeon.Count() + solvent.Count() + skill.Count() + int(solvent.CrystalCount(1)); n != 0 {
		t.Errorf("空的表加起來有 %d 筆", n)
	}
	if dungeon.IsDungeonMap(4) || npc.EffectiveTurnUndeadable() {
		t.Error("空的表不該有答案")
	}
}

func TestLookupsOutsideTheData(t *testing.T) {
	if bosses, err := LoadBossSpawnTable(yamlFile(t, "a.yaml", "init_spawn: true"), time.Now()); err != nil || !bosses.InitSpawn || bosses.Cycle("沒有") != nil {
		t.Errorf("沒有王的檔案也能載入：%v", err)
	}
	if id := (&CastleTable{shopCastleMap: map[int32]int32{7: 3}}).GetCastleIDByShop(7); id != 3 {
		t.Errorf("商人屬於第 %d 座城", id)
	}

	house := HouseLocation{MapID: 4, X1: 10, Y1: 10, X2: 20, Y2: 20, X3: 21, Y3: 10, X4: 30, Y4: 12}
	if !house.IsInBounds(25, 11, 4) || house.IsInBounds(25, 13, 4) {
		t.Error("不規則的房子，第二塊也算在裡面")
	}

	for name, id := range materialMap {
		if got := MaterialToID(name); got != id {
			t.Errorf("材質 %q 是 %d，應該是 %d", name, got, id)
		}
	}
	if got := MaterialToID("沒有這種材質"); got != 0 {
		t.Errorf("不認得的材質是 %d", got)
	}
	items := &ItemTable{items: map[int32]*ItemInfo{1: {ItemID: 1}, 2: {ItemID: 2, Name: "小刀"}, 3: {ItemID: 3, Name: "小刀鞘"}, 4: {ItemID: 4, Name: "大刀鞘"}}}
	ids := func(query string) (ids []int32) {
		for _, it := range items.FindByName(query) {
			ids = append(ids, it.ItemID)
		}
		return ids
	}
	if ids("") != nil || !slices.Equal(ids("小刀"), []int32{2}) || !slices.Equal(ids("鞘"), []int32{3, 4}) {
		t.Errorf("依名稱找道具：%v %v %v", ids(""), ids("小刀"), ids("鞘"))
	}
	if items.Get(RaceTicketID(1, 1)) != nil {
		t.Error("沒有彩券樣板就沒有彩券")
	}
	if _, _, ok := RaceTicketOf(RaceTicketID(1, 21)); ok {
		t.Error("沒有 21 號選手")
	}

	box := &ItemBoxTable{boxMap: map[int32][]BoxItem{1: {{GetItemID: 9}}}}
	if got := box.RollBox(1); got == nil || got.GetItemID != 9 {
		t.Errorf("沒有寫機率的一定給：%+v", got)
	}

	solvent, err := LoadResolventTable(yamlFile(t, "a.yaml", "items: [{item_id: 1, crystal_count: 5}, {item_id: 2}]"))
	if err != nil || solvent.Count() != 1 || solvent.CrystalCount(1) != 5 {
		t.Errorf("溶解表：%v、%d 筆", err, solvent.Count())
	}

	gifts, err := LoadWarGiftTable(yamlFile(t, "a.yaml", "gifts: [{castle_id: 2, items: [{item_id: 40308, count: 5}]}]"))
	if err != nil || gifts.Count() != 1 || gifts.GetByCastle(2).Items[0].Count != 5 || gifts.GetByCastle(1) != nil {
		t.Errorf("攻城禮物：%v", err)
	}

	spr, err := LoadSprTable(yamlFile(t, "a.yaml", `
spr_actions:
  - {spr_id: 1, act_id: 1, framecount: 10, framerate: 0}
  - {spr_id: 1, act_id: 4, framecount: 10, framerate: 24}
  - {spr_id: 1, act_id: 5, framecount: 20, framerate: 24}
  - {spr_id: 1, act_id: 66, framecount: 5, framerate: 24}
  - {spr_id: 2, act_id: 0, framecount: 15, framerate: 24}
  - {spr_id: 2, act_id: 1, framecount: 25, framerate: 24}
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := []int{spr.GetAttackSpeed(1, 1), spr.GetAttackSpeed(1, 5), spr.GetMoveSpeed(1, ActWalk), spr.GetMoveSpeed(1, 4), spr.GetSpecialSpeed(1, ActThink), spr.GetSpecialSpeed(1, ActAggress)}; !slices.Equal(got, []int{0, 800, 0, 400, 200, 1200}) {
		t.Errorf("動作時間：%v", got)
	}
	if move, attack := spr.GetMoveSpeed(2, ActSwordWalk), spr.GetAttackSpeed(2, ActSwordAttack); move != 600 || attack != 1000 {
		t.Errorf("沒有拿劍的動作時，用空手的時間：走路 %d、攻擊 %d", move, attack)
	}
}

// 地圖檔有註解、缺漏或多出來的欄位時照樣能用；沒有大小或沒有檔案的地圖略過。
func TestMapTilesTolerateOddFiles(t *testing.T) {
	dir := t.TempDir()
	row := ""
	for range 40 {
		row += "15,"
	}
	if err := os.WriteFile(filepath.Join(dir, "1.txt"), []byte("# 註解\n\n28,x,3,99\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2.txt"), []byte(row), 0o644); err != nil {
		t.Fatal(err)
	}
	maps, err := LoadMapData(yamlFile(t, "a.yaml", `
maps:
  - {map_id: 1, start_x: 0, end_x: 2, start_y: 0, end_y: 0}
  - {map_id: 2, start_x: 0, end_x: 39, start_y: 0, end_y: 0}
  - {map_id: 3, start_x: 5, end_x: 1}
  - {map_id: 4, start_x: 0, end_x: 2, start_y: 0, end_y: 0}
`), dir)
	if err != nil || maps.Count() != 2 {
		t.Fatalf("載入 %d 張：%v", maps.Count(), err)
	}
	if !maps.IsFishingZone(1, 0, 0) || maps.IsFishingZone(1, 1, 0) || maps.accessTile(1, 1, 0) != 0 || maps.accessTile(1, 2, 0) != 3 {
		t.Error("第一張地圖的格子讀錯了")
	}
	if !maps.HasLineOfSight(2, 0, 0, 30, 0) {
		t.Error("超過 15 步就不再檢查")
	}
}

func TestItemScripts(t *testing.T) {
	table, err := NewNpcScriptTable(NpcScriptFile{
		Items:    []NpcScript{{ItemIDs: []int32{10, 11}, Heal: true}},
		Combines: []ItemCombine{{ItemID: 12, Target: 1, Result: 2}, {ItemID: 12, Target: 3, Result: 4}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if table.ForItem(11) == nil || table.ForItem(11) != table.ForItem(10) || len(table.Combines(12)) != 2 {
		t.Error("腳本與合成要查得到")
	}
	walked := 0
	table.Walk(func(_, _ *NpcScript) { walked++ })
	if walked != 1 {
		t.Errorf("兩個道具共用的腳本走了 %d 次，應該只走一次", walked)
	}
	_, err = NewNpcScriptTable(NpcScriptFile{
		Items:    []NpcScript{{ItemIDs: []int32{10}, Heal: true}},
		Combines: []ItemCombine{{ItemID: 10, Target: 1, Result: 2}},
	})
	if err == nil {
		t.Error("同一個道具不能又有腳本又能合成")
	}

	for _, ok := range []int64{0, 1} {
		m := NpcScriptMember{cond: func(ScriptVars) int64 { return ok }}
		if m.Accepts(nil) != (ok != 0) {
			t.Errorf("條件是 %d 時判斷錯了", ok)
		}
	}
}

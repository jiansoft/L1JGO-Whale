package data

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func npcIDs(found []*NpcTemplate) (ids []int32) {
	for _, n := range found {
		ids = append(ids, n.NpcID)
	}
	return ids
}

func TestNpcFindByName(t *testing.T) {
	table := &NpcTable{templates: map[int32]*NpcTemplate{
		3: {NpcID: 3, Name: "黑 騎士"}, 1: {NpcID: 1, Name: "黑騎士"}, 2: {NpcID: 2, Name: "黑騎士隊長"}, 4: {NpcID: 4, Name: "哥布林"},
	}}
	for _, tt := range []struct {
		query string
		want  []int32
	}{
		{"黑騎士", []int32{1, 3}}, // 完全相符優先，忽略空白
		{" 黑騎 ", []int32{1, 2, 3}},
		{"隊長", []int32{2}},
		{"龍", nil},
		{"  ", nil},
	} {
		if got := npcIDs(table.FindByName(tt.query)); !slices.Equal(got, tt.want) {
			t.Errorf("找 %q 得到 %v，應為 %v", tt.query, got, tt.want)
		}
	}
}

func TestItemSetTable(t *testing.T) {
	items := loadRealItems(t)
	table, err := LoadItemSetTable(realData+"gm_item_sets.yaml", items)
	if err != nil {
		t.Fatal(err)
	}
	set := table.Get("dkset")
	if !slices.Equal(table.Names(), []string{"DKSet"}) || len(set) != 5 || set[0] != (SetItem{ItemID: 58, Count: 1, Enchant: 10}) {
		t.Fatalf("內建套裝 %v %+v", table.Names(), set)
	}
	if table.Get("沒有這套") != nil {
		t.Fatal("不存在的套裝應回傳 nil")
	}
	var none *ItemSetTable
	if none.Names() != nil || none.Get("DKSet") != nil {
		t.Fatal("nil 代表沒有任何套裝")
	}

	path := filepath.Join(t.TempDir(), "sets.yaml")
	if _, err := LoadItemSetTable(path, items); err == nil {
		t.Error("缺檔應回報錯誤")
	}
	for name, content := range map[string]string{
		"格式錯誤":  "sets: [",
		"沒有名稱":  "sets: [{items: [{item_id: 58}]}]",
		"沒有道具":  "sets: [{name: a}]",
		"名稱重複":  "sets: [{name: a, items: [{item_id: 58}]}, {name: A, items: [{item_id: 58}]}]",
		"道具不存在": "sets: [{name: a, items: [{item_id: 999999999}]}]",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadItemSetTable(path, items); err == nil {
			t.Errorf("%s應回報錯誤", name)
		}
	}
}

func TestBossSpawnEntries(t *testing.T) {
	table, err := LoadBossSpawnTable(realData+"boss_spawn.yaml", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	entries := table.SpawnEntries()
	if len(entries) == 0 || len(entries) != len(table.Spawns) {
		t.Fatalf("Boss 重生點 %d 筆，應為 %d", len(entries), len(table.Spawns))
	}
	if first, src := entries[0], table.Spawns[0]; first != (SpawnEntry{NpcID: src.NpcID, MapID: src.MapID, X: src.X, Y: src.Y, Count: src.Count}) {
		t.Fatalf("%+v 與 %+v 不一致", first, src)
	}
}

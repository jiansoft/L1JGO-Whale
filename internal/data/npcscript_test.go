package data

import (
	"os"
	"path/filepath"
	"testing"
)

func noQuest(int32) int32 { return 0 }

func TestNpcScriptAccepts(t *testing.T) {
	step := func(n int32) func(int32) int32 { return func(int32) int32 { return n } }
	tests := []struct {
		name         string
		script       NpcScript
		npc          int32
		level, class int16
		step         int32
		want         bool
	}{
		{"沒有條件", NpcScript{}, 1, 1, 0, 0, true},
		{"NPC 符合", NpcScript{NpcIDs: []int32{5, 6}}, 6, 1, 0, 0, true},
		{"NPC 不符", NpcScript{NpcIDs: []int32{5, 6}}, 7, 1, 0, 0, false},
		{"等級太低", NpcScript{LevelMin: 45}, 1, 44, 0, 0, false},
		{"等級剛好", NpcScript{LevelMin: 45, LevelMax: 51}, 1, 51, 0, 0, true},
		{"等級太高", NpcScript{LevelMin: 45, LevelMax: 51}, 1, 52, 0, 0, false},
		{"法師", NpcScript{Class: "W"}, 1, 1, 3, 0, true},
		{"妖精不是法師", NpcScript{Class: "W"}, 1, 1, 2, 0, false},
		{"多職業", NpcScript{Class: "PKD"}, 1, 1, 4, 0, true},
		{"未知職業", NpcScript{Class: "P"}, 1, 1, 9, 0, false},
		{"任務步驟符合", NpcScript{Quest: &NpcScriptQuest{ID: 3, Step: 2}}, 1, 1, 0, 2, true},
		{"任務步驟不符", NpcScript{Quest: &NpcScriptQuest{ID: 3, Step: 2}}, 1, 1, 0, 3, false},
		{"任務未開始", NpcScript{Quest: &NpcScriptQuest{ID: 3, Step: QuestStepInProgress}}, 1, 1, 0, 0, false},
		{"任務已開始", NpcScript{Quest: &NpcScriptQuest{ID: 3, Step: QuestStepInProgress}}, 1, 1, 0, 1, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.script.Accepts(tt.npc, tt.level, tt.class, step(tt.step)); got != tt.want {
				t.Fatalf("Accepts = %v，預期 %v", got, tt.want)
			}
		})
	}
}

func TestNpcScriptTableFindsFirstMatch(t *testing.T) {
	table, err := NewNpcScriptTable([]NpcScript{
		{Name: "a", NpcIDs: []int32{1}, LevelMin: 1},
		{Name: "a", NpcIDs: []int32{1}, LevelMin: 2},
		{Name: "a", NpcIDs: []int32{2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := table.Find("a", 1, 10, 0, noQuest); s == nil || s.LevelMin != 1 {
		t.Fatalf("應取第一筆: %+v", s)
	}
	if table.Find("a", 3, 10, 0, noQuest) != nil || table.Find("A", 1, 10, 0, noQuest) != nil {
		t.Fatal("NPC 或大小寫不同不可符合")
	}
	var none *NpcScriptTable
	if none.Find("a", 1, 1, 0, noQuest) != nil || none.Count() != 0 || table.Count() != 3 {
		t.Fatal("nil 表應視為空表")
	}
}

func TestNpcScriptTableRejectsBadData(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for name, path := range map[string]string{
		"檔案不存在": filepath.Join(dir, "none.yaml"),
		"格式錯誤":  write("bad.yaml", "scripts: {"),
		"沒有名稱":  write("noname.yaml", "scripts: [{class: P}]"),
		"職業代號":  write("class.yaml", "scripts: [{name: a, class: X}]"),
	} {
		if _, err := LoadNpcScriptTable(path); err == nil {
			t.Errorf("%s：應回傳錯誤", name)
		}
	}
}

// TestNpcScriptRealData 確認正式資料用到的道具、NPC 都存在，傳送目的地有效。
func TestNpcScriptRealData(t *testing.T) {
	table, err := LoadNpcScriptTable(realData + "npc_scripts.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if table.Count() < 650 {
		t.Fatalf("只有 %d 個腳本", table.Count())
	}
	items := loadRealItems(t)
	npcs, err := LoadNpcTable(realData + "npc_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	nodes := 0
	table.Walk(func(root, n *NpcScript) {
		nodes++
		for _, id := range n.NpcIDs {
			if npcs.Get(id) == nil {
				t.Errorf("%q：NPC %d 不存在", root.Name, id)
			}
		}
		if n.Teleport != nil && (n.Teleport.X <= 0 || n.Teleport.Y <= 0 || n.Teleport.MapID < 0) {
			t.Errorf("%q：傳送目的地無效 %+v", root.Name, *n.Teleport)
		}
		if n.Make == nil {
			return
		}
		if len(n.Make.Materials) == 0 {
			t.Errorf("%q：製作沒有材料", root.Name)
		}
		for _, m := range n.Make.Materials {
			if items.Get(m.ItemID) == nil || m.Amount <= 0 {
				t.Errorf("%q：材料無效 %+v", root.Name, m)
			}
		}
		for _, it := range n.Make.Items {
			if items.Get(it.ItemID) == nil || it.Amount < 0 {
				t.Errorf("%q：成品無效 %+v", root.Name, it)
			}
		}
	})
	if nodes < 1500 {
		t.Fatalf("只走訪到 %d 個節點", nodes)
	}
}

// TestGatedTeleportsAreNotFree 需要材料或等級的傳送不可同時列在一般傳送表，否則條件形同虛設。
func TestGatedTeleportsAreNotFree(t *testing.T) {
	scripts, err := LoadNpcScriptTable(realData + "npc_scripts.yaml")
	if err != nil {
		t.Fatal(err)
	}
	teleports, err := LoadTeleportTable(realData + "teleport_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	scripts.Walk(func(root, n *NpcScript) {
		if n.Teleport == nil {
			return
		}
		seen++
		for _, id := range root.NpcIDs {
			if teleports.Get(id, root.Name) != nil {
				t.Errorf("NPC %d 的 %q 不需條件就能傳送", id, root.Name)
			}
		}
	})
	if seen < 18 {
		t.Fatalf("只檢查到 %d 個傳送", seen)
	}
}

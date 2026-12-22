package data

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fakeVars 是測試用的玩家狀態；帶編號的變數鍵值寫成 item(5)。
type fakeVars map[string]int64

func (v fakeVars) ScriptValue(name string, arg int32) int64 {
	if scriptVarNames[name] {
		name = fmt.Sprintf("%s(%d)", name, arg)
	}
	return v[name]
}

func TestScriptCond(t *testing.T) {
	vars := fakeVars{"level": 45, "elf": 1, "karma": -500, "item(5)": 3, "quest(2)": 255}
	tests := []struct {
		src  string
		want bool
	}{
		{"level", true},
		{"knight", false},
		{"!knight", true},
		{"level == 45", true},
		{"level != 45", false},
		{"level >= 45 && level <= 45", true},
		{"level > 45 || level < 45", false},
		{"karma <= -500", true},
		{"item(5) >= 3 && quest(2) == 255", true},
		{"!(item(5) >= 3) || elf", true},
		{"knight || elf && level<10", false}, // && 優先於 ||
		{"(knight || elf) && level>10", true},
		{"!item(6)", true},
	}
	for _, tt := range tests {
		t.Run(tt.src, func(t *testing.T) {
			cond, err := compileScriptCond(tt.src)
			if err != nil {
				t.Fatal(err)
			}
			if got := cond(vars) != 0; got != tt.want {
				t.Fatalf("結果 %v，預期 %v", got, tt.want)
			}
		})
	}
	for _, src := range []string{"", "level >=", "levle > 3", "item", "item(", "item(5", "item(x)", "(level", "level level",
		"!", "-x", "&& level", "level = 3", "level ||", "99999999999"} {
		if _, err := compileScriptCond(src); err == nil {
			t.Errorf("%q 應回報錯誤", src)
		}
	}
}

func TestNpcScriptAccepts(t *testing.T) {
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
		{"在地圖上", NpcScript{Area: &NpcScriptArea{MapID: 4}}, 1, 1, 0, 0, true},
		{"別張地圖", NpcScript{Area: &NpcScriptArea{MapID: 5}}, 1, 1, 0, 0, false},
		{"在範圍邊緣", NpcScript{Area: &NpcScriptArea{MapID: 4, X1: 10, Y1: 20, X2: 12, Y2: 20}}, 1, 1, 0, 0, true},
		{"範圍外", NpcScript{Area: &NpcScriptArea{MapID: 4, X1: 10, Y1: 21, X2: 12, Y2: 22}}, 1, 1, 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vars := fakeVars{"level": int64(tt.level), "quest(3)": int64(tt.step), "map": 4, "x": 10, "y": 20}
			if classes := []string{"royal", "knight", "elf", "wizard", "darkelf"}; int(tt.class) < len(classes) {
				vars[classes[tt.class]] = 1
			}
			if got := tt.script.Accepts(tt.npc, vars); got != tt.want {
				t.Fatalf("Accepts = %v，預期 %v", got, tt.want)
			}
		})
	}
}

func TestNpcScriptTableFindsFirstMatch(t *testing.T) {
	vars := fakeVars{"level": 10}
	table, err := NewNpcScriptTable(NpcScriptFile{
		Scripts: []NpcScript{
			{Name: "a", NpcIDs: []int32{1}, LevelMin: 1},
			{Name: "a", NpcIDs: []int32{1}, LevelMin: 2},
			{Name: "a", NpcIDs: []int32{2}},
			{NpcIDs: []int32{8, 9}, Do: []NpcScript{{Name: "b"}}},
		},
		Talks: []NpcScript{{NpcIDs: []int32{8}, When: "level > 5", Html: &NpcScriptHtml{ID: "x"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := table.Find("a", 1, vars); s == nil || s.LevelMin != 1 {
		t.Fatalf("應取第一筆: %+v", s)
	}
	if table.Find("a", 3, vars) != nil || table.Find("A", 1, vars) != nil {
		t.Fatal("NPC 或大小寫不同不可符合")
	}
	if s := table.ForNpc(9); s == nil || s.Acts() || !s.Do[0].Acts() || table.ForNpc(1) != nil {
		t.Fatalf("以 NPC 為單位的腳本: %+v", s)
	}
	if s := table.Talk(8); s == nil || !s.Accepts(8, vars) || s.Accepts(8, fakeVars{}) || table.Talk(9) != nil {
		t.Fatalf("對話腳本: %+v", s)
	}
	var none *NpcScriptTable
	if none.ForItem(1) != nil || none.Combines(1) != nil {
		t.Fatal("nil 表沒有道具腳本")
	}
	if none.Escort(1) != nil || table.Escort(1) != nil || none.Find("a", 1, vars) != nil || none.ForNpc(9) != nil || none.Talk(8) != nil || none.Count() != 0 || table.Count() != 5 {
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
		"檔案不存在":    filepath.Join(dir, "none.yaml"),
		"格式錯誤":     write("bad.yaml", "scripts: {"),
		"沒有名稱":     write("noname.yaml", "scripts: [{class: P}]"),
		"職業代號":     write("class.yaml", "scripts: [{name: a, class: X}]"),
		"條件錯誤":     write("when.yaml", "scripts: [{name: a, first: [{when: levle > 1}]}]"),
		"欄位打錯":     write("field.yaml", "scripts: [{name: a, gvie: []}]"),
		"NPC 重複":   write("dup.yaml", "scripts: [{npc_ids: [1]}, {npc_ids: [1]}]"),
		"對話沒有 NPC": write("talk.yaml", "talks: [{html: {id: a}}]"),
		"對話條件錯誤":   write("talkwhen.yaml", "talks: [{npc_ids: [1], when: '('}]"),
		"隊友條件錯誤":   write("party.yaml", "scripts: [{name: a, party: [{when: levle}]}]"),
		"道具沒有編號":   write("item.yaml", "items: [{use_up: true}]"),
		"道具條件錯誤":   write("itemwhen.yaml", "items: [{item_ids: [1], when: levle}]"),
		"道具重複":     write("itemdup.yaml", "items: [{item_ids: [1, 1]}]"),
		"道具腳本與合成":  write("both.yaml", "items: [{item_ids: [1]}]\ncombines: [{item: 1, target: 2, result: 3}]"),
		"護送條件錯誤":   write("escort.yaml", "escorts: [{npc_id: 1, arrive: {when: levle}}]"),
	} {
		if _, err := LoadNpcScriptTable(path); err == nil {
			t.Errorf("%s：應回傳錯誤", name)
		}
	}
}

// TestNpcScriptRealData 確認正式資料用到的道具、NPC 都存在，傳送目的地有效。
func TestNpcScriptRealData(t *testing.T) {
	table, err := LoadNpcScriptTable(realData+"npc_scripts.yaml", realData+"npc_quest_scripts.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if table.Count() < 800 {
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
		for _, it := range slices.Concat(n.Take, n.Give, n.Refill, n.Sell) {
			if items.Get(it.ItemID) == nil || it.Amount <= 0 {
				t.Errorf("%q %v：道具無效 %+v", root.Name, root.NpcIDs, it)
			}
		}
		for _, id := range n.Discard {
			if items.Get(id) == nil {
				t.Errorf("%v：要清掉的道具 %d 不存在", root.NpcIDs, id)
			}
		}
		for _, m := range regexp.MustCompile(`(?:item|equipped)\((\d+)\)`).FindAllStringSubmatch(n.When, -1) {
			if id, _ := strconv.Atoi(m[1]); items.Get(int32(id)) == nil {
				t.Errorf("%v：條件 %q 的道具不存在", root.NpcIDs, n.When)
			}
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

// TestQuestRewardsAreGuarded 免費給道具的動作一定要有持有數或任務步驟的條件，否則可以無限領取。
func TestQuestRewardsAreGuarded(t *testing.T) {
	table, err := LoadNpcScriptTable(realData + "npc_quest_scripts.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var check func(root, n *NpcScript, guarded bool)
	check = func(root, n *NpcScript, guarded bool) {
		guarded = guarded || len(n.Take) > 0 || n.Karma != 0 || strings.Contains(n.When, "item(") || strings.Contains(n.When, "quest(") || n.Quest != nil
		if len(n.Give) > 0 && !guarded {
			t.Errorf("NPC %v：%+v 沒有領取條件", root.NpcIDs, n.Give)
		}
		for _, list := range n.children() {
			prior := guarded // first 的後段在前段條件都不成立時才執行，前段的條件也算
			for i := range list {
				check(root, &list[i], prior)
				prior = prior || strings.Contains(list[i].When, "item(") || strings.Contains(list[i].When, "quest(")
			}
		}
	}
	seen := 0
	for _, index := range []map[int32]*NpcScript{table.byNpc, table.talks} {
		for _, s := range index {
			seen++
			check(s, s, false)
		}
	}
	for _, list := range table.byName {
		for _, s := range list {
			seen++
			check(s, s, false)
		}
	}
	if seen < 150 {
		t.Fatalf("只檢查到 %d 個腳本", seen)
	}
}

// TestGatedTeleportsAreNotFree 需要材料或等級的傳送不可同時列在一般傳送表，否則條件形同虛設。
func TestGatedTeleportsAreNotFree(t *testing.T) {
	scripts, err := LoadNpcScriptTable(realData+"npc_scripts.yaml", realData+"npc_quest_scripts.yaml")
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

package system

// 任務動作：條件不足時不得收付任何東西，符合時照表收付。
// 正式的 quests.yaml 沒有定義動作，這裡用測試專用的任務表。

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

const questFlowYAML = `
quests:
  - {quest_id: 1, name: 測試, enabled: true}
  - {quest_id: 2, name: 停用, enabled: false}
dialogs:
  - npc_id: 100
    quest_id: 1
    actions:
      - cmd: go
        requires_step: 1
        min_level: 10
        class_mask: 2
        require_items: [{item_id: 40010, count: 2}]
        consume_items: [{item_id: 40010, count: 2}]
        give_items: [{item_id: 35, count: 1}]
        give_exp: 100
        give_gold: 50
        set_step: 2
        success_html: ok
        fail_html: no
        teleport_to: {x: 33100, y: 33100, map_id: 4}
      - cmd: plain
        min_level: 10
        class_mask: 2
  - npc_id: 200
    quest_id: 2
    actions:
      - cmd: go
        give_gold: 999
`

func TestQuestActionConditions(t *testing.T) {
	w := newFullWorld(t)
	path := filepath.Join(t.TempDir(), "quests.yaml")
	if err := os.WriteFile(path, []byte(questFlowYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	table, err := data.LoadQuestTable(path)
	if err != nil {
		t.Fatal(err)
	}
	w.deps.QuestData = table
	p := w.player(t, 1, "甲")
	p.Str, p.Con = 30, 30
	startX := p.X

	run := func(npcID int32, cmd string) bool {
		ok := w.deps.Quest.ExecuteQuestAction(p.Session, p, 1, npcID, cmd)
		w.drain()
		return ok
	}
	gold := func() int32 { return total(p, world.AdenaItemID) }

	if run(100, "不存在") || run(999, "go") {
		t.Fatal("未定義的動作不應處理")
	}
	if !run(200, "go") || gold() != 0 {
		t.Fatal("停用的任務不發獎勵")
	}

	give(t, w.deps, p, 40010, 3)
	steps := []struct {
		name  string
		setup func()
	}{
		{"步驟不符", func() { p.SetQuestStep(1, 0); p.Level, p.ClassType = 20, 1 }},
		{"等級不足", func() { p.SetQuestStep(1, 1); p.Level = 5 }},
		{"職業不符", func() { p.Level, p.ClassType = 20, 3 }},
		{"道具不足", func() { p.ClassType = 1; p.Inv.FindByItemID(40010).Count = 1 }},
	}
	for _, step := range steps {
		step.setup()
		if !run(100, "go") || gold() != 0 || total(p, 35) != 0 || p.X != startX {
			t.Fatalf("%s：不應發獎勵", step.name)
		}
	}
	p.Level = 5
	run(100, "plain") // 沒有 fail_html 時走預設對話
	p.Level, p.ClassType = 20, 3
	run(100, "plain")

	p.ClassType = 1
	p.Inv.FindByItemID(40010).Count = 3
	if !run(100, "go") {
		t.Fatal("應處理")
	}
	if total(p, 40010) != 1 || total(p, 35) != 1 || gold() != 50 || p.QuestStep(1) != 2 || p.X != 33100 {
		t.Fatalf("藥水 %d 劍 %d 金 %d 步驟 %d X %d", total(p, 40010), total(p, 35), gold(), p.QuestStep(1), p.X)
	}
	if !run(100, "go") || gold() != 50 {
		t.Fatal("步驟已推進，不可重複領取")
	}
}

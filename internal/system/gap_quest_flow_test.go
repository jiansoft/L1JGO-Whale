package system

// 任務動作遇到資料庫故障、背包已滿與消耗整堆道具時的結果。

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

func TestQuestActionSurvivesDatabaseFailureAndFullBag(t *testing.T) {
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
	w.deps.QuestRepo = persist.NewQuestRepo(closedDB(t))
	p := w.player(t, 1, "甲")
	p.Level, p.ClassType = 20, 1
	p.SetQuestStep(1, 1)

	// 背包塞滿不可堆疊的道具，只留下任務要的藥水
	potion := give(t, w.deps, p, 40010, 2)
	for id := int32(100); !p.Inv.IsFull() && id < 90000; id++ {
		if info := w.deps.Items.Get(id); info != nil && !info.Stackable && id != 35 {
			p.Inv.AddItem(id, 1, info.Name, info.InvGfx, info.Weight, false, 1)
		}
	}
	if !w.deps.Quest.ExecuteQuestAction(p.Session, p, 1, 100, "go") {
		t.Fatal("應處理")
	}
	w.drain()
	if p.Inv.FindByObjectID(potion.ObjectID) != nil {
		t.Fatal("藥水應整堆消耗")
	}
	if p.QuestStep(1) != 2 {
		t.Fatal("資料庫寫入失敗仍應推進記憶體中的進度（下次存檔會補寫）")
	}
	if total(p, 35) != 0 {
		t.Fatal("背包已滿時不可憑空給道具")
	}
	checkInventory(t, "任務", p)
	_ = world.AdenaItemID
}

package system

import (
	"maps"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

func countOf(p *world.PlayerInfo, itemID int32) (n int32) {
	for _, it := range p.Inv.Items {
		if it.ItemID == itemID {
			n += it.Count
		}
	}
	return n
}

// useScripts 換成測試自己的腳本。
func (w *fullWorld) useScripts(t *testing.T, scripts ...data.NpcScript) {
	t.Helper()
	table, err := data.NewNpcScriptTable(data.NpcScriptFile{Scripts: scripts})
	if err != nil {
		t.Fatal(err)
	}
	w.deps.NpcScripts = table
}

// TestEveryNpcScriptRuns 讓每個正式腳本在條件符合、材料足夠時執行一次，並核對製作的收支。
func TestEveryNpcScriptRuns(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	made := 0
	w.deps.NpcScripts.Walk(func(root, n *data.NpcScript) {
		if n.Make == nil {
			return
		}
		resetPlayer(p, 0)
		p.Level, p.Str, p.Con = 60, 60, 60
		for _, node := range []*data.NpcScript{root, n} {
			p.Level = max(p.Level, node.LevelMin)
			if node.LevelMax > 0 {
				p.Level = min(p.Level, node.LevelMax)
			}
			if node.Class != "" {
				p.ClassType = int16(slices.Index([]byte("PKEWDRI"), node.Class[0]))
			}
			if q := node.Quest; q != nil {
				p.SetQuestStep(q.ID, max(q.Step, 1))
				if q.Step == 0 {
					p.SetQuestStep(q.ID, 0)
				}
			}
		}
		want := map[int32]int32{}
		for _, m := range n.Make.Materials {
			give(t, w.deps, p, m.ItemID, m.Amount).EnchantLvl = m.Enchant
			want[m.ItemID] += 0
		}
		for _, it := range p.Inv.Items { // 材料太重的配方只測收支，不測負重
			it.Weight = 0
		}
		p.X, p.Y, p.MapID = sweepX, sweepY, sweepMap
		npc := &world.NpcInfo{ID: 900001, NpcID: 1, Name: "製作者", X: sweepX, Y: sweepY, MapID: sweepMap}
		if len(root.NpcIDs) > 0 {
			npc.NpcID = root.NpcIDs[0]
		}
		run := &scriptRun{s: w.deps.NpcScript.(*NpcScriptSystem), sess: p.Session, player: p, npc: npc, action: root.Name}
		if html := run.make(n.Make, 1); html == nil {
			t.Errorf("%q：製作後要更新或關閉對話視窗", root.Name)
		}
		for _, it := range n.Make.Items {
			want[it.ItemID] += it.Amount
		}
		w.drain()
		got := map[int32]int32{}
		for id := range want {
			got[id] = countOf(p, id)
		}
		if !maps.Equal(got, want) {
			t.Errorf("%q：道具收支 %v，預期 %v", root.Name, got, want)
		}
		made++
	})
	if made < 600 {
		t.Fatalf("只跑到 %d 個製作", made)
	}
}

func TestNpcScriptMakeRefusals(t *testing.T) {
	const herb, sword = 40405, 4 // 皮革、單手武器
	tests := []struct {
		name  string
		setup func(w *fullWorld, p *world.PlayerInfo)
		items []data.NpcScriptItem
	}{
		{"材料不足", func(w *fullWorld, p *world.PlayerInfo) { give(t, w.deps, p, herb, 1) }, []data.NpcScriptItem{{ItemID: sword, Amount: 1}}},
		{"材料正在裝備", func(w *fullWorld, p *world.PlayerInfo) { give(t, w.deps, p, herb, 2).Equipped = true }, []data.NpcScriptItem{{ItemID: sword, Amount: 1}}},
		{"背包已滿", func(w *fullWorld, p *world.PlayerInfo) {
			give(t, w.deps, p, herb, 2)
			for p.Inv.Size() < world.MaxInventorySize {
				give(t, w.deps, p, sword, 1).Weight = 0
			}
		}, []data.NpcScriptItem{{ItemID: 5, Amount: 1}}},
		{"負重超過", func(w *fullWorld, p *world.PlayerInfo) { give(t, w.deps, p, herb, 2) }, []data.NpcScriptItem{{ItemID: sword, Amount: 170}}},
		{"超過堆疊上限", func(w *fullWorld, p *world.PlayerInfo) {
			give(t, w.deps, p, herb, 2)
			give(t, w.deps, p, world.AdenaItemID, world.MaxStackCount)
		}, []data.NpcScriptItem{{ItemID: world.AdenaItemID, Amount: 1}}},
		{"成品不存在", func(w *fullWorld, p *world.PlayerInfo) { give(t, w.deps, p, herb, 2) }, []data.NpcScriptItem{{ItemID: 99999999, Amount: 1}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newFullWorld(t)
			p := w.player(t, 1, "甲")
			p.Str, p.Con = 1, 1
			w.useScripts(t, data.NpcScript{Name: "make", Make: &data.NpcScriptMake{
				Items: tt.items, Materials: []data.NpcScriptItem{{ItemID: herb, Amount: 2}},
				Succeed: []data.NpcScript{{SetQuest: &data.NpcScriptQuest{ID: 1, Step: 1}}},
				Fail:    []data.NpcScript{{SetQuest: &data.NpcScriptQuest{ID: 1, Step: 9}}},
			}})
			tt.setup(w, p)
			before, size := countOf(p, herb), p.Inv.Size()
			npc := w.npc(t, 70009, p.X, p.Y+1)
			if !w.deps.NpcScript.RunNpcScript(p.Session, p, npc, "make", 0) {
				t.Fatal("腳本應該執行")
			}
			if countOf(p, herb) != before || p.Inv.Size() != size {
				t.Fatal("失敗時不可動到背包")
			}
			if p.QuestStep(1) != 9 {
				t.Fatalf("應執行失敗分支，步驟=%d", p.QuestStep(1))
			}
		})
	}
}

func TestNpcScriptAmountDialog(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	npc := w.npc(t, 70009, p.X, p.Y+1)
	w.useScripts(t, data.NpcScript{Name: "make", Do: []data.NpcScript{
		{Make: &data.NpcScriptMake{
			AmountInputable: true,
			Items:           []data.NpcScriptItem{{ItemID: world.AdenaItemID, Amount: 2}},
			Materials:       []data.NpcScriptItem{{ItemID: 40405, Amount: 1}},
		}},
		{SetQuest: &data.NpcScriptQuest{ID: 1, Step: 3}},
	}})
	give(t, w.deps, p, 40405, 5)
	run := func(amount int32) { w.deps.NpcScript.RunNpcScript(p.Session, p, npc, "make", amount) }

	run(0)
	if p.PendingCraftAction != "make" || countOf(p, world.AdenaItemID) != 0 {
		t.Fatal("材料夠做多份時應先詢問數量")
	}
	p.Quests = nil
	run(3)
	if countOf(p, world.AdenaItemID) != 6 || countOf(p, 40405) != 2 {
		t.Fatalf("金幣=%d 皮革=%d", countOf(p, world.AdenaItemID), countOf(p, 40405))
	}
	if p.QuestStep(1) != 0 {
		t.Fatal("輸入數量後不可重複執行其他動作")
	}
	run(1 << 30) // 材料只剩 2 個
	if countOf(p, world.AdenaItemID) != 6 || countOf(p, 40405) != 2 {
		t.Fatal("超量製作必須拒絕")
	}
	w.drain()
}

func TestNpcScriptTeleportAndPrice(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	npc := w.npc(t, 70009, p.X, p.Y+1)
	w.useScripts(t, data.NpcScript{Name: "go", NpcIDs: []int32{70009}, LevelMin: 45, Do: []data.NpcScript{
		{Teleport: &data.NpcScriptTeleport{X: sweepX + 50, Y: sweepY, MapID: sweepMap, Heading: 5, Price: 100}},
	}})
	run := func() bool { return w.deps.NpcScript.RunNpcScript(p.Session, p, npc, "go", 0) }

	run()
	if p.X == sweepX+50 {
		t.Fatal("金幣不足不可傳送")
	}
	give(t, w.deps, p, world.AdenaItemID, 150)
	run()
	if p.X != sweepX+50 || countOf(p, world.AdenaItemID) != 50 {
		t.Fatalf("X=%d 金幣=%d", p.X, countOf(p, world.AdenaItemID))
	}
	p.Level = 44
	if run() {
		t.Fatal("等級不足時不應執行")
	}
	w.drain()
}

func TestQuestStepsOnlyMoveForward(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for _, tt := range []struct{ set, want int32 }{{2, 2}, {1, 2}, {questDone, questDone}, {1, questDone}} {
		setQuestStep(w.deps, p, 3, tt.set)
		if got := p.QuestStep(3); got != tt.want {
			t.Fatalf("設為 %d 後步驟=%d，預期 %d", tt.set, got, tt.want)
		}
	}
}

func TestConsumeTakesCheapestItemsFirst(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	const sword = 4
	best := give(t, w.deps, p, sword, 1)
	best.EnchantLvl = 9
	sealed := give(t, w.deps, p, sword, 1)
	sealed.Bless = 129
	give(t, w.deps, p, sword, 1).EnchantLvl = 1
	give(t, w.deps, p, sword, 1).Equipped = true

	consumeUnequipped(p.Session, p, sword, 1)
	if countOf(p, sword) != 3 || p.Inv.FindByObjectID(best.ObjectID) == nil {
		t.Fatal("應先扣強化值最低的")
	}
	consumeUnequipped(p.Session, p, sword, 1)
	if p.Inv.FindByObjectID(best.ObjectID) != nil || p.Inv.FindByObjectID(sealed.ObjectID) == nil {
		t.Fatal("封印的要留到最後")
	}
	consumeUnequipped(p.Session, p, sword, 5) // 裝備中的那把不能扣
	if countOf(p, sword) != 1 {
		t.Fatalf("剩 %d 把", countOf(p, sword))
	}
	if itemName(w.deps, 99999999) != "item#99999999" {
		t.Fatal("未知道具名稱")
	}
	w.drain()
}

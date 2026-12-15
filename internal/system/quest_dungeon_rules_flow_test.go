package system

// 副本進場條件、道具消耗與回收、各類回合觸發。

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

const rulesDungeonYAML = `
dungeons:
  - id: 1
    name: "規則副本"
    map_id: 4
    time_limit: 60
    out_stop: false
    entry:
      min_level: 10
      max_level: 60
      class_mask: 2
      reject_message: 79
      required_items:
        - { item_id: 40010, count: 2, consume: true }
        - { item_id: 40005, count: 1 }
      teleport_to: { x: 33442, y: 32797, heading: 0 }
    exit:
      teleport_to: { x: 33440, y: 32797, map_id: 4, heading: 0 }
      cleanup_items: [40308, 35]
    rounds:
      - id: -1
        spawns:
          - { npc_id: 45005, count: 1, fixed: [33445, 32797] }
      - id: 1
        trigger: on_timer
        timer: 2
        spawns:
          - { npc_id: 45005, count: 1, fixed: [33446, 32797] }
      - id: 2
        trigger: on_round_clear
        spawns:
          - { npc_id: 45005, count: 1, fixed: [33447, 32797] }
    scenes:
      - trigger: on_timer
        timer: 1
        anchor_npc: 45005
        lines:
          - { speaker: npc, text: "到時", delay_ms: 0 }
          - { speaker: player, text: "是", delay_ms: 200 }
`

func TestDungeonEntryRulesAndRounds(t *testing.T) {
	w := newFullWorld(t)
	path := filepath.Join(t.TempDir(), "quest_dungeons.yaml")
	if err := os.WriteFile(path, []byte(rulesDungeonYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	table, err := data.LoadDungeonTable(path)
	if err != nil {
		t.Fatal(err)
	}
	s := NewQuestWorldSystem(w.deps.World, table, w.deps)
	w.deps.QuestWorld = s
	p := w.player(t, 1, "甲")

	p.Level, p.ClassType = 50, 1
	materials := func() {
		p.Inv = world.NewInventory()
		give(t, w.deps, p, 40010, 3)
		give(t, w.deps, p, 40005, 1)
	}
	for name, spoil := range map[string]func(){
		"等級太低": func() { p.Level = 5 },
		"等級太高": func() { p.Level = 70 },
		"職業不符": func() { p.ClassType = 3 },
		"缺道具":  func() { p.Inv = world.NewInventory() },
		"數量不足": func() { p.Inv.FindByItemID(40010).Count = 1 },
	} {
		p.Level, p.ClassType = 50, 1
		materials()
		spoil()
		before := total(p, 40010)
		if s.Enter(p, 1) != nil || p.ShowID != 0 {
			t.Fatalf("%s 不應進場", name)
		}
		if total(p, 40010) != before {
			t.Fatalf("%s：拒絕進場卻扣了道具", name)
		}
	}
	if s.Enter(p, 999) != nil || s.Enter(nil, 1) != nil || s.Join(nil, 1) != nil || s.Join(p, 999999) != nil {
		t.Fatal("不存在的副本或實例不可進入")
	}

	p.Level, p.ClassType = 50, 1
	materials()
	first := s.Enter(p, 1)
	if first == nil || total(p, 40010) != 1 || total(p, 40005) != 1 || p.ShowID != first.ID {
		t.Fatalf("進場失敗或消耗錯誤：藥水=%d", total(p, 40010))
	}
	// 重新進場：舊實例清掉，再扣一次材料（剛好扣完整疊）
	p.Inv.FindByItemID(40010).Count = 2
	inst := s.Enter(p, 1)
	if inst == nil || s.Count() != 1 || total(p, 40010) != 0 {
		t.Fatalf("重入：實例=%d 藥水=%d", s.Count(), total(p, 40010))
	}

	mate := w.player(t, 2, "乙")
	if s.Join(mate, inst.ID) != inst || mate.ShowID != inst.ID || s.Join(mate, inst.ID) != inst {
		t.Fatal("隊友應可加入同一實例")
	}

	for range 40 {
		s.Update(200 * time.Millisecond)
		w.drain()
	}
	if inst.NpcCount() != 2 {
		t.Fatalf("計時回合應出怪：%d 隻", inst.NpcCount())
	}
	for _, id := range append([]int32{}, inst.Npcs()...) {
		s.OnNpcDeath(w.deps.World.GetNpc(id))
	}
	if inst.NpcCount() != 1 {
		t.Fatalf("全清後應出下一回合：%d 隻", inst.NpcCount())
	}

	sword := give(t, w.deps, p, 35, 1)
	w.deps.Equip.EquipWeapon(p.Session, p, sword, w.deps.Items.Get(35))
	give(t, w.deps, p, world.AdenaItemID, 500)
	for range 400 {
		s.Update(200 * time.Millisecond)
		w.drain()
	}
	if s.Count() != 0 || p.ShowID != 0 || mate.ShowID != 0 {
		t.Fatalf("時限到應結束：實例=%d", s.Count())
	}
	if total(p, 35) != 0 || total(p, world.AdenaItemID) != 0 || p.Equip.Weapon() != nil {
		t.Fatal("副本專屬道具應回收，包含裝備中的")
	}
	if p.X == 33442 {
		t.Fatal("應傳送到出口")
	}
	s.OnNpcDeath(nil)
	s.OnNpcDeath(&world.NpcInfo{ShowID: 999999})
}

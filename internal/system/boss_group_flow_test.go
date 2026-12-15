package system

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
)

// Boss 帶隨從：Boss 出現時隨從一起出現並編成同一群；下一輪清場時隨從一起清掉。
func TestBossSpawnsWithGroup(t *testing.T) {
	w := newFullWorld(t)
	path := filepath.Join(t.TempDir(), "boss.yaml")
	if err := os.WriteFile(path, []byte(`
init_spawn: true
cycles:
  test: {period: 1h, end: 1m}
spawns:
  - {npc_id: 45248, cycle: test, map_id: 4, x: 33000, y: 33000, count: 1, percentage: 100, respawn_screen: true, group_id: 2}
  - {npc_id: 45248, cycle: test, map_id: 4, x: 33100, y: 33000, count: 1, percentage: 100, respawn_screen: true, group_id: 999999}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	table, err := data.LoadBossSpawnTable(path, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	s := NewBossSpawnSystem(w.deps.World, w.deps.MapData, w.deps, table)
	now := s.slots[0].at
	if s.slots[1].at.After(now) {
		now = s.slots[1].at
	}
	s.now = func() time.Time { return now }
	s.Update(0)

	count := 0
	for _, npc := range w.deps.World.NpcList() {
		if npc.X >= 32990 && npc.X <= 33010 && npc.MapID == 4 {
			count++
			if npc.GroupInfo == nil {
				t.Errorf("NPC %d 應屬於群組", npc.NpcID)
			}
		}
	}
	if count != 5 {
		t.Fatalf("Boss 加隨從應有 5 隻，實際 %d", count)
	}
	if len(s.slots[0].members) != 5 {
		t.Fatalf("登記的成員=%d", len(s.slots[0].members))
	}
	// 沒有群組資料的 Boss 單獨出現
	if len(s.slots[1].members) != 1 {
		t.Fatalf("群組不存在時只有 Boss：%d", len(s.slots[1].members))
	}
	s.clear(s.slots[0])
	for _, npc := range w.deps.World.NpcList() {
		if npc.X >= 32990 && npc.X <= 33010 && npc.MapID == 4 {
			t.Fatal("清場時隨從也要清掉")
		}
	}
}

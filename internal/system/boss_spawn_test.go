package system

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func newTestBossSystem(t *testing.T, ws *world.State, respawnScreen bool) (*BossSpawnSystem, *time.Time) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	npcs, err := data.LoadNpcTable(write("npc.yaml", "npcs:\n  - {npc_id: 45600, name: 克特, hp: 100, level: 50}\n"))
	if err != nil {
		t.Fatal(err)
	}
	screen := "false"
	if respawnScreen {
		screen = "true"
	}
	table, err := data.LoadBossSpawnTable(write("boss.yaml", `
init_spawn: true
cycles:
  test: {period: 1h, end: 1m}
spawns:
  - {npc_id: 45600, cycle: test, map_id: 4, x: 100, y: 100, count: 1, percentage: 100, respawn_screen: `+screen+`}
`), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	s := NewBossSpawnSystem(ws, nil, &handler.Deps{Npcs: npcs, Log: zap.NewNop()}, table)
	now := time.Now().Add(2 * time.Hour)
	s.now = func() time.Time { return now }
	return s, &now
}

func TestBossSpawnNextRoundAfterDeath(t *testing.T) {
	ws := world.NewState()
	s, now := newTestBossSystem(t, ws, true)
	*now = s.slots[0].at // 在自己那一輪出現

	s.Update(0)
	if got := len(ws.NpcList()); got != 1 {
		t.Fatalf("npcs = %d, want 1", got)
	}
	first := ws.NpcList()[0]
	if first.RespawnDelay != 0 {
		t.Fatal("Boss 不應走一般重生")
	}

	first.Dead = true
	first.DeleteTimer = 1
	s.Update(0) // 偵測死亡，排下一輪
	if !s.slots[0].at.After(*now) {
		t.Fatalf("下次出現 %v 應晚於現在 %v", s.slots[0].at, *now)
	}

	*now = s.slots[0].at
	s.Update(0)
	if ws.GetNpc(first.ID) != first {
		t.Fatal("屍體動畫未結束前不應重生")
	}

	first.DeleteTimer = 0
	s.Update(0)
	if ws.GetNpc(first.ID) != nil || len(ws.NpcList()) != 1 || ws.NpcList()[0].Dead {
		t.Fatalf("應清掉屍體並生成新的 Boss，npcs = %d", len(ws.NpcList()))
	}
}

func TestBossSpawnWaitsWhenPlayerNearby(t *testing.T) {
	ws := world.NewState()
	ws.AddPlayer(&world.PlayerInfo{SessionID: 1, CharID: 1, Name: "p", X: 101, Y: 101, MapID: 4})
	s, now := newTestBossSystem(t, ws, false)

	s.Update(0)
	if got := len(ws.NpcList()); got != 0 {
		t.Fatalf("附近有玩家不應生成，npcs = %d", got)
	}
	if want := now.Add(bossRetryDelay); !s.slots[0].at.Equal(want) {
		t.Fatalf("重試時間 = %v, want %v", s.slots[0].at, want)
	}
}

// 玩家在斜角的畫面外時，Boss 照常出現。
func TestBossSpawnsOffScreen(t *testing.T) {
	ws := world.NewState()
	ws.AddPlayer(&world.PlayerInfo{SessionID: 1, CharID: 1, Name: "p", X: 112, Y: 112, MapID: 4, Session: newSkillTestSession(t, 1)})
	s, _ := newTestBossSystem(t, ws, false)
	s.Update(0)
	if got := len(ws.NpcList()); got != 1 {
		t.Fatalf("玩家看不到這裡，應該出現，npcs = %d", got)
	}
}

// Boss 活過自己那一輪才死亡時，直接用目前這一輪（Java: L1BossSpawn.executeSpawnTask）。
func TestBossSlotSurvivedPastItsRound(t *testing.T) {
	s, now := newTestBossSystem(t, world.NewState(), true)
	slot := s.slots[0]
	later := now.Add(5 * time.Hour)

	slot.scheduleNext(later)

	if want := slot.cycle.Latest(later); slot.round != want {
		t.Fatalf("round = %d, want %d", slot.round, want)
	}
}

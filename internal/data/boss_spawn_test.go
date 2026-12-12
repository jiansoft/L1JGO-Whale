package data

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBossCycleWindow(t *testing.T) {
	startup := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		cycle    BossCycle
		at       time.Time
		from, to time.Time
	}{
		{
			name:  "沒有起算點時從啟動當天 00:00 起算",
			cycle: BossCycle{Period: time.Hour, Start: 30 * time.Minute},
			at:    startup,
			from:  time.Date(2026, 3, 1, 8, 30, 0, 0, time.UTC),
			to:    time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC),
		},
		{
			name:  "起算點在未來也能往回推",
			cycle: BossCycle{Period: 24 * time.Hour, BaseDate: "2027-01-01", BaseTime: "06:00"},
			at:    startup,
			from:  time.Date(2026, 3, 1, 6, 0, 0, 0, time.UTC),
			to:    time.Date(2026, 3, 2, 6, 0, 0, 0, time.UTC),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := tt.cycle
			if err := c.init(startup); err != nil {
				t.Fatal(err)
			}
			from, to := c.Window(c.Latest(tt.at))
			if !from.Equal(tt.from) || !to.Equal(tt.to) {
				t.Fatalf("window = %v ~ %v, want %v ~ %v", from, to, tt.from, tt.to)
			}
		})
	}
}

func TestLoadBossSpawnTableFile(t *testing.T) {
	table, err := LoadBossSpawnTable("../../data/yaml/boss_spawn.yaml", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(table.Spawns) != 116 {
		t.Fatalf("spawns = %d, want 116", len(table.Spawns))
	}
	if got := table.Cycle("Dragon").Period; got != 24*time.Hour {
		t.Fatalf("Dragon period = %v, 應為原版間隔", got)
	}
	npcs, err := LoadNpcTable("../../data/yaml/npc_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range table.Spawns {
		if npcs.Get(s.NpcID) == nil {
			t.Errorf("npc %d 沒有樣板", s.NpcID)
		}
	}
}

func TestLoadBossSpawnTableOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "boss.yaml")
	content := "cycles:\n  a: {period: 7h, start: 3h}\noverrides:\n  a: {period: 10m}\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	table, err := LoadBossSpawnTable(path, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// 覆蓋是整筆取代，不沿用原本的 start
	if c := table.Cycle("a"); c.Period != 10*time.Minute || c.Start != 0 {
		t.Fatalf("period = %v, start = %v", c.Period, c.Start)
	}
}

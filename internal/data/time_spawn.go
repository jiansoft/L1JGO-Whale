package data

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// TimeSpawn 是只在遊戲時間某時段出現的重生點（Java: spawnlist_time）。
type TimeSpawn struct {
	NpcID        int32  `yaml:"npc_id"`
	MapID        int16  `yaml:"map_id"`
	X            int32  `yaml:"x"`
	Y            int32  `yaml:"y"`
	Count        int    `yaml:"count"`
	LocX1        int32  `yaml:"locx1"`
	LocY1        int32  `yaml:"locy1"`
	LocX2        int32  `yaml:"locx2"`
	LocY2        int32  `yaml:"locy2"`
	RespawnDelay int    `yaml:"respawn_delay"` // 秒
	RespawnMin   int    `yaml:"respawn_min"`   // 最短秒數，同 SpawnEntry
	Start        string `yaml:"start"`         // 遊戲時間 hh:mm
	End          string `yaml:"end"`

	start, end int // 一天中的第幾分鐘
}

// Active 回傳遊戲時間 minuteOfDay（0–1439）是否在出現時段內；時段可跨午夜。
func (t *TimeSpawn) Active(minuteOfDay int) bool {
	if t.start <= t.end {
		return minuteOfDay >= t.start && minuteOfDay < t.end
	}
	return minuteOfDay >= t.start || minuteOfDay < t.end
}

// LoadTimeSpawns 載入 time_spawn.yaml。
func LoadTimeSpawns(path string) ([]TimeSpawn, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read time_spawn: %w", err)
	}
	var file struct {
		Spawns []TimeSpawn `yaml:"spawns"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("parse time_spawn: %w", err)
	}
	for i := range file.Spawns {
		s := &file.Spawns[i]
		if s.start, err = minuteOfDay(s.Start); err != nil {
			return nil, fmt.Errorf("time_spawn npc %d start: %w", s.NpcID, err)
		}
		if s.end, err = minuteOfDay(s.End); err != nil {
			return nil, fmt.Errorf("time_spawn npc %d end: %w", s.NpcID, err)
		}
	}
	return file.Spawns, nil
}

func minuteOfDay(clock string) (int, error) {
	t, err := time.Parse("15:04", clock)
	if err != nil {
		return 0, err
	}
	return t.Hour()*60 + t.Minute(), nil
}

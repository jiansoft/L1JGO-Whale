package data

import (
	"fmt"
	"maps"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// BossCycle 是 Boss 重生週期：每個 Period 開一輪，Boss 在該輪的 [Start, End] 時段內出現。
type BossCycle struct {
	Period   time.Duration `yaml:"period"`
	Start    time.Duration `yaml:"start"`
	End      time.Duration `yaml:"end"`       // 0 = 到週期結束
	BaseDate string        `yaml:"base_date"` // 起算日 yyyy-mm-dd，空白 = 伺服器啟動當天
	BaseTime string        `yaml:"base_time"` // 起算時刻 hh:mm，空白 = 00:00

	anchor time.Time
}

// Window 回傳第 n 輪的出現時段。
func (c *BossCycle) Window(n int64) (from, to time.Time) {
	base := c.anchor.Add(time.Duration(n) * c.Period)
	return base.Add(c.Start), base.Add(c.End)
}

// Latest 回傳在 t 時刻已經開始的最後一輪。
func (c *BossCycle) Latest(t time.Time) int64 {
	d := t.Sub(c.anchor) - c.Start
	n := int64(d / c.Period)
	if d%c.Period < 0 {
		n--
	}
	return n
}

// init 依 Java L1BossCycle.init 的規則修正時段，並決定起算點。
func (c *BossCycle) init(startup time.Time) error {
	if c.Period <= 0 {
		return fmt.Errorf("period 必須大於 0")
	}
	if c.Start < 0 || c.Start > c.Period {
		c.Start = 0
	}
	if c.End <= 0 || c.End > c.Period {
		c.End = c.Period
	}
	c.Start = min(c.Start, c.End)
	if c.Start == c.End {
		if c.End == c.Period {
			c.Start -= time.Minute
		} else {
			c.End += time.Minute
		}
	}

	date := c.BaseDate
	if date == "" {
		date = startup.Format(time.DateOnly)
	}
	clock := c.BaseTime
	if clock == "" {
		clock = "00:00"
	}
	anchor, err := time.ParseInLocation("2006-01-02 15:04", date+" "+clock, startup.Location())
	if err != nil {
		return fmt.Errorf("起算點: %w", err)
	}
	c.anchor = anchor
	return nil
}

// BossSpawn 是一個 Boss 重生點。
type BossSpawn struct {
	NpcID         int32  `yaml:"npc_id"`
	Cycle         string `yaml:"cycle"`
	MapID         int16  `yaml:"map_id"`
	MapRandom     int    `yaml:"map_random"` // >1 時在 MapID..MapID+MapRandom-1 隨機選一張
	X             int32  `yaml:"x"`
	Y             int32  `yaml:"y"`
	Count         int    `yaml:"count"`
	RandomX       int32  `yaml:"randomx"`
	RandomY       int32  `yaml:"randomy"`
	LocX1         int32  `yaml:"locx1"`
	LocY1         int32  `yaml:"locy1"`
	LocX2         int32  `yaml:"locx2"`
	LocY2         int32  `yaml:"locy2"`
	Heading       int16  `yaml:"heading"`
	GroupID       int32  `yaml:"group_id"`
	Percentage    int    `yaml:"percentage"`        // 每一輪出現的機率（%）
	RespawnScreen bool   `yaml:"respawn_screen"`    // false = 附近有玩家時延後出現
	RoamLimit     int32  `yaml:"movement_distance"` // 離出生點超過這個距離就傳回去，0 = 不限
	StandStill    bool   `yaml:"rest"`              // 沒有目標時站著不動
}

// BossSpawnTable 是 Boss 重生點與週期設定。
type BossSpawnTable struct {
	InitSpawn bool
	Spawns    []BossSpawn
	cycles    map[string]*BossCycle
}

// Cycle 回傳指定名稱的週期；載入時已確認每個重生點的週期都存在。
func (t *BossSpawnTable) Cycle(name string) *BossCycle { return t.cycles[name] }

// SpawnEntries 以一般重生點的格式列出 Boss 重生點。
func (t *BossSpawnTable) SpawnEntries() []SpawnEntry {
	entries := make([]SpawnEntry, 0, len(t.Spawns))
	for _, s := range t.Spawns {
		entries = append(entries, SpawnEntry{NpcID: s.NpcID, MapID: s.MapID, X: s.X, Y: s.Y, Count: s.Count})
	}
	return entries
}

// LoadBossSpawnTable 載入 Boss 重生表。startup 用來決定沒有指定起算日的週期。
func LoadBossSpawnTable(path string, startup time.Time) (*BossSpawnTable, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read boss_spawn: %w", err)
	}
	var file struct {
		InitSpawn bool                  `yaml:"init_spawn"`
		Cycles    map[string]*BossCycle `yaml:"cycles"`
		Overrides map[string]*BossCycle `yaml:"overrides"`
		Spawns    []BossSpawn           `yaml:"spawns"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("parse boss_spawn: %w", err)
	}
	if file.Cycles == nil {
		file.Cycles = map[string]*BossCycle{}
	}
	maps.Copy(file.Cycles, file.Overrides)
	for name, c := range file.Cycles {
		if err := c.init(startup); err != nil {
			return nil, fmt.Errorf("boss 週期 %s: %w", name, err)
		}
	}
	for _, s := range file.Spawns {
		if file.Cycles[s.Cycle] == nil {
			return nil, fmt.Errorf("boss %d: 找不到週期 %q", s.NpcID, s.Cycle)
		}
	}
	return &BossSpawnTable{InitSpawn: file.InitSpawn, Spawns: file.Spawns, cycles: file.Cycles}, nil
}

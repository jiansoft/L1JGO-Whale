package scripting_test

// 回家卷軸與死亡重生的目的地必須能站、走得出去，否則角色會卡在原地。

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/scripting"
	"go.uber.org/zap"
)

func TestReturnDestinationsAreWalkable(t *testing.T) {
	maps, err := data.LoadMapData("../../data/yaml/map_list.yaml", "../../map")
	if err != nil {
		t.Fatal(err)
	}
	e, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	reported := map[scripting.RespawnLocation]bool{}
	check := func(from string, loc *scripting.RespawnLocation) {
		t.Helper()
		if loc == nil {
			t.Fatalf("%s 沒有目的地", from)
		}
		exits := 0
		for _, d := range [8][2]int32{{0, -1}, {1, -1}, {1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}, {-1, -1}} {
			if maps.IsPassablePoint(int16(loc.Map), int32(loc.X)+d[0], int32(loc.Y)+d[1]) {
				exits++
			}
		}
		if (!maps.IsPassablePoint(int16(loc.Map), int32(loc.X), int32(loc.Y)) || exits == 0) && !reported[*loc] {
			reported[*loc] = true
			t.Errorf("%s → map %d (%d,%d) 不能站或走不出去", from, loc.Map, loc.X, loc.Y)
		}
	}

	// 落點是隨機挑的，多取幾次讓每個點都被檢查到
	const samples = 300
	towns := [][2]int{ // 主大陸各城鎮中心
		{33084, 33391}, {32613, 32775}, {32744, 32447}, {32620, 33195}, {33050, 32764}, {33429, 32814},
		{33600, 33240}, {33720, 32500}, {34050, 32275}, {33050, 32340}, {34000, 33140},
	}
	for range samples {
		for _, at := range towns {
			check("主大陸回家", e.GetHomeScrollLocation(4, at[0], at[1]))
		}
	}
	for mapID := range 3000 {
		if mapID == 4 {
			continue
		}
		n := 1
		if e.GetHomeScrollLocation(mapID, 0, 0).Map != mapID {
			n = 30
		}
		for range n {
			check("回家", e.GetHomeScrollLocation(mapID, 0, 0))
		}
		check("重生", e.GetRespawnLocation(mapID))
	}
}

// 回村莊、城鎮的落點要在倉庫管理員附近。
func TestHomeScrollLandsNearWarehouse(t *testing.T) {
	npcs, err := data.LoadNpcTable("../../data/yaml/npc_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spawns, err := data.LoadSpawnList("../../data/yaml/spawn_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	const maxDist = 4
	near := func(loc *scripting.RespawnLocation) bool {
		for _, sp := range spawns {
			dx, dy := int(sp.X)-loc.X, int(sp.Y)-loc.Y
			if int(sp.MapID) != loc.Map || max(dx, -dx, dy, -dy) > maxDist {
				continue
			}
			if tmpl := npcs.Get(sp.NpcID); tmpl != nil && tmpl.Impl == "L1Dwarf" {
				return true
			}
		}
		return false
	}
	towns := [][3]int{ // 地圖與各城鎮中心
		{0, 32575, 32945},
		{4, 33084, 33391}, {4, 32613, 32775}, {4, 32744, 32447}, {4, 32620, 33195}, {4, 33050, 32764}, {4, 33429, 32814},
		{4, 33600, 33240}, {4, 33720, 32500}, {4, 34050, 32275}, {4, 33050, 32340}, {4, 34000, 33140},
	}
	reported := map[scripting.RespawnLocation]bool{}
	for range 100 {
		for _, at := range towns {
			// 說話之島用地下城地圖 1 觸發
			mapID := at[0]
			if mapID == 0 {
				mapID = 1
			}
			if loc := e.GetHomeScrollLocation(mapID, at[1], at[2]); !near(loc) && !reported[*loc] {
				reported[*loc] = true
				t.Errorf("map %d (%d,%d) 附近 %d 格內沒有倉庫", loc.Map, loc.X, loc.Y, maxDist)
			}
		}
	}
}

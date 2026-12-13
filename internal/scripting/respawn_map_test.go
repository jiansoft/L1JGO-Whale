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

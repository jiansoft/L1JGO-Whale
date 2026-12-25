package worldcalc

import (
	"testing"

	lua "github.com/yuin/gopher-lua"

	"github.com/l1jgo/server/internal/luaparity"
)

func loc(v lua.LValue) Location {
	rt, ok := v.(*lua.LTable)
	if !ok {
		return Location{X: -1}
	}
	return Location{X: luaparity.Int(rt, "x"), Y: luaparity.Int(rt, "y"), Map: luaparity.Int(rt, "map")}
}

func TestParityRespawn(t *testing.T) {
	L := luaparity.Load(t, "testdata/legacy_lua", "respawn.lua")
	for id := -2; id <= 3000; id++ {
		if got, want := RespawnLocation(id), loc(luaparity.Call(L, "get_respawn_location", lua.LNumber(id))); got != want {
			t.Fatalf("get_respawn_location(%d)：Go=%+v Lua=%+v", id, got, want)
		}
	}
}

func TestParityHomeScroll(t *testing.T) {
	L := luaparity.Load(t, "testdata/legacy_lua", "respawn.lua")
	in := luaparity.NewInputs()
	call := func(seed int64, m, x, y int) (Location, Location, int64, int64) {
		return luaparity.SameRandom(seed,
			func() Location {
				return loc(luaparity.Call(L, "get_home_scroll_location", lua.LNumber(m), lua.LNumber(x), lua.LNumber(y)))
			},
			func() Location { return HomeScrollLocation(m, x, y) })
	}
	check := func(seed int64, m, x, y int) {
		t.Helper()
		l, g, ln, gn := call(seed, m, x, y)
		if l != g || ln != gn {
			t.Fatalf("回家卷軸(%d,%d,%d)：Go=%+v Lua=%+v 亂數序列相同=%v", m, x, y, g, l, ln == gn)
		}
	}
	// 每張地圖都試，主大陸另外用隨機座標與各城鎮中心
	for m := -1; m <= 2100; m++ {
		if m == 0 { // 舊 Lua 漏了說話之島，會送到大陸；現在照 l1j-tw 留在島上
			continue
		}
		for s := range 4 {
			check(int64(m*10+s), m, in.Between(32000, 34500), in.Between(32000, 33600))
		}
	}
	for i, tw := range towns {
		check(int64(i), 4, tw.cx, tw.cy)
		check(int64(i), 4, tw.cx+1, tw.cy-1)
	}
	for i := range 20000 {
		check(int64(i), 4, in.Between(31000, 35500), in.Between(31000, 34500))
	}
	// 同距離平手：兩城鎮正中間（取先出現的）
	check(1, 4, (33084+32613)/2, (33391+32775)/2)
	check(2, 4, 0, 0)
}

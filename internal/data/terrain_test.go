package data

import (
	"slices"
	"testing"
)

// 地圖檔的牆、門與安全區要和客戶端一樣：不一樣的地方玩家照走，怪物卻會卡住或穿牆。

func terrain(t *testing.T) *MapDataTable {
	t.Helper()
	return load(t, func(path string) (*MapDataTable, error) { return LoadMapData(path, "../../map") }, "map_list.yaml")
}

// 一步的方向：北、東北、東……照順時針排，和 IsPassable 的方向相同。
var steps = [8][2]int32{{0, -1}, {1, -1}, {1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}, {-1, -1}}

// walks 回報能不能從 from 走到 to；走得過去也走得回來的才算一步。
func walks(maps *MapDataTable, mapID int16, from, to [2]int32) bool {
	seen := map[[2]int32]bool{from: true}
	for queue := [][2]int32{from}; len(queue) > 0; queue = queue[1:] {
		at := queue[0]
		if at == to {
			return true
		}
		for h, d := range steps {
			next := [2]int32{at[0] + d[0], at[1] + d[1]}
			if !seen[next] && maps.IsPassable(mapID, at[0], at[1], h) && maps.IsPassable(mapID, next[0], next[1], (h+4)%8) {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return false
}

func TestTerrainFollowsClient(t *testing.T) {
	maps := terrain(t)
	for _, tc := range []struct {
		name     string
		from, to [2]int32
		want     bool
	}{
		{"騎士洞穴一樓側門外的山路通到二樓", [2]int32{32950, 33504}, [2]int32{32928, 33516}, true},
		{"騎士洞穴二樓側門外的山路通到三樓", [2]int32{32909, 33505}, [2]int32{32881, 33511}, true},
		{"賽狗跑道裡面走不到外面", [2]int32{33469, 32857}, [2]int32{33440, 32857}, false},
	} {
		for _, at := range [][2]int32{tc.from, tc.to} {
			if !maps.IsPassablePoint(4, at[0], at[1]) {
				t.Errorf("%s：%v 站不了人", tc.name, at)
			}
		}
		if got := walks(maps, 4, tc.from, tc.to); got != tc.want {
			t.Errorf("%s：走得到 %v", tc.name, got)
		}
	}
	for y := int32(32256); y < 32384; y++ {
		for x := int32(33600); x < 33728; x++ {
			if maps.IsSafetyZone(4, x, y) {
				t.Fatalf("野外的石頭旁邊 (%d,%d) 不是安全區", x, y)
			}
		}
	}
	for _, town := range load(t, LoadTownTable, "town_list.yaml").byID {
		for _, at := range town.Return {
			if !maps.IsSafetyZone(town.MapID, at[0], at[1]) {
				t.Errorf("%s的 %v 應該是安全區", town.Name, at)
			}
		}
	}
	const silent = 304 // 起點記錯時，整張圖的牆會移位
	n, inWall := 0, 0
	for _, s := range load(t, LoadSpawnList, "spawn_list.yaml") {
		if s.MapID == silent && s.X != 0 {
			n++
			if !slices.ContainsFunc(steps[:], func(d [2]int32) bool { return maps.IsPassablePoint(silent, s.X+d[0], s.Y+d[1]) }) {
				inWall++
			}
		}
	}
	if n < 100 || inWall*10 > n {
		t.Errorf("沉默洞穴 %d 個人有 %d 個在牆裡", n, inWall)
	}
}

// 洞口、傳送師與回村莊的落點都要走得出來，洞口本身也要在地圖裡。
func TestArrivalsAreOpen(t *testing.T) {
	maps := terrain(t)
	misfit := []int16{553, 554, 2003} // 船舶之墓與古代人空間：3.81C 客戶端改過地形，洞口要重新找，見 docs/todo.md 第 205 項
	check := func(from string, mapID int16, x, y int32) {
		t.Helper()
		if maps.GetInfo(mapID) == nil || slices.Contains(misfit, mapID) {
			return
		}
		if !slices.ContainsFunc([]int{0, 2, 4, 6}, func(h int) bool { return maps.IsPassable(mapID, x, y, h) }) {
			t.Errorf("%s把人送進牆裡：圖 %d (%d,%d)", from, mapID, x, y)
		}
	}
	for _, p := range load(t, LoadPortalTable, "portal_list.yaml").portals {
		check("洞口 "+p.Note, p.DstMapID, p.DstX, p.DstY)
		if maps.GetInfo(p.SrcMapID) != nil && !maps.IsInMap(p.SrcMapID, p.SrcX, p.SrcY) {
			t.Errorf("洞口 %s 在地圖外：圖 %d (%d,%d)", p.Note, p.SrcMapID, p.SrcX, p.SrcY)
		}
	}
	for key, dest := range load(t, LoadTeleportTable, "teleport_list.yaml").dests {
		check("傳送師 "+key.action, dest.MapID, dest.X, dest.Y)
	}
	for _, town := range load(t, LoadTownTable, "town_list.yaml").byID {
		for _, at := range town.Return {
			check(town.Name, town.MapID, at[0], at[1])
		}
	}
}

// 洞穴村的伊莉絲把人送進拉斯塔巴德城；從她送到的地方，城裡每一張圖都要走得到。
func TestLastabadCastleIsOpen(t *testing.T) {
	const elise, village = 71126, 450
	maps := terrain(t)
	var castle []int16
	for _, r := range [][2]int16{{451, 457}, {460, 468}, {470, 478}, {490, 496}, {530, 534}, {536, 536}} {
		for m := r[0]; m <= r[1]; m++ {
			castle = append(castle, m)
		}
	}
	teleports := load(t, LoadTeleportTable, "teleport_list.yaml")
	var queue []*PortalEntry
	for _, action := range []string{"0", "1", "2", "3", "4"} {
		dest := teleports.Get(elise, action)
		if dest == nil || !slices.Contains(castle, dest.MapID) {
			t.Fatalf("伊莉絲的第 %s 個選項應該送進城裡：%+v", action, dest)
		}
		queue = append(queue, &PortalEntry{DstX: dest.X, DstY: dest.Y, DstMapID: dest.MapID})
	}
	portals := load(t, LoadPortalTable, "portal_list.yaml").portals
	entered, home := map[int16]bool{}, false
	for ; len(queue) > 0; queue = queue[1:] {
		at := queue[0]
		if home = home || at.DstMapID == village; entered[at.DstMapID] || at.DstMapID == village {
			continue
		}
		entered[at.DstMapID] = true
		for _, p := range portals {
			if p.SrcMapID != at.DstMapID {
				continue
			}
			if !walks(maps, p.SrcMapID, [2]int32{at.DstX, at.DstY}, [2]int32{p.SrcX, p.SrcY}) {
				t.Errorf("圖 %d 從 (%d,%d) 走不到洞口 (%d,%d)", p.SrcMapID, at.DstX, at.DstY, p.SrcX, p.SrcY)
			}
			queue = append(queue, p)
		}
	}
	for _, m := range castle {
		if maps.GetInfo(m) != nil && !entered[m] {
			t.Errorf("城裡的圖 %d 進不去", m)
		}
	}
	if !home {
		t.Error("城裡應該走得回洞穴村")
	}
	for _, s := range load(t, LoadSpawnList, "spawn_list.yaml") {
		if s.MapID == village && s.X != 0 && !walks(maps, village, [2]int32{32683, 32804}, [2]int32{s.X, s.Y}) {
			t.Errorf("洞穴村走不到 %d 站的 (%d,%d)", s.NpcID, s.X, s.Y)
		}
	}
}

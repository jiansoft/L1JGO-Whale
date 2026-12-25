// Package worldcalc 是世界相關的資料表：死亡重生點、回家卷軸目的地
// （原 scripts/world/respawn.lua）。
package worldcalc

import "math/rand"

// Location 是一個座標。
type Location struct {
	X, Y int
	Map  int
}

// random 等同 Lua 的 math.random(n)，與舊實作共用全域亂數源。
func random(n int) int { return rand.Intn(n) + 1 }

// respawnLocations 是死亡後的重生點（依死亡地圖）。
var respawnLocations = map[int]Location{
	0:    {32583, 32929, 0},    // 說話之島
	4:    {33084, 33391, 4},    // 銀騎士村莊
	2005: {32689, 32842, 2005}, // 新手區
	70:   {32828, 32848, 70},   // 遺忘之島
	350:  {33435, 32803, 4},    // 奇岩市場 → 奇岩
}

// defaultRespawn 是找不到對應地圖時的重生點：銀騎士村莊。
var defaultRespawn = Location{33084, 33391, 4}

// RespawnLocation 回傳死亡後的重生點；沒有設定的地圖回傳銀騎士村莊。
func RespawnLocation(mapID int) Location {
	if loc, ok := respawnLocations[mapID]; ok {
		return loc
	}
	return defaultRespawn
}

// town 是回家卷軸的城鎮：cx/cy 是找最近城鎮用的中心；spots 是實際落點，隨機挑一個。
// spots 是倉庫管理員旁 2～4 格、走得到的空地（亞丁取商人最多的卡木那一處）。
// 不可改用城鎮中心當落點：亞丁、海音、乘爾登的中心是障礙物，角色會卡住。
type town struct {
	name   string
	cx, cy int
	mapID  int
	spots  [][2]int
}

var towns = []town{
	{"說話之島", 32575, 32945, 0, [][2]int{{32573, 32948}, {32575, 32948}, {32577, 32947}, {32573, 32946}}},
	{"銀騎士村莊", 33084, 33391, 4, [][2]int{{33079, 33399}, {33081, 33399}, {33083, 33399}, {33079, 33397}}},
	{"古魯丁", 32613, 32775, 4, [][2]int{{32616, 32802}, {32618, 32802}, {32620, 32802}, {32616, 32800}}},
	{"獸人森林", 32744, 32447, 4, [][2]int{{32744, 32446}, {32746, 32446}, {32748, 32445}, {32744, 32444}}},
	{"風木村莊", 32620, 33195, 4, [][2]int{{32611, 33189}, {32613, 33189}, {32615, 33189}, {32611, 33187}}},
	{"乘特", 33050, 32764, 4, [][2]int{{33071, 32801}, {33073, 32801}, {33075, 32801}, {33071, 32799}}},
	{"奇岩", 33429, 32814, 4, [][2]int{{33429, 32818}, {33431, 32818}, {33433, 32817}, {33429, 32816}}},
	{"海音", 33600, 33240, 4, [][2]int{{33599, 33237}, {33601, 33237}, {33603, 33236}, {33599, 33235}}},
	{"乘爾登", 33720, 32500, 4, [][2]int{{33720, 32491}, {33722, 32491}, {33724, 32491}, {33720, 32489}}},
	{"歐瑞", 34050, 32275, 4, [][2]int{{34049, 32287}, {34051, 32287}, {34053, 32287}, {34049, 32285}}},
	{"妖森", 33050, 32340, 4, [][2]int{{33077, 32336}, {33079, 32336}, {33081, 32336}, {33077, 32334}}},
	{"亞丁", 34000, 33140, 4, [][2]int{{33960, 33245}, {33962, 33245}, {33964, 33245}, {33960, 33243}}},
}

// homeScrollTown 是非主大陸地圖的回家目的地：城鎮名稱，或固定座標。
var homeScrollTown = map[int]string{
	0:    "說話之島",
	1:    "說話之島",
	2:    "說話之島",
	3:    "說話之島",
	5:    "銀騎士村莊",
	6:    "銀騎士村莊",
	13:   "古魯丁",
	14:   "古魯丁",
	15:   "乘特",
	16:   "乘特",
	17:   "乘特",
	19:   "奇岩",
	20:   "奇岩",
	21:   "海音",
	22:   "海音",
	23:   "海音",
	24:   "歐瑞",
	25:   "歐瑞",
	71:   "說話之島",
	72:   "說話之島",
	101:  "歐瑞",
	102:  "歐瑞",
	103:  "歐瑞",
	26:   "歐瑞",
	27:   "歐瑞",
	28:   "亞丁",
	303:  "獸人森林",
	350:  "奇岩",
	1005: "歐瑞",
	1011: "歐瑞",
	1017: "歐瑞",
}

var homeScrollFixed = map[int]Location{
	2005: {32689, 32842, 2005}, // 新手區
	70:   {32828, 32848, 70},   // 遺忘之島
}

// spotIn 在城鎮的落點中隨機挑一個。
func spotIn(t town) Location {
	p := t.spots[random(len(t.spots))-1]
	return Location{p[0], p[1], t.mapID}
}

func townByName(name string) (town, bool) {
	for _, t := range towns {
		if t.name == name {
			return t, true
		}
	}
	return town{}, false
}

// HomeScrollLocation 是回家卷軸的目的地（Java GetbackTable + L1TownLocation）：
// 主大陸（map 4）依座標找最近城鎮，其他地圖查對照表；未知地圖回銀騎士村莊。
func HomeScrollLocation(mapID, x, y int) Location {
	if mapID != 4 {
		if name, ok := homeScrollTown[mapID]; ok {
			if t, ok := townByName(name); ok {
				return spotIn(t)
			}
		}
		if loc, ok := homeScrollFixed[mapID]; ok {
			return loc
		}
		return defaultRespawn
	}

	// 與舊 Lua 一樣用「距離平方」，同距離時取先出現的城鎮
	best, bestDist := -1, 0
	for i, t := range towns {
		if t.mapID != 4 {
			continue
		}
		dx, dy := x-t.cx, y-t.cy
		if d := dx*dx + dy*dy; best < 0 || d < bestDist {
			best, bestDist = i, d
		}
	}
	// towns 一定有 map 4 的城鎮，best 不會是 -1
	return spotIn(towns[best])
}

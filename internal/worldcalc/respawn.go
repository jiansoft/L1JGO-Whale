// Package worldcalc 是世界相關的資料表：倒下重生與回家卷軸的目的地。
package worldcalc

import "math/rand/v2"

// Location 是一個座標。
type Location struct {
	X, Y int
	Map  int
}

// defaultRespawn 是沒有設定的地圖的目的地：銀騎士村莊。
var defaultRespawn = Location{33084, 33391, 4}

// town 是一個城鎮；spots 是落點，隨機挑一個。
// spots 是倉庫管理員旁 2～4 格、走得到的空地（亞丁取商人最多的卡木那一處）。
// 不可改用城鎮中心當落點：亞丁、海音、威頓的中心是障礙物，角色會卡住。
type town struct {
	name  string
	mapID int
	spots [][2]int
}

// towns 是編號與 Java L1TownLocation 相同的城鎮。
var towns = map[int]town{
	1:  {"說話之島", 0, [][2]int{{32573, 32948}, {32575, 32948}, {32577, 32947}, {32573, 32946}}},
	2:  {"銀騎士村莊", 4, [][2]int{{33079, 33399}, {33081, 33399}, {33083, 33399}, {33079, 33397}}},
	3:  {"古魯丁", 4, [][2]int{{32616, 32802}, {32618, 32802}, {32620, 32802}, {32616, 32800}}},
	4:  {"獸人森林", 4, [][2]int{{32744, 32446}, {32746, 32446}, {32748, 32445}, {32744, 32444}}},
	5:  {"風木村莊", 4, [][2]int{{32611, 33189}, {32613, 33189}, {32615, 33189}, {32611, 33187}}},
	6:  {"肯特", 4, [][2]int{{33071, 32801}, {33073, 32801}, {33075, 32801}, {33071, 32799}}},
	7:  {"奇岩", 4, [][2]int{{33429, 32818}, {33431, 32818}, {33433, 32817}, {33429, 32816}}},
	8:  {"海音", 4, [][2]int{{33599, 33237}, {33601, 33237}, {33603, 33236}, {33599, 33235}}},
	9:  {"威頓", 4, [][2]int{{33720, 32491}, {33722, 32491}, {33724, 32491}, {33720, 32489}}},
	10: {"歐瑞", 4, [][2]int{{34049, 32287}, {34051, 32287}, {34053, 32287}, {34049, 32285}}},
	11: {"妖森", 4, [][2]int{{33077, 32336}, {33079, 32336}, {33081, 32336}, {33077, 32334}}},
	12: {"亞丁", 4, [][2]int{{33960, 33245}, {33962, 33245}, {33964, 33245}, {33960, 33243}}},
	13: {"沉默洞穴", 304, [][2]int{{32856, 32898}, {32860, 32916}, {32868, 32893}, {32875, 32903}, {32855, 32898}}},
	14: {"歐姆地監", 310, [][2]int{{32818, 32805}, {32800, 32798}, {32815, 32819}, {32823, 32811}, {32817, 32828}}},
	15: {"反抗軍村莊", 400, [][2]int{{32570, 32667}, {32559, 32678}, {32564, 32683}, {32574, 32661}, {32576, 32669}, {32572, 32662}}},
	16: {"海賊島", 440, [][2]int{{32431, 33058}, {32407, 33054}}},
	17: {"隱遁者村莊", 400, [][2]int{{32599, 32916}, {32599, 32923}, {32603, 32908}, {32595, 32908}, {32591, 32918}}},
}

// getback 是從哪裡會回到哪裡：編號 first 到 last 的地圖，area 有填時只算 (x1, y1, x2, y2) 這一塊。
// 回到 town 這個城鎮，妖精另外有 elf 時回那裡；都沒有填時回到 mapID 的 spots。
type getback struct {
	first, last int
	area        [4]int
	town, elf   int
	mapID       int
	spots       [][2]int
}

// getbacks 轉自 l1j-tw 的 getback 資料表；只有一塊的排在前面。
// 拿掉了去不存在的地圖（8011、8013）的，以及圖 777 站不了人的一個落點。
var getbacks = []getback{
	{first: 4, last: 4, area: [4]int{33920, 32128, 34303, 32738}, town: 10},
	{first: 4, last: 4, area: [4]int{33920, 32739, 34303, 33532}, town: 12},
	{first: 4, last: 4, area: [4]int{33856, 32192, 33920, 32738}, town: 10},
	{first: 4, last: 4, area: [4]int{33792, 33023, 34303, 33532}, town: 12},
	{first: 4, last: 4, area: [4]int{33536, 32574, 33919, 33022}, town: 7},
	{first: 4, last: 4, area: [4]int{33472, 32192, 33855, 32574}, town: 9},
	{first: 4, last: 4, area: [4]int{33280, 32511, 33535, 33022}, town: 7},
	{first: 4, last: 4, area: [4]int{33280, 33023, 33791, 33532}, town: 8},
	{first: 4, last: 4, area: [4]int{33216, 32192, 33471, 32510}, town: 7, elf: 11},
	{first: 4, last: 4, area: [4]int{32960, 32192, 33215, 32510}, town: 4, elf: 11},
	{first: 4, last: 4, area: [4]int{32960, 32511, 33280, 33022}, town: 6},
	{first: 4, last: 4, area: [4]int{32960, 33023, 33279, 33532}, town: 2},
	{first: 4, last: 4, area: [4]int{32515, 32192, 32959, 32536}, town: 4},
	{first: 4, last: 4, area: [4]int{32515, 32537, 32959, 33022}, town: 3},
	{first: 4, last: 4, area: [4]int{32515, 33023, 32959, 33532}, town: 5},
	{first: 400, last: 400, area: [4]int{32915, 32920, 33000, 33000}, mapID: 400, spots: [][2]int{{32600, 32922}}},
	{first: 400, last: 400, area: [4]int{32911, 32618, 33004, 32860}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32900, 32650, 32911, 32690}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32890, 32690, 32911, 32830}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32863, 32830, 32915, 32940}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32810, 32850, 32915, 32870}, mapID: 400, spots: [][2]int{{32600, 32922}}},
	{first: 400, last: 400, area: [4]int{32788, 32828, 32800, 32833}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32752, 32730, 32865, 32852}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32740, 32647, 32890, 32720}, mapID: 400, spots: [][2]int{{32600, 32922}}},
	{first: 400, last: 400, area: [4]int{32740, 32720, 32885, 32730}, mapID: 400, spots: [][2]int{{32600, 32922}}},
	{first: 400, last: 400, area: [4]int{32737, 32730, 32890, 32765}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32737, 32765, 32755, 32790}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32736, 32595, 32890, 32647}, mapID: 400, spots: [][2]int{{32600, 32922}}},
	{first: 400, last: 400, area: [4]int{32730, 32796, 32746, 32829}, mapID: 400, spots: [][2]int{{32600, 32922}}},
	{first: 400, last: 400, area: [4]int{32730, 32833, 32860, 32980}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32699, 32647, 32740, 32720}, mapID: 400, spots: [][2]int{{32600, 32922}}},
	{first: 400, last: 400, area: [4]int{32695, 32629, 32710, 32647}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32695, 32720, 32737, 32790}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32695, 32790, 32710, 32810}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32665, 32808, 32730, 32958}, mapID: 400, spots: [][2]int{{32600, 32922}}},
	{first: 400, last: 400, area: [4]int{32659, 32817, 32665, 32958}, mapID: 400, spots: [][2]int{{32600, 32922}}},
	{first: 400, last: 400, area: [4]int{32658, 32810, 32665, 32816}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32586, 32813, 32659, 32868}, mapID: 400, spots: [][2]int{{32600, 32922}}},
	{first: 400, last: 400, area: [4]int{32568, 32810, 32575, 32815}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32555, 32868, 32659, 32958}, mapID: 400, spots: [][2]int{{32600, 32922}}},
	{first: 400, last: 400, area: [4]int{32538, 32595, 32695, 32810}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32530, 32958, 32730, 33003}, mapID: 400, spots: [][2]int{{32600, 32922}}},
	{first: 400, last: 400, area: [4]int{32512, 32810, 32581, 32865}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32512, 32865, 32553, 32880}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 400, last: 400, area: [4]int{32512, 32880, 32541, 32995}, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 0, last: 3, town: 1},
	{first: 5, last: 5, town: 1},
	{first: 6, last: 13, town: 3},
	{first: 14, last: 14, mapID: 0, spots: [][2]int{{32574, 32941}}},
	{first: 15, last: 15, town: 6},
	{first: 16, last: 16, mapID: 4, spots: [][2]int{{33051, 32343}}},
	{first: 17, last: 21, town: 4, elf: 11},
	{first: 22, last: 22, mapID: 4, spots: [][2]int{{33089, 33397}}},
	{first: 23, last: 24, town: 5},
	{first: 25, last: 28, town: 2},
	{first: 29, last: 29, town: 5},
	{first: 30, last: 33, town: 7},
	{first: 35, last: 37, town: 7},
	{first: 43, last: 51, town: 2},
	{first: 52, last: 56, town: 7},
	{first: 57, last: 57, mapID: 4, spots: [][2]int{{32574, 32941}}},
	{first: 58, last: 58, mapID: 4, spots: [][2]int{{33082, 33389}}},
	{first: 59, last: 65, town: 8},
	{first: 66, last: 67, town: 9},
	{first: 68, last: 68, mapID: 68, spots: [][2]int{{32778, 32779}}},
	{first: 69, last: 69, mapID: 69, spots: [][2]int{{32714, 32877}}},
	{first: 70, last: 70, mapID: 70, spots: [][2]int{{32828, 32848}}},
	{first: 72, last: 82, town: 10},
	{first: 83, last: 83, town: 8},
	{first: 84, last: 84, mapID: 4, spots: [][2]int{{33604, 33237}}},
	{first: 86, last: 86, mapID: 2005, spots: [][2]int{{32688, 32873}, {32675, 32863}, {32691, 32862}}},
	{first: 88, last: 90, town: 7},
	{first: 91, last: 91, town: 1},
	{first: 92, last: 92, town: 3},
	{first: 95, last: 95, town: 2},
	{first: 97, last: 97, town: 8},
	{first: 98, last: 98, town: 9},
	{first: 99, last: 99, town: 2},
	{first: 101, last: 200, town: 12},
	{first: 201, last: 208, town: 1},
	{first: 209, last: 216, town: 4, elf: 11},
	{first: 217, last: 236, town: 2},
	{first: 237, last: 237, town: 3},
	{first: 240, last: 243, town: 6},
	{first: 244, last: 244, mapID: 4, spots: [][2]int{{32750, 32435}, {32745, 32447}, {32738, 32452}}},
	{first: 255, last: 256, mapID: 4, spots: [][2]int{{33722, 32496}}},
	{first: 306, last: 306, mapID: 4, spots: [][2]int{{32628, 32807}}},
	{first: 310, last: 310, town: 14},
	{first: 320, last: 320, town: 14},
	{first: 330, last: 330, town: 14},
	{first: 340, last: 340, town: 2},
	{first: 350, last: 350, town: 7},
	{first: 360, last: 360, town: 10},
	{first: 370, last: 370, town: 2},
	{first: 401, last: 401, mapID: 400, spots: [][2]int{{32563, 32680}}},
	{first: 420, last: 420, town: 17},
	{first: 430, last: 430, town: 16},
	{first: 440, last: 444, town: 16},
	{first: 450, last: 457, mapID: 450, spots: [][2]int{{32744, 32818}}},
	{first: 460, last: 468, mapID: 450, spots: [][2]int{{32744, 32818}}},
	{first: 470, last: 478, mapID: 450, spots: [][2]int{{32744, 32818}}},
	{first: 480, last: 481, town: 16},
	{first: 482, last: 484, mapID: 440, spots: [][2]int{{32451, 33058}}},
	{first: 490, last: 496, mapID: 450, spots: [][2]int{{32744, 32818}}},
	{first: 521, last: 524, mapID: 4, spots: [][2]int{{34017, 32188}, {34023, 32160}, {34041, 32164}}},
	{first: 530, last: 536, mapID: 450, spots: [][2]int{{32744, 32818}}},
	{first: 550, last: 558, mapID: 550, spots: [][2]int{{32844, 32694}}},
	{first: 600, last: 601, town: 5},
	{first: 608, last: 608, town: 10},
	{first: 777, last: 777, mapID: 4, spots: [][2]int{{34043, 32184}, {34053, 32195}}},
	{first: 778, last: 779, town: 5},
	{first: 780, last: 782, mapID: 780, spots: [][2]int{{32639, 32876}}},
	{first: 783, last: 784, mapID: 783, spots: [][2]int{{32879, 32750}}},
	{first: 1002, last: 1002, mapID: 1002, spots: [][2]int{{32820, 32904}}},
	{first: 2005, last: 2005, mapID: 2005, spots: [][2]int{{32688, 32873}, {32675, 32863}, {32691, 32862}}},
	{first: 5140, last: 5140, town: 3},
	{first: 8014, last: 8014, mapID: 8014, spots: [][2]int{{32745, 32722}}},
	{first: 16384, last: 16384, town: 1},
	{first: 16896, last: 16896, town: 1},
	{first: 17408, last: 17408, town: 3},
	{first: 17920, last: 17920, town: 3},
	{first: 18432, last: 18432, town: 7},
	{first: 18944, last: 18944, town: 7},
	{first: 19456, last: 19456, town: 10},
	{first: 19968, last: 19968, town: 10},
	{first: 20480, last: 20480, town: 5},
	{first: 20992, last: 20992, town: 5},
	{first: 21054, last: 21054, town: 2},
	{first: 22016, last: 22016, town: 2},
	{first: 22528, last: 22528, town: 8},
	{first: 23040, last: 23040, town: 8},
}

func (g getback) covers(mapID, x, y int) bool {
	a := g.area
	return mapID >= g.first && mapID <= g.last && (a == [4]int{} || x >= a[0] && x <= a[2] && y >= a[1] && y <= a[3])
}

// Getback 是在 (x, y) 使用回家卷軸或倒下後重生的目的地；沒有設定的地方回銀騎士村莊。
func Getback(mapID, x, y int, elf bool) Location {
	for _, g := range getbacks {
		if !g.covers(mapID, x, y) {
			continue
		}
		at, spots := g.mapID, g.spots
		if id := g.town; id != 0 {
			if elf && g.elf != 0 {
				id = g.elf
			}
			at, spots = towns[id].mapID, towns[id].spots
		}
		p := spots[rand.IntN(len(spots))]
		return Location{p[0], p[1], at}
	}
	return defaultRespawn
}

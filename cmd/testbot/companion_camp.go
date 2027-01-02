package main

import (
	"slices"
	"time"
)

// ============================================================
// 基地：人多的時候全擠在一個村莊附近，怪物不夠分，每個人的經驗會少一半。
// 所以分散到幾個村莊練功，各有適合的等級與人數；人滿了就去下一個，隊員跟著隊長搬。
// ============================================================

// camp 是可以當基地的村莊：賣治癒藥水、有旅人諮詢員，回家卷軸也會送到附近。
type camp struct {
	place

	field  place  // 練功的地方不在村莊附近時，是那裡的入口。在村裡湊齊一隊才去，見 companion_delve.go
	title  string // 那裡叫什麼；空白時用地圖的名稱
	least  int    // 沒有高手帶時，至少幾個人才去；0 代表照 delveLeast
	water  int32  // 平均每人要帶幾瓶水才出發，有錢的多帶一倍；0 代表照 delveWater
	prime  bool   // 實測經驗最多的地方，有位子就先去
	harsh  bool   // 怪物打得很痛，血少的法師來不及喝水就倒下了
	pack   bool   // 野外也一定要整隊去，輪到自己練的人不去
	from   byte   // 整隊都到了幾級才去
	to     byte   // 超過這一級就該離開；0 代表不限
	room   int    // 適合多少人一起練功；人多時照比例放大，見 crowding
	tutors int    // 適合幾個高手在這裡帶人；0 代表不適合：一般隊伍多的地方只會搶走他們的怪物
}

// camps 是所有的基地。古魯丁與風木附近的怪物給的經驗少，只適合剛從新手區出來的人。第一個是銀騎士村，離開隱藏之谷時會被送到那裡，還沒安排的人也算在那裡。
// 銀騎士村與肯特各有兩個：新手打侏儒與狼人，大人多半去打更強的，所以另外算位子，隊伍也分開。
var camps = []camp{
	{place: rally, from: sailLevel, room: 100},
	{place: place{4, point{33062, 32780}}, from: sailLevel, room: 60},                                                                   // 肯特：村外 10～15 級的怪物最多，每個人分到的是銀騎士村的兩倍
	{place: place{4, point{33613, 33249}}, from: 20, room: 70, tutors: 3},                                                               // 海音：怪物最多；16～19 級在這裡倒下的次數是別處的四倍，經驗卻沒有比較多
	{place: place{4, point{34055, 32285}}, from: 22, room: 30, tutors: 7},                                                               // 歐瑞：經驗最多，但比較容易倒下；200 格內每分鐘供應約 11 萬經驗，是海音的兩倍多
	{place: place{4, point{33722, 32494}}, from: 20, room: 35, tutors: 2},                                                               // 威頓：20 級以上的隊伍比在銀騎士村快四成
	{place: place{4, point{33430, 32818}}, from: 22, room: 25},                                                                          // 奇岩：村外多半是 27～40 級的怪物，會主動打人；22 級以下的只能走很遠去別的地方打
	{place: place{0, point{32593, 32922}}, from: leaveLevel, to: isleTop, room: 130},                                                    // 說話之島：新手區太擠時先來這裡。八百隻以上時，再多人來總共還是只拿得到那麼多經驗
	{place: place{4, point{32610, 32762}}, from: leaveLevel, to: tutorBelow - 1, room: 160},                                             // 古魯丁：從島上付 50 元過來；低等的怪物最多，主動打人的最少；在商店與回家卷軸送到的地方中間
	{place: place{4, point{32633, 33201}}, from: 8, to: tutorBelow - 1, room: 60},                                                       // 風木：會主動打人的比較多，低等的怪物比較少
	{place: place{lostIsland, point{32828, 32848}}, from: strongFrom, room: 60},                                                         // 遺忘之島：每分鐘最多重生三百多隻；島上有商店，倒下或用卷軸都還在島上
	{place: place{cavernMap, point{32571, 32676}}, from: strongFrom, room: 150},                                                         // 大洞穴：怪物最多，重生也快，但沒有商店
	{place: place{fortressMap, point{33050, 32894}}, from: strongFrom, room: 70, harsh: true},                                           // 狄亞得要塞：從大洞穴走進去；大家都擠在大洞穴時，到處都有人看著，怪物不會重生
	{place: rally, from: leaveLevel, to: sailLevel - 1, room: 90},                                                                       // 銀騎士村的新手
	{place: place{4, point{33062, 32780}}, from: 8, to: sailLevel - 1, room: 30},                                                        // 肯特的新手：低等的怪物 16～19 級的也在打，新手多了兩邊都練不快
	{place: place{4, point{32745, 32445}}, from: tutorBelow + 4, room: 50},                                                              // 燃柳村：村外都是會叫同伴的妖魔，17 級以下的隊伍走不出村子，8～10 級每分鐘只有 2～22 經驗
	{place: rally, from: 20, room: 100, field: place{307, point{32761, 32822}}},                                                         // 拉斯塔巴德地下洞穴一樓：19～25 級的歐姆，不會主動打人；從風木村旁邊走進去。這三層的怪物倒下二十秒就重生，但是要沒有人看得到；走得到的只有一萬兩千格，十七個散開的人就看完了。放到 240 人時，每人每分鐘從四百多掉到不到一百
	{place: place{4, point{33722, 32494}}, from: 28, room: 40, field: place{4, point{33480, 32480}}, title: "龍之谷", least: 5, tutors: 4}, // 龍之谷：兩百多隻 27 級的骷髏，會主動打人；離每個村莊都有四百多步，在威頓湊齊一隊才走過去。以前寫六個人才去，一隊最多卻只有五個，七十幾個人一直在村外等；高手帶的話是最好的地方
	{place: rally, from: 24, room: 220, field: place{308, point{32751, 32823}}, water: 30},                                              // 二樓：26～33 級，也不會主動打人；裡面有兩百人左右時總共拿到的經驗就不再增加，再多人只會互相擋住重生
	{place: rally, from: 30, room: 200, field: place{309, point{32757, 32836}}, tutors: 4, prime: true, water: 40},                      // 三樓：28～45 級，兩成會主動打人，每分鐘約 65 萬經驗
	{place: place{4, point{32610, 32762}}, from: 14, to: 19, room: 24, field: place{7, point{32811, 32724}}},                            // 古魯丁地監一樓：6～16 級的骷髏，八成會主動打人；從古魯丁村走進去，離村莊一百七十步。裡面的經驗和同等級在地面差不多，所以每一樓只放幾隊人
	{place: place{4, point{32610, 32762}}, from: 19, to: 24, room: 24, field: place{8, point{32751, 32798}}},                            // 二樓：6～22 級
	{place: place{4, point{32610, 32762}}, from: 24, to: 29, room: 20, field: place{9, point{32801, 32755}}, least: 5},                  // 三樓：6～22 級，平均 14 級
	{place: place{4, point{32610, 32762}}, from: 28, to: 33, room: 15, field: place{10, point{32763, 32774}}, least: 5, water: 40},      // 四樓：6～24 級，平均 16 級；一路上會被三、四隻圍住，24～28 級的隊伍走到二、三樓就散了
	{place: place{4, point{32610, 32762}}, from: 28, to: 33, room: 15, field: place{11, point{32728, 32724}}, least: 5, water: 40},      // 五樓：和四樓差不多
	{place: place{4, point{33430, 32818}}, from: strongFrom, room: 80},                                                                  // 奇岩、歐瑞、威頓的強者，位子照實測的經驗分：奇岩再多人就會搶走一般人的怪物。裝備還不夠好的，在大洞穴走得到的地方只有這裡的十分之一打得動
	{place: place{4, point{34055, 32285}}, from: strongFrom, room: 90},
	{place: place{4, point{33722, 32494}}, from: strongFrom, room: 120},
	{place: rally, from: 14, to: 21, room: 220, field: place{4, point{33400, 33264}}, title: "海音西邊的野外", least: 5}, // 10～22 級的怪物，大多會主動打人；離銀騎士村三百多步。14～16 級在這裡每分鐘約 270 經驗，擠在村外只有 20
	// 以下是照怪物資料盤點出來、以前從來沒人去的地監。每處只放幾隊人，到處都有人，也不會搶光。
	// 等級照「兩隻會主動打人的怪一起上，走在前面的人多半撐得住」來訂：只看怪物的等級，隊伍走到一半就散了。
	// 奇岩地監不在裡面：盜賊倒下後會變成 45～52 級的浮士德惡靈，派十幾到三十幾級的去只會一直倒下。
	{place: rally, from: 14, to: 19, room: 36, field: place{25, point{32809, 32810}}, least: 4},                         // 騎士洞穴一樓：6～13 級，從銀騎士村走一百三十步
	{place: rally, from: 22, to: 28, room: 30, field: place{26, point{32803, 32815}}, least: 4},                         // 騎士洞穴二樓：6～24 級，九成會主動打人；從一樓的側門出去，沿著山路走到入口
	{place: rally, from: 31, to: 37, room: 20, field: place{27, point{32807, 32813}}, least: 4},                         // 騎士洞穴三樓：16～30 級；也是從二樓的側門走山路
	{place: rally, from: 34, to: 42, room: 20, field: place{28, point{32799, 32798}}, least: 4},                         // 騎士洞穴四樓：平均 23 級、每隻近六百經驗；食人妖精王和地獄犬會一起上
	{place: rally, from: 28, to: 33, room: 10, field: place{44, point{32798, 32754}}, least: 4},                         // 巨蟻洞穴：12～20 級的螞蟻，全部會主動打人；裡面不難，難的是入口外面沙漠的毒蠍
	{place: rally, from: 28, to: 33, room: 10, field: place{46, point{32787, 32795}}, least: 4},                         // 巨蟻洞穴
	{place: rally, from: 28, to: 33, room: 10, field: place{47, point{32796, 32745}}, least: 4},                         // 巨蟻洞穴
	{place: rally, from: 28, to: 33, room: 10, field: place{48, point{32794, 32740}}, least: 4},                         // 巨蟻洞穴
	{place: rally, from: 36, to: 44, room: 10, field: place{49, point{32745, 32783}}, least: 4},                         // 巨蟻洞穴最深處：20～40 級
	{place: rally, from: 34, to: 42, room: 10, field: place{51, point{32793, 32847}}, least: 4},                         // 巨蟻洞穴：12～40 級
	{place: place{4, point{32745, 32445}}, from: 30, to: 35, room: 10, field: place{19, point{32805, 32724}}, least: 4}, // 妖精森林地監一樓：12～18 級；污濁蘑菇一次打掉四十幾點血
	{place: place{4, point{32745, 32445}}, from: 30, to: 35, room: 10, field: place{20, point{32766, 32796}}, least: 4}, // 妖精森林地監二樓
	{place: place{4, point{32745, 32445}}, from: 34, to: 40, room: 10, field: place{21, point{32731, 32736}}, least: 4}, // 妖精森林地監三樓：5～24 級
	{place: place{4, point{33613, 33249}}, from: 26, to: 31, room: 20, field: place{59, point{32708, 32789}}, least: 4}, // 伊娃王國地監一樓：12～32 級；再往下的伊娃王國在水裡，會一直扣血，不去
	{place: place{4, point{33613, 33249}}, from: 31, to: 36, room: 15, field: place{60, point{32745, 32858}}, least: 4}, // 伊娃王國地監二樓
	{place: place{4, point{33613, 33249}}, from: 33, to: 38, room: 15, field: place{61, point{32727, 32807}}, least: 4}, // 伊娃王國地監三樓：16～33 級
	{place: place{4, point{33722, 32494}}, from: 34, to: 40, room: 15, field: place{30, point{32810, 32810}}, least: 4}, // 龍之谷地監一樓：16～29 級
	{place: place{4, point{33722, 32494}}, from: 36, to: 44, room: 10, field: place{31, point{32788, 32782}}, least: 4}, // 龍之谷地監二樓：27～30 級
	{place: place{4, point{32745, 32445}}, from: 38, to: 44, room: 10, field: place{32, point{32657, 32872}}, least: 4}, // 龍之谷地監三樓：從燃柳村那邊的入口才走得到
	{place: place{4, point{32745, 32445}}, from: 40, to: 44, room: 10, field: place{33, point{32670, 32868}}, least: 4}, // 龍之谷地監四樓：27～37 級
	// 以下是大陸上怪物很多、卻幾乎沒有人的野外。玩家看得到的地方怪物不會重生，大家擠在村莊旁邊時，隊長有一半以上的時間找不到怪。
	{place: place{4, point{33613, 33249}}, from: 34, to: 44, room: 20, field: place{4, point{33810, 33330}}, title: "亞丁西邊的野外", least: 5},                        // 33 級的變形怪一百多隻；從海音傳送到亞丁，再走一百七十步
	{place: place{4, point{33613, 33249}}, from: 32, to: 44, room: 40, field: place{4, point{33810, 32970}}, title: "奇岩東邊的野外", least: 5},                        // 28～40 級的歐吉、格利芬、獨眼巨人；從海音走兩百八十步
	{place: place{4, point{33613, 33249}}, from: 38, to: 44, room: 20, field: place{4, point{34275, 33250}}, title: "巨人出沒的野外", least: 5, water: 30, pack: true}, // 33 級的巨人兩百隻，會叫同伴：46 級一個人遇到兩隻就輸，五個人幾秒一隻；以前一個人也去，只敢在西邊的外圍繞
	{place: place{4, point{34055, 32285}}, from: 30, to: 44, room: 40, field: place{4, point{34220, 32280}}, title: "歐瑞東邊的雪原", least: 5},                        // 26～35 級的冰人、雪怪、冰原老虎
	{place: place{4, point{32633, 33201}}, from: 26, to: 34, room: 30, field: place{4, point{32840, 33360}}, title: "風木南邊的沙漠", least: 5},                        // 15～26 級的蜥蜴人、巨大兵蟻、毒蠍
	// 以下是照每一格的怪物、機器人自己覺得打不打得贏、以及那裡現在有沒有人，算出來沒人用的經驗最多的地方。
	// 18 級的一個人在大陸上打得動又沒人用的，每分鐘只有五萬經驗，五人一隊有三十四萬，所以整隊走遠一點。
	// 實測在裡面的人每分鐘 190～300 經驗，同樣等級在村莊附近只有 25～110。
	{place: place{4, point{32610, 32762}}, from: 15, to: 19, room: 100, field: place{4, point{32660, 32980}}, title: "古魯丁往風木的野外", least: 4}, // 5～14 級，三百多隻裡只有四十幾隻會主動打人
	{place: place{4, point{32610, 32762}}, from: 17, to: 20, room: 80, field: place{4, point{32780, 32660}}, title: "古魯丁東邊的野外", least: 4},   // 6～22 級的殭屍、骷髏、史巴托、食人妖精
	{place: place{4, point{33430, 32818}}, from: 17, to: 20, room: 160, field: place{4, point{33780, 32820}}, title: "奇岩東北的野外", least: 5},   // 5～18 級的夏洛伯、楊果里恩、安普；從奇岩走三百五十步，路上危險比從威頓過去的少
	{place: place{4, point{33613, 33249}}, from: 17, to: 21, room: 120, field: place{4, point{34040, 33020}}, title: "亞丁東北的野外", least: 5},   // 5～22 級的狼人、夏洛伯、蜥蜴人、蛇女；從海音傳送到亞丁再走三百多步
	{place: place{4, point{34055, 32285}}, from: 20, to: 27, room: 200, field: place{4, point{34100, 32580}}, title: "歐瑞南邊的野外", least: 4},   // 21～25 級的艾爾摩士兵、法師、將軍，兩百多隻
	{place: place{4, point{33722, 32494}}, from: 27, to: 33, room: 70, field: place{4, point{33580, 32320}}, title: "龍之谷往火龍窟的路上", least: 5}, // 25～30 級的火炎蛋、龍蠅、火焰弓箭手
	{place: place{4, point{33722, 32494}}, from: 30, to: 44, room: 80, field: place{4, point{33660, 32260}}, title: "火龍窟外面", least: 5},      // 29～39 級的烈炎獸、阿西塔基奧、熔岩高崙；沒人用的經驗是大陸上最多的，每分鐘七萬
	{place: place{4, point{33062, 32780}}, from: 17, to: 21, room: 60, field: place{4, point{33140, 32940}}, title: "肯特南邊的野外", least: 4},    // 5～28 級的石頭高崙、夏洛伯、蜥蜴人
	{place: place{4, point{33062, 32780}}, from: 16, to: 20, room: 50, field: place{4, point{33140, 32620}}, title: "肯特東北的野外", least: 4},    // 5～15 級的侏儒、狼人、石頭高崙、歐熊
	{place: place{4, point{32633, 33201}}, from: 17, to: 22, room: 50, field: place{4, point{32760, 33440}}, title: "風木南邊的野外", least: 4},    // 7～26 級的蜥蜴人、漂浮之眼、石頭高崙
	// 以下是高手（strongFrom 級以上）的出征地點，位子和低等級的分開算。原本高手都住在奇岩、歐瑞、威頓的村外，一半的時間在
	// 找怪，每人每分只有 490～620 經驗；大陸上肥的地方都已經是出征地點了，地下三樓的怪物一百多人還打不完。
	{place: rally, from: strongFrom, room: 120, field: place{309, point{32757, 32836}}, title: "拉斯塔巴德地下洞穴 3樓（高手）", water: 30},
	{place: place{4, point{34055, 32285}}, from: strongFrom, room: 60, field: place{4, point{34220, 32280}}, title: "歐瑞東邊的雪原（高手）"},
	{place: place{4, point{33613, 33249}}, from: strongFrom, room: 60, field: place{4, point{33810, 32970}}, title: "奇岩東邊的野外（高手）"},
	{place: place{4, point{33613, 33249}}, from: strongFrom, room: 40, field: place{4, point{33810, 33330}}, title: "亞丁西邊的野外（高手）"},
	{place: place{4, point{33722, 32494}}, from: strongFrom, room: 40, field: place{4, point{33660, 32260}}, title: "火龍窟外面（高手）"},
}

// 很強的人練功的地方。裝備夠好時去大洞穴，留在大陸只會搶走別人的怪物；打不動那裡的怪物時才留在大陸，見 weakCamps。
// 住在大陸村外的人，再從村裡整隊出征到 camps 最後面那幾個地方。
const (
	strongFrom  = 45   // 幾級以後去
	lostIsland  = 70   // 遺忘之島：搭船要等時刻與船票，機器人不搭，所以只有本來就在島上的人用得到
	oumMap      = 310  // 歐姆地監：在狄亞得要塞倒下會回到這裡的村莊
	oumFare     = 1000 // 從那裡的傳送師到最便宜的奇岩要多少錢
	cavernMap   = 400  // 大洞穴：從燃柳村附近的傳送師過去
	fortressMap = 320  // 狄亞得要塞：入口在大洞穴的西邊
)

// reaches 判斷人在 from 這張地圖時，去不去得了這個基地。
func (c camp) reaches(from int16) bool {
	switch {
	case c.mapID == lostIsland || from == lostIsland:
		return c.mapID == from
	case c.mapID == camps[islandCamp].mapID: // 從大陸過去要五百到九百元，付得起的另外安排，見 voyage
		return from != rally.mapID && from != cavernMap && from != fortressMap
	}
	return true
}

// sailLevel 是幾級以後一定要從說話之島去大陸；更早只去適合新手的古魯丁與風木。島上唯一賣治癒藥水的商人就在頭目克特的地盤旁邊，
// 11 級起倒下會扣經驗，沒有水喝划不來。
const sailLevel = 11

// isleTop 是最高幾級還適合待在說話之島：12～16 級打得贏的怪物是銀騎士村的三倍，大陸上卻有兩千多人在搶。
const isleTop = 16

// isleMax 是這個職業最高幾級可以待在說話之島。賣水的商人旁邊的頭目克特會主動打王族與黑暗妖精，11 級以後倒下會扣經驗，不要留。
// 法師與幻術師沒有水就打不動，沒錢買水又走不了：正式伺服器上那 46 個法師的經驗越練越少，同樣等級在大陸的幾乎不會倒下。
// 妖精也一樣：島上那 12 個有 11 個經驗越練越少，三個多小時倒下 64 次；大陸上同樣等級的四十幾個一次都沒有。
// 龍騎士也一樣：島上最後一個一天倒下三十幾次，大陸上差不多等級的八個一次都沒有。
func isleMax(class int) byte {
	switch class {
	case classRoyal, classDarkElf, classElf, classWizard, classDragonKnight, classIllusionist:
		return sailLevel - 1
	}
	return isleTop
}

// islandCamp 是說話之島在 camps 裡的位置。
const islandCamp = 6

// campOrder 是先考慮哪個基地：同樣等級的人實測經驗多的在前面。
var campOrder = []int{9, 10, 11, 24, 25, 26, 3, 5, 2, 4, 8, 12, 7, 13, 14, 1, 0, islandCamp}

// crush 是現在的人比各基地原本的上限多幾倍，大人與新手分開算。
type crush struct{ grown, young float64 }

// holds 是人這麼多時，這裡最多住幾個人。
func (c camp) holds(n crush) int {
	if c.deep() || c.from >= strongFrom { // 位子是照怪物的數量算的，外面再擠也不能多塞
		return c.room
	}
	if c.young() {
		return int(float64(c.room) * n.young)
	}
	return int(float64(c.room) * n.grown)
}

// young 判斷是不是給新手的基地。
func (c camp) young() bool { return c.to != 0 && !c.deep() }

// crowding 算現在有多擠：人多時每個基地一起多擠一點，不要全部塞在同一個地方。要先鎖住 c.mu。
func (c *crew) crowding() crush {
	var grown, young, grownRoom, youngRoom int
	for name, p := range c.posts {
		switch {
		case p.mentor || p.level < leaveLevel || p.level >= strongFrom || p.camp == islandCamp && p.level >= sailLevel || c.members[name] == nil || camps[p.camp].deep():
		case p.level < sailLevel:
			young++
		default:
			grown++
		}
	}
	for _, k := range camps {
		switch {
		case k.young():
			youngRoom += k.room
		case k.from < strongFrom && !k.deep():
			grownRoom += k.room
		}
	}
	times := func(people, room int) float64 { return max(1, float64(people)/float64(room)*slack) }
	return crush{times(grown, grownRoom), times(young, youngRoom)}
}

// takes 判斷這個等級適不適合這裡。
func (c camp) takes(level byte) bool { return level >= c.from && (c.to == 0 || level <= c.to) }

// suits 判斷 p 的職業與裝備能不能在這裡練功，今天還有沒有時間。
func (c camp) suits(p post) bool {
	if c.place == camps[islandCamp].place && p.level > isleMax(p.class) {
		return false
	}
	return (!c.harsh || p.class != classWizard) && !slices.Contains(p.weak, c.place) && !slices.Contains(p.spent, timedMaps[c.field.mapID])
}

const (
	richSpots = 10               // 比較幾個最好的練功點
	fairPart  = 0.35             // 普通裝備在大洞穴約 0.2～0.3，最好的裝備約 0.44；普通裝備在奇岩約 0.41
	gearCheck = 20 * time.Minute // 多久看一次自己的裝備打得動哪裡
)

// weakCamps 是照現在的裝備還打不動的地方：很強的人住的基地裡，好處不到最好那裡 fairPart 的。
// 出征的地方不在村莊附近，不用這樣比；太危險的話倒下幾次就不去了。
// 只看等級的話，換回普通裝備的人會一直在大洞穴找不到打得贏的怪物。
func (b *companion) weakCamps(now time.Time) []place {
	if b.level < strongFrom || !b.squadding() || b.crew.book == nil || b.maxHP == 0 || len(b.bag) == 0 {
		return nil
	}
	if now.Before(b.nextGauge) {
		return b.weak
	}
	b.nextGauge = now.Add(gearCheck)
	defer func(crowd float64) { b.crowd = crowd }(b.crowd)
	b.crowd = 0
	gains, best := map[place]float64{}, 0.0
	for _, k := range camps {
		if k.from < strongFrom || k.deep() || !k.reaches(b.mapID) {
			continue
		}
		var values []float64
		for _, s := range b.crew.book.spots {
			if k.within(s.mapID, s.at, squadReach) {
				values = append(values, b.worth(s, b.reward))
			}
		}
		slices.Sort(values)
		sum := 0.0
		for _, v := range values[max(len(values)-richSpots, 0):] {
			sum += v
		}
		gains[k.place] = sum
		best = max(best, sum)
	}
	b.weak = b.offLimits(now) // 發佈之後不再修改，所以每次都換新的
	for at, sum := range gains {
		if sum < best*fairPart && !slices.Contains(b.weak, at) {
			b.weak = append(b.weak, at)
		}
	}
	return b.weak
}

// keeps 判斷已經在這裡的人能不能留下來；倒下掉了一級不用馬上離隊，很快就練回來。
func (c camp) keeps(level byte) bool { return c.takes(level) || level+1 == c.from }

const (
	riseFrom    = 20               // 幾級以後去怪物比較強的基地：同樣等級的人在那裡的經驗是低等基地的兩倍
	campStay    = 30 * time.Minute // 在一個基地至少待多久，才考慮換到更好的
	slack       = 1.1              // 上限比平均多留一點，整隊才塞得進去
	worthMoving = 1.3              // 都滿了的時候，要擠這麼多倍才搬
	movingGold  = 500              // 搬去別的基地，身上至少要有多少錢：付得起傳送費，到了還買得起幾瓶水
	sailGold    = 50               // 離開說話之島的船資。沒錢買水也要走：留在島上的人一直倒下，經驗越練越少
	sailAgain   = 5 * time.Minute  // 搭不到船時，先在島上練多久再試
)

// islanded 判斷是不是該離開說話之島了，卻還在島上。
func (b *companion) islanded() bool {
	return b.squadding() && b.mapID == camps[islandCamp].mapID && (b.level > isleMax(b.class) || b.settled())
}

// settled 判斷自己的基地是不是大陸上適合現在等級的地方；剛上線還沒安排時不算。
func (b *companion) settled() bool {
	home := camps[b.camp]
	return home.mapID == rally.mapID && home.takes(b.level)
}

// broke 判斷現在搬不了家：錢不夠，剛發現只能用走的，或是搭不到船。硬要走過去，路上會一直被打倒。
func (b *companion) broke(now time.Time) bool {
	if b.islanded() {
		return b.count(adenaID) < sailGold || now.Before(b.grounded)
	}
	return b.count(adenaID) < movingGold || now.Before(b.grounded)
}

// tooFar 判斷這趟是不是要一個人走很遠的路，沒有傳送可以搭，而附近就有能練功的基地；是的話一陣子內不搬家。
func (b *companion) tooFar(trip journey, now time.Time) bool {
	if len(trip.legs) > 0 || b.at.distance(trip.at) <= squadReach || campNear(post{mapID: b.mapID, at: b.at, level: b.level, class: b.class}) < 0 {
		return false
	}
	b.grounded = now.Add(campStay)
	return true
}

// campNear 是 p 附近適合他的基地，沒有時是 -1。說話之島整座都算，等級上限是為了讓人離開，走不了時不算。
func campNear(p post) int {
	return slices.IndexFunc(camps, func(c camp) bool {
		if c.place == camps[islandCamp].place {
			return c.within(p.mapID, p.at, squadReach)
		}
		return !c.deep() && c.takes(p.level) && c.suits(p) && c.within(p.mapID, p.at, squadReach/2)
	})
}

// lodging 是一個人現在的基地。
type lodging struct {
	camp  int
	since time.Time
}

// within 判斷 at 是不是在這裡的 reach 格以內。
func (p place) within(mapID int16, at point, reach int32) bool {
	return p.mapID == mapID && p.at.distance(at) <= reach
}

// base 是自己這一隊的基地。
func (b *companion) base() place { return camps[b.camp].place }

// atBase 判斷自己是不是在基地的 reach 格以內。
func (b *companion) atBase(reach int32) bool { return b.base().within(b.mapID, b.at, reach) }

// settle 決定 name 的基地：隊員跟著隊長；隊長在整隊等級夠、位子也夠時，搬去更好的地方。
func (c *crew) settle(name string, now time.Time) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lodgings == nil {
		c.lodgings = map[string]lodging{}
	}
	me, known := c.posts[name]
	if me.mentor {
		return c.assign(name, now)
	}
	barred := func(i int) bool { return camps[i].penniless(me) || c.graves.shuns(i, now) }    // 去不了，或太危險
	if home, had := c.lodgings[name]; had && known && me.delving && camps[home.camp].deep() { // 出征到一半不換基地，不然整隊會散在路上或地下；回到村裡再說
		return home.camp
	}
	if here := campNear(me); known && me.broke && !c.mentored(name) && me.at != (point{}) && here >= 0 { // 先在這裡練功存錢，不要勉強跟著隊長搬
		home, had := c.lodgings[name]
		if had && camps[home.camp].place == camps[here].place && !barred(home.camp) { // 就在這個村莊集合，不用搬
			here = home.camp
		}
		if had && home.camp != here {
			c.part(name)
		}
		c.lodge(name, lodging{here, now.Add(-campStay)}) // 走得了的時候馬上重新安排
		return here
	}
	if home, had := c.lodgings[name]; had && known && (!camps[home.camp].keeps(me.level) || !camps[home.camp].suits(me) || barred(home.camp)) && !c.mentored(name) { // 太強了或不適合，離開原本的隊伍自己走
		c.moveOut(name)
		c.part(name)
		for who := range c.bands[name] {
			c.part(who)
		}
	}
	if known && !c.mentored(name) && c.voyage(name, me, now) {
		c.part(name)
		for who := range c.bands[name] {
			c.part(who)
		}
		c.lodge(name, lodging{islandCamp, now})
		return islandCamp
	}
	if known && !me.broke && me.at != (point{}) && !c.mentored(name) {
		if i := c.pit(name, me, now); i >= 0 {
			c.part(name)
			for who := range c.bands[name] {
				c.part(who)
			}
			c.lodge(name, lodging{i, now})
			return i
		}
	}
	if known && !me.broke && me.at != (point{}) && !c.mentored(name) {
		if i := c.rise(name, me, now); i >= 0 {
			c.part(name)
			for who := range c.bands[name] {
				c.part(who)
			}
			c.lodge(name, lodging{i, now})
			return i
		}
	}
	if m, follows := c.squads[name]; follows {
		if home, known := c.lodgings[m.captain]; known {
			c.lodge(name, home)
			return home.camp
		}
	}
	home, had := c.lodgings[name]
	if had && now.Sub(home.since) < campStay {
		return home.camp
	}
	if !known || me.at == (point{}) { // 剛登入還不知道自己在哪裡
		return home.camp
	}
	if had && home.camp == islandCamp && me.mapID == camps[islandCamp].mapID && seafarer(me.level, me.class) { // 島上比大陸好，練到該離開的等級再走
		return home.camp
	}
	all := c.count(now)
	lowest, highest, size, taken := me.level, me.level, 1, slices.Clone(all.lodged) // 自己這一隊要一起搬，不算在內
	if had && c.members[name] != nil {
		taken[home.camp]--
	}
	for who := range c.bands[name] {
		if l, lodged := c.lodgings[who]; lodged && c.lives(who) {
			lowest, highest = min(lowest, c.posts[who].level), max(highest, c.posts[who].level)
			size++
			taken[l.camp]--
		}
	}
	if had && camps[home.camp].deep() && camps[home.camp].keeps(lowest) && camps[home.camp].keeps(highest) && !c.crammed(name, home.camp, all.lodged) && !c.dawdled(name, home, now) {
		return home.camp
	}
	takes := func(i int) bool {
		k := camps[i]
		if k.deep() || !k.suits(me) || lowest >= strongFrom && k.from < strongFrom { // 很強的人寧可擠一點，也不留在大陸
			return false
		}
		return k.takes(lowest) && k.takes(highest) && k.reaches(me.mapID)
	}
	fits := func(i int) bool {
		fit := takes(i) || had && i == home.camp && camps[i].keeps(lowest) && camps[i].keeps(highest)
		return fit && taken[i]+size <= camps[i].holds(all.crush)
	}
	best := -1
	for _, i := range campOrder {
		if fits(i) {
			best = i
			break
		}
	}
	for i := 0; !had && i < len(camps); i++ { // 剛上線時人已經在別的基地附近，就留在那裡；很強的人不留在大陸
		home := best < 0 || camps[i].from >= strongFrom || camps[best].from < strongFrom && (camps[best].from < riseFrom || camps[i].from >= riseFrom) // 可以去更好的地方時也不留
		if home && fits(i) && camps[i].within(me.mapID, me.at, squadReach/2) {
			best = i
		}
	}
	if best < 0 { // 都滿了，去最空的；差不多擠就不用搬
		full := func(i int) float64 { return float64(taken[i]) / float64(camps[i].room) }
		for i := range camps {
			if takes(i) && (best < 0 || full(i) < full(best)) {
				best = i
			}
		}
		if best = max(best, 0); had && takes(home.camp) && full(home.camp) < full(best)*worthMoving {
			best = home.camp
		}
	}
	c.lodge(name, lodging{best, now})
	return best
}

// rise 替練到 riseFrom 級、還住在低等基地的人挑更好的地方；不用換或沒有位子時是 -1。
// 整隊要一起搬時，只要有一個人等級不夠就都走不了，所以他自己離隊，去那裡和差不多強的人集合。呼叫端要持有 mu。
func (c *crew) rise(name string, me post, now time.Time) int {
	home, had := c.lodgings[name]
	if !had || me.level < riseFrom || me.level >= strongFrom || camps[home.camp].from >= riseFrom || now.Sub(home.since) < campStay || me.founding || me.desk != 0 {
		return -1
	}
	all := c.count(now)
	for _, i := range campOrder {
		k := camps[i]
		if k.from >= riseFrom && k.takes(me.level) && k.suits(me) && k.reaches(me.mapID) && all.lodged[i] < k.holds(all.crush) {
			return i
		}
	}
	return -1
}

// lodge 讓 name 改住別的基地；人數馬上跟著變，同一秒決定的人才不會全擠過去。呼叫端要持有 mu。
func (c *crew) lodge(name string, l lodging) {
	c.moveOut(name)
	c.lodgings[name] = l
	if h := c.lastCount; h != nil && c.lives(name) {
		h.lodged[l.camp]++
	}
}

// moveOut 讓 name 離開現在的基地。呼叫端要持有 mu。
func (c *crew) moveOut(name string) {
	if l, had := c.lodgings[name]; had && c.lastCount != nil && c.lives(name) {
		c.lastCount.lodged[l.camp]--
	}
	delete(c.lodgings, name)
}

// lives 判斷 name 是不是還在線上，要算進基地的人數。呼叫端要持有 mu。
func (c *crew) lives(name string) bool {
	_, known := c.posts[name]
	return known && c.members[name] != nil
}

// ---------- 新手區 ----------

// 隱藏之谷適合多少人一起練功。玩家看得到的地方不會重生怪物，兩三百人時整個山谷都被看住，每個人十分鐘打不到一隻。
const (
	valleyRoom = 40  // 地面：7 級以下。四十隻以上時，再多人來總共還是只拿得到那麼多經驗
	valleyMost = 100 // 到處都很擠時，地面最多留幾個：每個人分到的仍比外面多
	caveRoom   = 100 // 地監至少留幾個：8 到 12 級，包括在地面補水的。實際的位子見 gauge
	cavePasses = 3   // 要幾張卷軸才從外面回來：進谷、離開地監、留給修練場管理員
	caveWater  = 30  // 要帶幾瓶水才從外面回來；太早喝完就得出來，卷軸不夠再進去一次
)

// valley 是人這麼多時，隱藏之谷的地面留幾個人。
func (n crush) valley() int { return min(int(valleyRoom*n.young), valleyMost) }

// inValley 判斷是不是在隱藏之谷或它的地監。
func inValley(mapID int16) bool { return mapID == beginnerMap || mapID == valleyCave }

// wean 決定 name 該不該離開隱藏之谷去別的地方編隊。地面太擠時，5 級以上的由等級高的先走；
// 地監滿了或卷軸不夠時也走。已經離開的，地面或地監有空位、卷軸也夠時就回來。
func (c *crew) wean(name string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	me, known := c.posts[name]
	if !known || me.at == (point{}) || me.level < leaveLevel {
		return c.weaned[name]
	}
	deep, all := me.level >= caveLevel, c.count(now)
	there, room := &all.ground, all.crush.valley()
	if deep {
		there, room = &all.cave, c.cave.seats(caveQuota)
	}
	i, counted := there.rank[name]
	nests := c.nests(name, me, now)
	if nests && !counted { // 剛來或剛升級，下次統計才看得出要不要走
		return c.weaned[name]
	}
	passes := me.stock[valleyScrollID]
	leaves := i < there.size-room
	switch {
	case !nests && deep:
		leaves = me.level <= caveLevel || there.size >= room || passes < cavePasses || me.water < caveWater
	case !nests: // 去地監還要 cavePasses 張，多的才拿來回地面
		leaves = there.size >= room || passes <= cavePasses || me.water < caveWater
	case deep:
		leaves = i >= room || me.mapID == beginnerMap && passes < caveScrolls && me.level < tutorBelow-1
	}
	if !nests && !leaves { // 同一秒決定的人才不會全部跑回來
		there.size++
	}
	if c.weaned == nil {
		c.weaned = map[string]bool{}
	}
	c.weaned[name] = leaves
	return leaves
}

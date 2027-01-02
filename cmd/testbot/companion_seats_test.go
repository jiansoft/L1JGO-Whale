package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// gang 是測試用的一群人：住在同一個基地、同樣等級，十分鐘各賺 gain；spots 是每個人站在哪裡。
type gang struct {
	camp  int
	level byte
	gain  int64
	spots []place
}

// packed 是 n 個人都站在 at。
func packed(n int, at place) []place { return slices.Repeat([]place{at}, n) }

// pitOn 是去圖 mapID 的那個基地。
func pitOn(t *testing.T, mapID int16) int {
	t.Helper()
	i := slices.IndexFunc(camps, func(c camp) bool { return c.deep() && c.field.mapID == mapID })
	if i < 0 {
		t.Fatalf("沒有去圖 %d 的基地", mapID)
	}
	return i
}

// seatedCrew 是一群看得懂地圖的機器人；turn 讓他們過十分鐘再統計一次。
func seatedCrew(t *testing.T) (c *crew, turn func(gangs ...gang)) {
	t.Helper()
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	c = &crew{members: map[string]*companion{}, posts: map[string]post{}, lodgings: map[string]lodging{}, book: book}
	return c, func(gangs ...gang) {
		c.mu.Lock()
		defer c.mu.Unlock()
		clear(c.members)
		clear(c.lodgings)
		for g, gang := range gangs {
			for i, at := range gang.spots {
				who := fmt.Sprintf("%d群%d", g, i)
				c.members[who], c.lodgings[who] = &companion{}, lodging{gang.camp, now}
				exp := cmp.Or(c.posts[who].exp, 1_000_000) + gang.gain
				c.posts[who] = post{mapID: at.mapID, at: at.at, level: gang.level, when: now, exp: exp}
			}
		}
		c.lastCount = nil
		c.count(now)
		now = now.Add(gaugeRound)
	}
}

// 去那裡的人賺得比別處多、怪物也還多，就多開幾個位子；比較差的收回來。
func TestSeatsFollowTheMonsters(t *testing.T) {
	ants, giants := pitOn(t, 47), titled(t, "奇岩東邊的野外")
	village := gang{0, 32, 1000, packed(40, rally)}
	for name, tt := range map[string]struct {
		pit   int
		gangs []gang
		want  int
	}{
		"賺的是別處的兩倍":  {ants, []gang{{ants, 32, 2000, packed(10, camps[ants].field)}, village}, 15},
		"賺得差不多":     {ants, []gang{{ants, 32, 1100, packed(10, camps[ants].field)}, village}, 10},
		"好一點就多開":    {ants, []gang{{ants, 32, 1500, packed(10, camps[ants].field)}, village}, 15},
		"差不多就不收回":   {giants, []gang{{giants, 32, 1000, packed(40, camps[giants].field)}, village}, 40},
		"差一點就收回":    {giants, []gang{{giants, 32, 700, packed(40, camps[giants].field)}, village}, 34},
		"還有兩個空位":    {ants, []gang{{ants, 32, 2000, packed(8, camps[ants].field)}, village}, 10},
		"別的地方人太少":   {ants, []gang{{ants, 32, 2000, packed(10, camps[ants].field)}, {0, 32, 1000, packed(19, rally)}}, 10},
		"比不準時也不收回":  {giants, []gang{{giants, 32, 2000, packed(40, camps[giants].field)}, {0, 32, 1000, packed(19, rally)}}, 40},
		"別處的等級差太多":  {ants, []gang{{ants, 32, 2000, packed(10, camps[ants].field)}, {0, 25, 1000, packed(40, rally)}}, 10},
		"賺的是別處的一半":  {giants, []gang{{giants, 32, 500, packed(40, camps[giants].field)}, village}, 34},
		"一直倒下":      {giants, []gang{{giants, 32, -500, packed(40, camps[giants].field)}, village}, 34},
		"人還沒有走完":    {giants, []gang{{giants, 32, 500, packed(41, camps[giants].field)}, village}, 40},
		"本來就只開兩隊的":  {ants, []gang{{ants, 32, 100, packed(10, camps[ants].field)}, village}, 10},
		"別處的人都在扣經驗": {ants, []gang{{ants, 32, 1, packed(10, camps[ants].field)}, {0, 32, -1000, packed(40, rally)}}, 15},
	} {
		t.Run(name, func(t *testing.T) {
			c, turn := seatedCrew(t)
			turn(tt.gangs...)
			if n := c.seats.at(tt.pit); n != camps[tt.pit].room {
				t.Fatalf("還沒有比較過就改成 %d 個位子", n)
			}
			if turn(tt.gangs...); c.seats.at(tt.pit) != tt.want {
				t.Errorf("應該開 %d 個位子，卻是 %d 個", tt.want, c.seats.at(tt.pit))
			}
		})
	}
}

// 怪物的出生點都有人看著就不會重生：賺得再多，也不能再派人去；一直倒下的時候更不能。
func TestSeatsShrinkWhenEverySpawnIsWatched(t *testing.T) {
	for _, gain := range []int64{5000, -5000} {
		testCrowdedPit(t, gain)
	}
}

func testCrowdedPit(t *testing.T, gain int64) {
	t.Helper()
	pit := pitOn(t, 307)
	c, turn := seatedCrew(t)
	var everywhere []place
	for _, s := range c.book.spots {
		if s.mapID == 307 {
			for _, at := range s.floor {
				everywhere = append(everywhere, place{307, at})
			}
		}
	}
	spread := make([]place, camps[pit].room) // 平均散在整張圖
	for i := range spread {
		spread[i] = everywhere[i*len(everywhere)/len(spread)]
	}
	village, passers := gang{0, 25, 1000, packed(40, rally)}, gang{0, 12, 0, everywhere} // 等級差很多的不比，但一樣會看著怪物
	for range 2 {
		turn(gang{pit, 25, gain, spread}, village, passers)
	}
	if n := c.seats.at(pit); n != camps[pit].room-camps[pit].room/seatStep {
		t.Errorf("整層都被看著、每人賺 %d，應該收回六分之一的位子，卻是 %d 個", gain, n)
	}
}

// 人少的地方看一次不準，累積夠多人比過才增減。
func TestSmallPitsNeedMoreRounds(t *testing.T) {
	ants := pitOn(t, 47)
	village := gang{0, 32, 1000, packed(40, rally)}
	c, turn := seatedCrew(t)
	c.seats.room, c.seats.crops = map[int]int{ants: 8}, map[int]crop{}
	for i, want := range []int{8, 8, 13} { // 第一次只記下大家的經驗
		if turn(gang{ants, 32, 3000, packed(8, camps[ants].field)}, village); c.seats.at(ants) != want {
			t.Errorf("比了 %d 次，每次 8 個人，應該開 %d 個位子，卻是 %d 個", i, want, c.seats.at(ants))
		}
	}
	c, turn = seatedCrew(t)
	c.seats.room, c.seats.crops = map[int]int{ants: 5}, map[int]crop{}
	for range 8 {
		if turn(gang{ants, 32, 3000, packed(5, camps[ants].field)}, village); c.seats.at(ants) != 5 {
			t.Fatalf("一直只有 5 個人，數字不準，卻改成 %d 個位子", c.seats.at(ants))
		}
	}
}

// 十分鐘才比較一次；中間統計再多次也不動。
func TestSeatsAreReviewedNowAndThen(t *testing.T) {
	ants := pitOn(t, 47)
	c, turn := seatedCrew(t)
	for range 2 {
		turn(gang{ants, 32, 3000, packed(10, camps[ants].field)}, gang{0, 32, 1000, packed(40, rally)})
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	last := c.seats.since
	for who, home := range c.lodgings {
		if p := c.posts[who]; home.camp == ants {
			p.exp -= 1_000_000
			c.posts[who] = p
		}
	}
	for _, after := range []time.Duration{time.Second, gaugeRound - time.Second} {
		if c.lastCount = nil; c.count(last.Add(after)) == nil || c.seats.since != last || c.seats.at(ants) != 15 {
			t.Errorf("才過 %v 就重新比較了：%d 個位子", after, c.seats.at(ants))
		}
	}
	if c.lastCount = nil; c.count(last.Add(gaugeRound)) == nil || c.seats.since == last {
		t.Error("過了十分鐘要重新比較")
	}
}

// 位子最多開到三倍，最少留一半；一時的運氣不算數。
func TestSeatsHaveLimits(t *testing.T) {
	ants, giants := pitOn(t, 47), titled(t, "奇岩東邊的野外")
	village := gang{0, 32, 1000, packed(40, rally)}
	c, turn := seatedCrew(t)
	for _, want := range []int{10, 15, 20, 25, 30, 30} {
		if turn(gang{ants, 32, 3000, packed(c.seats.at(ants), camps[ants].field)}, village); c.seats.at(ants) != want {
			t.Errorf("一直都很好，應該開 %d 個位子，卻是 %d 個", want, c.seats.at(ants))
		}
	}
	if turn(gang{ants, 32, 0, packed(30, camps[ants].field)}, village); c.seats.at(ants) != 30 {
		t.Errorf("只有一次運氣不好，不該收成 %d 個", c.seats.at(ants))
	}

	c, turn = seatedCrew(t)
	for _, want := range []int{40, 34, 29, 24, 20, 20} {
		if turn(gang{giants, 32, 100, packed(c.seats.at(giants), camps[giants].field)}, village); c.seats.at(giants) != want {
			t.Errorf("一直都不好，應該留 %d 個位子，卻是 %d 個", want, c.seats.at(giants))
		}
	}
}

// 這一輪才搬來的、剛上線還不知道經驗的、下線的，都不拿來比。
func TestSeatsIgnoreNewcomers(t *testing.T) {
	ants := pitOn(t, 47)
	village := gang{0, 32, 1000, packed(40, rally)}
	c, turn := seatedCrew(t)
	turn(gang{0, 32, 0, packed(10, camps[ants].field)}, village)
	if turn(gang{ants, 32, 5000, packed(10, camps[ants].field)}, village); c.seats.at(ants) != 10 {
		t.Errorf("剛搬來的人在別處賺的也算進去了：%d 個位子", c.seats.at(ants))
	}

	c, turn = seatedCrew(t)
	turn(gang{ants, 32, 0, packed(10, camps[ants].field)}, village)
	if turn(gang{0, 32, 5000, packed(10, rally)}, village, gang{ants, 32, 0, packed(10, camps[ants].field)}); c.seats.at(ants) != 10 {
		t.Errorf("已經搬走的人在別處賺的也算進去了：%d 個位子", c.seats.at(ants))
	}

	c, turn = seatedCrew(t)
	turn(gang{ants, 32, 0, packed(10, camps[ants].field)}, village)
	c.mu.Lock()
	for who, was := range c.seats.start {
		if was.camp == ants {
			delete(c.seats.start, who) // 剛上線時經驗是 0，不會記
		}
	}
	c.mu.Unlock()
	if turn(gang{ants, 32, 5000, packed(10, camps[ants].field)}, village); c.seats.at(ants) != 10 {
		t.Errorf("沒有人可以比，卻開了 %d 個位子", c.seats.at(ants))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.posts["0群0"] = post{level: 32}
	c.seats.since = time.Time{}
	c.measurePits(c.lastCount, time.Now())
	if _, known := c.seats.start["0群0"]; known {
		t.Error("剛上線時經驗是 0，記下來的話等一下會以為一次賺了幾百萬")
	}
}

// 看得到的範圍是橫直加起來 18 格；別張地圖的、已經下線的不算。
func TestWatchedShare(t *testing.T) {
	pit := pitOn(t, 307)
	c, _ := seatedCrew(t)
	total, home := 0.0, spot{}
	for _, s := range c.book.spots {
		if s.mapID == 307 {
			total += s.herd()
			if s.herd() > home.herd() {
				home = s
			}
		}
	}
	middle := point{home.at.x + blockSize/2, home.at.y + blockSize/2}
	for name, tt := range map[string]struct {
		at   place
		gone bool
		want float64 // 那一區的幾成
	}{
		"站在正中間":     {place{307, middle}, false, 4.0 / 16},
		"站在一格旁邊":    {place{307, point{home.at.x + 15, home.at.y + 15}}, false, 5.0 / 16},
		"在別張地圖的同一格": {place{308, middle}, false, 0},
		"已經下線了":     {place{307, middle}, true, 0},
	} {
		c.posts = map[string]post{"甲": {mapID: tt.at.mapID, at: tt.at.at}}
		if c.members = map[string]*companion{"甲": {}}; tt.gone {
			clear(c.members)
		}
		c.mu.Lock()
		got := c.watched()[pit]
		c.mu.Unlock()
		if want := tt.want * home.herd() / total; math.Abs(got-want) > 1e-9 {
			t.Errorf("%s：%.4f 的怪物有人看著，應該是 %.4f", name, got, want)
		}
	}
}

// 村莊附近只看走得到的那一圈，幾百格外有沒有人看著不算。
func TestWatchedShareAroundVillages(t *testing.T) {
	c, _ := seatedCrew(t)
	for _, tt := range []struct {
		from, to int32 // 站在離村莊這麼遠的怪物旁邊
		want     bool
	}{{0, 160, true}, {240, 800, false}} {
		i := slices.IndexFunc(c.book.spots, func(s spot) bool {
			gap := s.at.distance(camps[0].at)
			return s.mapID == camps[0].mapID && len(s.floor) > 0 && s.herd() > 0 && gap >= tt.from && gap < tt.to
		})
		if i < 0 {
			t.Fatalf("離村莊 %d～%d 格沒有怪物", tt.from, tt.to)
		}
		at := c.book.spots[i].floor[0]
		c.members, c.posts = map[string]*companion{"甲": {}}, map[string]post{"甲": {mapID: camps[0].mapID, at: at}}
		c.mu.Lock()
		if got := c.watched()[0]; got > 0 != tt.want {
			t.Errorf("站在 %v，村莊附近有 %.4f 的怪物有人看著", at, got)
		}
		c.mu.Unlock()
	}
}

// 位子多開了就收得下更多人；收回以後，住太多的由隊長帶頭離開，隊員與正在外面的不自己走。
func TestPitsFollowTheSeats(t *testing.T) {
	ants := pitOn(t, 47)
	now := time.Now()
	c := &crew{members: map[string]*companion{}, posts: map[string]post{}, lodgings: map[string]lodging{}}
	arrive := func(name string, home int, since time.Time, at place) int {
		c.members[name] = &companion{}
		c.posts[name] = post{mapID: at.mapID, at: at.at, level: 30, hp: 100, squad: true, when: now, class: classKnight}
		c.lodgings[name], c.lastCount = lodging{home, since}, nil
		return c.settle(name, now)
	}
	long := now.Add(-campStay)
	for i := range 12 {
		arrive(fmt.Sprintf("先來%d", i), ants, now, rally)
	}
	c.sorties = map[string]time.Time{"隊長": now, "隊員": now, "剛來": now, "在外面": now}
	stays := func(name string, since time.Time, at place) bool { return arrive(name, ants, since, at) == ants }
	if c.seats.room = map[int]int{ants: 13}; !stays("隊長", long, rally) {
		t.Error("剛好 13 個人住 13 個位子，不用走")
	}
	c.seats.room[ants] = 12
	c.follow("隊員", "隊長", now)
	if !stays("隊員", long, rally) {
		t.Error("隊員跟著隊長，不自己先走")
	}
	if !stays("剛來", now, rally) {
		t.Error("剛搬來的先試一陣子")
	}
	if !stays("在外面", long, camps[ants].field) {
		t.Error("還在外面練功，回到村裡再說")
	}
	if got := arrive("隊長", ants, long, rally); got == ants || !camps[got].deep() {
		t.Errorf("位子收回了，隊長要帶頭去別的練功地點，不用更難的，卻是第 %d 個基地", got)
	}

	for i, k := range camps { // 別的地方都滿了，只有這裡還有人
		if k.deep() && i != ants {
			c.seats.room[i] = 0
		}
	}
	c.lodgings["補位"], c.members["補位"], c.posts["補位"] = lodging{ants, now}, &companion{}, post{level: 30, when: now}
	if got := arrive("隊長", ants, long, rally); camps[got].deep() {
		t.Errorf("位子收回了，別的練功地點也都滿了，要先回村莊附近練，卻是第 %d 個基地", got)
	}

	c.lodgings, c.squads, c.lastCount = map[string]lodging{}, nil, nil
	c.seats.room[ants] = 30
	for i := range 40 {
		arrive(fmt.Sprintf("後來%d", i), 0, long, rally)
	}
	c.lastCount = nil
	if n := c.count(now).lodged[ants]; n != 30 {
		t.Errorf("開了 30 個位子，去了 %d 個人", n)
	}

	nest := pitOn(t, 48) // 開 10 個位子的來了 6 個人，開 30 個的來了 12 個人：後面的比較空
	c.lodgings = map[string]lodging{}
	c.seats.room[nest] = 10
	for i := range 18 {
		arrive(fmt.Sprintf("各半%d", i), []int{ants, nest}[i%3/2], now, rally)
	}
	if got := arrive("最後", 0, long, rally); got != ants {
		t.Errorf("要照現在開的位子看哪裡比較空，卻去了第 %d 個基地", got)
	}
}

// 一小時倒下幾次就先不去，也照現在開的位子算：去的人變多，倒下的次數本來就會跟著多。
func TestDeadlyPitsScaleWithSeats(t *testing.T) {
	team, now := delvers(t, classElf, classDragonKnight)
	captain := team[0]
	c, pit := captain.crew, captain.camp
	c.seats.room = map[int]int{pit: 7}
	captain.delving = true
	for i := range 7 {
		if c.graves.shuns(pit, now) {
			t.Fatalf("開 7 個位子，才倒下 %d 次就不去了", i)
		}
		captain.learnDeath(now)
	}
	if !c.graves.shuns(pit, now) {
		t.Error("倒下的次數和位子一樣多了，還要再去")
	}
}

// 每一區挑來看的格子都要是走得到的地方。
func TestSpotFloorsAreWalkable(t *testing.T) {
	b := trainee(t, classKnight, 20)
	b.onTerrain(t)
	spots, _ := spotsOf(b.crew.book.grounds, b.crew.maps.IsPassablePoint)
	bare := 0
	for _, s := range spots {
		if len(s.floor) == 0 {
			bare++
		}
		for _, at := range s.floor {
			if at.x/blockSize*blockSize != s.at.x || at.y/blockSize*blockSize != s.at.y {
				t.Fatalf("%v 不在這一區 %v 裡面", at, s.at)
			}
			if !b.crew.maps.IsPassablePoint(s.mapID, at.x, at.y) {
				t.Fatalf("圖 %d 的 %v 是牆", s.mapID, at)
			}
		}
	}
	if n := len(spots); n < 1000 || bare > n/5 {
		t.Errorf("%d 區裡有 %d 區一格都挑不到", n, bare)
	}
}

// 調整好的位子要存起來，重新上線時接著用；太多、太少或已經沒有的基地不算。
func TestSeatsSurviveRestart(t *testing.T) {
	path := seatsPath(filepath.Join(t.TempDir(), "notes.json"))
	giants := titled(t, "巨人出沒的野外")
	var s seating
	if err := s.open(path); err != nil || s.at(giants) != camps[giants].room {
		t.Fatalf("還沒有存檔時照原本的：%d 個，%v", s.at(giants), err)
	}
	s.room[giants] = camps[giants].room * 2
	s.save()
	var again seating
	if err := again.open(path); err != nil || again.at(giants) != camps[giants].room*2 || len(again.room) != 1 {
		t.Errorf("存了 %d 個，讀回 %v，%v", camps[giants].room*2, again.room, err)
	}
	least, most := roomWithin(giants)
	for saved, want := range map[int]int{0: least, 100000: most} {
		raw, _ := json.Marshal(map[string]int{seatKey(camps[giants]): saved, "已經沒有的基地": 50})
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := again.open(path); err != nil || again.at(giants) != want || len(again.room) != 1 {
			t.Errorf("存的是 %d，讀回 %v，應該是 %d，%v", saved, again.room, want, err)
		}
	}
	seen := map[string]int{}
	for _, i := range pitOrder {
		if old, dup := seen[seatKey(camps[i])]; dup {
			t.Errorf("第 %d 個和第 %d 個基地用同一個名稱：%s", i, old, seatKey(camps[i]))
		}
		seen[seatKey(camps[i])] = i
	}
	if err := os.WriteFile(path, []byte("壞掉"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := again.open(path); err == nil {
		t.Error("檔案壞了要說")
	}
}

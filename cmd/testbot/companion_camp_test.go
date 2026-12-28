package main

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestCrewSpreadsOverCamps(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	c := b.crew
	c.posts, c.members = map[string]post{}, map[string]*companion{}
	arrive := func(name string, level byte, at point) int {
		c.members[name] = b
		c.posts[name] = post{mapID: 4, at: at, level: level, hp: 100, squad: true, when: now}
		return c.settle(name, now)
	}
	c.idled = map[string]time.Time{"老手": now.Add(time.Hour), "在肯特": now.Add(time.Hour), "隊長": now.Add(time.Hour), "隊員": now.Add(time.Hour)} // 不去地下
	count := make([]int, len(camps))
	for i := range 100 {
		count[arrive(fmt.Sprintf("新手%d", i), 13, rally.at)]++
	}
	for i, n := range count {
		if !camps[i].takes(13) && n > 0 || n > camps[i].room {
			t.Errorf("第 %d 個基地去了 %d 個 13 級的，位子有 %d 個", i, n, camps[i].room)
		}
	}
	if got := arrive("老手", 23, rally.at); got != 3 {
		t.Errorf("23 級的去了第 %d 個基地", got)
	}

	// 已經在別的基地附近的人留在那裡；剛登入還不知道位置時先不決定
	c.lodgings = nil
	if arrive("在肯特", 14, point{}); len(c.lodgings) != 0 {
		t.Error("還不知道自己在哪裡就決定基地")
	}
	if got := arrive("在肯特", 14, camps[1].at); got != 1 {
		t.Errorf("人在肯特，卻要去第 %d 個基地", got)
	}

	// 隊員跟著隊長搬；有隊員等級不夠時整隊都不搬，剛到的也不馬上搬
	c.lodgings = map[string]lodging{"隊長": {0, now.Add(-campStay)}, "隊員": {0, now.Add(-campStay)}}
	c.follow("隊員", "隊長", now)
	arrive("隊員", 16, rally.at)
	stay := arrive("隊長", 19, rally.at)
	if !camps[stay].takes(16) {
		t.Errorf("隊員才 16 級，整隊卻搬去第 %d 個基地", stay)
	}
	arrive("隊員", 22, rally.at)
	if got := arrive("隊長", 19, rally.at); got != stay {
		t.Error("剛決定住哪裡，不該又搬家")
	}
	c.lodgings["隊長"] = lodging{0, now.Add(-campStay)}
	if got := arrive("隊長", 23, rally.at); got == 0 || c.settle("隊員", now) != got {
		t.Errorf("整隊都夠強了：隊長去第 %d 個基地，隊員去第 %d 個", got, c.settle("隊員", now))
	}
}

// 威頓村莊旁邊只有很差的練功點。遠處好很多時要直接過去，不要在附近空繞。
func TestLeavesPoorGroundForMuchBetter(t *testing.T) {
	b, _ := squadOf(t)
	b.crew.cfg.goal = 45
	b.level, b.hp, b.maxHP, b.ac, b.haste = 36, 560, 560, -9, 1
	b.give(t, 910, 147, 1, " ($9)") // 象牙塔斧頭
	b.give(t, 911, healPotionID, 40, " (40)")
	b.camp, b.mapID, b.at = 4, 4, point{33760, 32500}
	b.nextTrip = time.Now().Add(time.Hour)

	now := time.Now()
	b.nextPeek = now.Add(time.Minute)
	if !b.seekGround(now) || b.at.distance(b.trip.at) > nearby+blockSize {
		t.Fatalf("剛比較過，應該先在附近練，卻要去 %+v", b.trip.place)
	}
	went := false
	for i := 0; i < 20 && !went; i++ { // 分數有一成半的運氣，站的地方也是隨機挑的，偶爾會看不出差多少
		b.trip, b.nextPeek = journey{}, time.Time{}
		went = b.seekGround(now) && b.at.distance(b.trip.at) > nearby
		if !now.Before(b.nextPeek) {
			t.Fatal("不要每次都把整張地圖算一遍")
		}
	}
	if !went {
		t.Errorf("遠處好很多，卻要去 %+v（%.1f 分）", b.trip.place, b.trip.score)
	}
	b.trip, b.nextPeek, b.hp = journey{}, time.Time{}, 200
	if b.seekGround(now) && b.at.distance(b.trip.at) > nearby+blockSize {
		t.Error("血不夠時不要出遠門")
	}
}

// 分到別的村莊時，要搭傳送過去，不是一個人走過去；到了以後在那附近練功。
func TestTeleportsToAssignedCamp(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	b.give(t, 950, adenaID, 10000, " (10000)")
	for i := range camps {
		if camps[i].place == rally || i == islandCamp || camps[i].from == strongFrom {
			continue
		}
		b.camp, b.at, b.trip = i, rally.at, journey{}
		if !b.astray() {
			t.Fatalf("第 %d 個基地離銀騎士村太近，分不開", i)
		}
		if !b.seekGround(now) || b.trip.place != camps[i].place || len(b.trip.legs) != 1 {
			t.Errorf("去第 %d 個基地的走法是 %+v", i, b.trip)
		}
		b.at, b.trip = camps[i].at, journey{}
		if b.astray() || !b.scrollsHome() {
			t.Errorf("在第 %d 個基地用回家卷軸回不來", i)
		}
		if len(b.crew.book.pawn[i]) == 0 {
			t.Errorf("第 %d 個基地沒有收購東西的商人", i)
		}
	}
	b.camp, b.at, b.trip = 1, camps[1].at, journey{}
	b.hp, b.maxHP, b.ac = 700, 700, -20 // 一個人也打得贏
	if trip, ok := b.huntTrip(false, now); !ok || camps[1].at.distance(trip.at) > squadReach+blockSize {
		t.Errorf("在肯特練功卻要去 %+v", trip.place)
	}
}

// 沒錢搬家的人先在附近的基地練功存錢，不要付不起傳送費又一直想跟著隊長走。
func TestStaysNearbyWhenBroke(t *testing.T) {
	b, mate := squadOf(t)
	now := time.Now()
	c := b.crew
	c.follow(mate.charName, b.charName, now)
	c.lodgings = map[string]lodging{b.charName: {1, now}, mate.charName: {1, now}}
	mate.camp = 1
	settle := func() int {
		mate.report(now)
		return c.settle(mate.charName, now)
	}
	if got := settle(); got != 0 || c.squads[mate.charName].captain != "" {
		t.Errorf("人在銀騎士村又沒錢，卻要去第 %d 個基地，隊長是 %q", got, c.squads[mate.charName].captain)
	}
	mate.camp = 0
	if got := settle(); got != 0 {
		t.Errorf("已經在附近的基地練功，卻要去第 %d 個", got)
	}

	mate.give(t, 960, adenaID, movingGold, fmt.Sprintf(" (%d)", movingGold))
	c.lodgings[mate.charName], c.squads[mate.charName] = lodging{1, now}, member{captain: b.charName, when: now}
	if got := settle(); got != 1 {
		t.Errorf("有錢了，應該跟著隊長去肯特，卻去第 %d 個基地", got)
	}
	mate.camp, mate.trip = 1, journey{}
	if trip, ok := mate.tripTo(mate.base(), squadBand, whyHunt, now); !ok || len(trip.legs) == 0 {
		t.Errorf("付得起傳送費就該搭傳送：%+v", trip)
	}
	if mate.tooFar(journey{place: camps[1].place}, now); !mate.broke(now) {
		t.Error("只能用走的，應該先不搬家")
	}
	if mate.at = (point{33300, 32000}); mate.tooFar(journey{place: camps[1].place}, now) {
		t.Error("附近沒有別的基地，走路也要去")
	}
}

// 太強了就該離開說話之島：錢留著付船費，夠了就走，不夠就先在島上練。
func TestSavesForLeavingIsland(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	b.class, b.level, b.exp, b.weaned, b.mapID, b.at = classKnight, isleTop+1, 100000, true, camps[islandCamp].mapID, camps[islandCamp].at
	b.give(t, 970, adenaID, sailGold-1, fmt.Sprintf(" (%d)", sailGold-1))
	b.report(now)
	if got := b.crew.settle(b.charName, now); got != islandCamp {
		t.Errorf("付不起船費，應該先在島上練，卻要去第 %d 個基地", got)
	}
	b.give(t, 971, adenaID, 1, " (1)")
	b.report(now)
	b.camp = b.crew.settle(b.charName, now)
	if b.camp == islandCamp {
		t.Fatal("錢夠了，應該離開說話之島")
	}
	if n := b.wanted(healPotionID, b.crew.book.merchants[0].shop); n != 0 {
		t.Errorf("還沒離開島上，不該花錢買 %d 瓶水", n)
	}
	if trip, ok := b.tripTo(b.base(), squadBand, whyHunt, now); !ok || len(trip.legs) == 0 || trip.legs[0].price > sailGold {
		t.Errorf("應該搭傳送去大陸：%+v", trip)
	}
}

// 說話之島擠滿以後，新手分散到大陸給新手的基地；人越多每個地方一起放大，不要全部留在島上。
func TestIslandOverflowsToMainland(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	c, island := b.crew, camps[islandCamp]
	c.posts, c.members = map[string]post{}, map[string]*companion{}
	arrive := func(name string, level byte) int {
		c.members[name] = b
		c.posts[name] = post{mapID: island.mapID, at: island.at, level: level, hp: 100, squad: true, when: now}
		return c.settle(name, now)
	}
	count := make([]int, len(camps))
	const people = 2400
	for i := range people {
		level := leaveLevel + byte(i%6)
		home := arrive(fmt.Sprintf("新手%d", i), level)
		if count[home]++; !camps[home].takes(level) {
			t.Fatalf("%d 級的去了第 %d 個基地", level, home)
		}
	}
	crowded := c.crowding()
	for i, k := range camps {
		if !k.young() {
			if count[i] != 0 {
				t.Errorf("第 %d 個基地是給大人的，卻去了 %d 個新手", i, count[i])
			}
			continue
		}
		if n := count[i]; n > k.holds(crowded) || n < k.holds(crowded)/2 {
			t.Errorf("第 %d 個基地去了 %d 個，現在可以住 %d 個", i, n, k.holds(crowded))
		}
		if !b.crew.maps.IsPassablePoint(k.mapID, k.at.x, k.at.y) {
			t.Errorf("第 %d 個基地的集合點站不了人", i)
		}
	}
	if count[islandCamp] > people*6/10 {
		t.Errorf("還有 %d 個留在島上", count[islandCamp])
	}

	// 分到古魯丁的可以搭船，留在島上的不行
	b.weaned, b.level, b.exp, b.mapID, b.at = true, 8, 5000, island.mapID, island.at
	b.give(t, 950, adenaID, 1000, " (1000)")
	b.camp = 7
	if trip, ok := b.tripTo(b.base(), squadBand, whyHunt, now); !b.islanded() || !ok || len(trip.legs) == 0 {
		t.Errorf("分到古魯丁卻去不了：%+v", trip)
	}
	b.camp = islandCamp
	if _, ok := b.tripTo(camps[7].place, squadBand, whyHunt, now); b.islanded() || ok {
		t.Error("基地在島上，不要自己跑去大陸")
	}
}

// 燃柳村外都是會叫同伴的妖魔，低等的隊伍走不出村子，只收 17 級以上的；附近買得到水，也找得到怪打。
func TestWillowCamp(t *testing.T) {
	now := time.Now()
	willow := slices.IndexFunc(camps, func(c camp) bool { return c.place == place{4, point{32745, 32445}} })
	if willow < 0 || !slices.Contains(campOrder, willow) || camps[willow].takes(leaveLevel) || camps[willow].takes(16) || !camps[willow].takes(17) {
		t.Fatal("燃柳村只收 17 級以上的")
	}
	if i := campNear(post{mapID: 4, at: camps[willow].at, level: 10, class: classKnight}); i >= 0 {
		t.Errorf("10 級的在燃柳村應該去別的地方，不是留在第 %d 個基地", i)
	}
	b := fighter(t, 17, 300)
	b.onTerrain(t)
	b.mode, b.camp, b.mapID, b.at = modeFree, willow, 4, camps[willow].at
	if trip, ok := b.huntTrip(true, now); !ok || trip.mapID != 4 || camps[willow].at.distance(trip.at) > squadReach+blockSize {
		t.Errorf("附近應該找得到地方打怪，實際 %+v", trip)
	}
	if !slices.ContainsFunc(b.crew.book.merchants, func(m merchant) bool {
		return m.mapID == 4 && m.at.distance(camps[willow].at) <= villageRange && sells(m.shop, healPotionID)
	}) {
		t.Error("附近要有賣治癒藥水的商人")
	}
}

// 幾百人一起去找同一個傳送師時，旁邊站滿了人就擠不過去。先在島上練功，過一會兒再試，不要一直站在村裡。
func TestHuntsWhileFerryIsJammed(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	ferry := point{32583, 32922}
	b.weaned, b.level, b.exp, b.mapID, b.at = true, 7, 3000, camps[islandCamp].mapID, point{32595, 32915}
	b.give(t, 950, adenaID, 3000, " (3000)")
	b.report(now)
	b.camp = b.crew.settle(b.charName, now)
	b.crew.lodgings[b.charName] = lodging{12, now} // 分到銀騎士村
	b.camp = 12
	b.actors[700] = actor{at: ferry, name: "$829"}
	b.noWay[place{b.mapID, point{32577, 32957}}] = now.Add(time.Hour) // 去燃柳村的另一個傳送師也過不去
	id := int32(1000)
	for x := ferry.x - dealRange - 1; x <= ferry.x+dealRange+1; x++ {
		for y := ferry.y - dealRange - 1; y <= ferry.y+dealRange+1; y++ {
			if at := (point{x, y}); at != ferry && at != b.at {
				b.actors[id] = actor{at: at, player: true, name: fmt.Sprintf("路人%d", id), hp: 100}
				id++
			}
		}
	}
	if !b.seekGround(now) || len(b.trip.legs) == 0 {
		t.Fatalf("應該去搭船，實際 %+v", b.trip)
	}
	for range 100 {
		now = now.Add(time.Second)
		if _, _, ok := b.travel(now); !ok {
			break
		}
	}
	if wait := b.noWay[place{b.mapID, ferry}].Sub(now); b.trip.why != "" || wait <= 0 || wait > 2*jamFor {
		t.Fatalf("只是人太多，過 %v 才再試太久了", wait)
	}
	b.seekGround(now)
	b.report(now)
	if b.camp = b.crew.settle(b.charName, now); b.camp != islandCamp || !b.squadding() {
		t.Fatalf("擠不過去時先在島上練功，卻要去第 %d 個基地", b.camp)
	}
	if b.trip = (journey{}); !b.seekGround(now) || b.trip.mapID != b.mapID || b.trip.spot < 0 {
		t.Errorf("應該在島上找地方打怪，實際 %+v", b.trip)
	}

	// 人散了以後再去搭船
	for i := range id {
		delete(b.actors, i+1000)
	}
	b.actors[700] = actor{at: ferry, name: "$829"}
	for name, p := range b.crew.posts { // 島上還是很擠
		p.when = now.Add(2 * sailAgain)
		b.crew.posts[name] = p
	}
	now = now.Add(2 * sailAgain)
	for i := range camps[islandCamp].room {
		who := fmt.Sprintf("島民%d", i)
		b.crew.members[who] = b
		b.crew.posts[who] = post{mapID: b.mapID, at: b.at, level: 6, hp: 100, squad: true, when: now}
		b.crew.lodgings[who] = lodging{islandCamp, now}
	}
	b.trip = journey{}
	b.report(now)
	if b.camp = b.crew.settle(b.charName, now); camps[b.camp].mapID != rally.mapID {
		t.Fatalf("可以走了，應該去大陸，卻是第 %d 個基地", b.camp)
	}
	if !b.seekGround(now) || len(b.trip.legs) == 0 {
		t.Errorf("人散了就去搭船，實際 %+v", b.trip)
	}
}

// 在大陸倒下掉到 10 級時，不要馬上離開隊伍一個人練。
func TestKeepsSquadAfterLosingLevel(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	c := b.crew
	c.posts = map[string]post{
		"隊長": {mapID: 4, at: rally.at, level: 12, hp: 100, squad: true, when: now},
		"隊員": {mapID: 4, at: rally.at, level: sailLevel - 1, hp: 100, squad: true, when: now},
	}
	c.lodgings = map[string]lodging{"隊長": {0, now}, "隊員": {0, now}}
	c.follow("隊員", "隊長", now)
	if got := c.settle("隊員", now); got != 0 || c.squads["隊員"].captain != "隊長" {
		t.Errorf("掉了一級就去第 %d 個基地，隊伍剩下 %v", got, c.squads)
	}
	p := c.posts["隊員"]
	p.level = sailLevel - 2
	c.posts["隊員"] = p
	if got := c.settle("隊員", now); !camps[got].takes(p.level) || len(c.squads) != 0 {
		t.Errorf("掉到 9 級太危險，應該換到適合的地方，卻去第 %d 個基地", got)
	}
}

// 地監給 8 到 12 級的人：滿了由等級低的先走，有空位時已經在外面的 9 級以上會回來。
func TestComesBackToValleyCave(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	c := b.crew
	c.posts, c.members = map[string]post{}, map[string]*companion{}
	put := func(name string, p post) {
		p.hp, p.when = 100, now
		c.members[name], c.posts[name] = b, p
	}
	stock := func(passes int32) map[int32]int32 { return map[int32]int32{valleyScrollID: passes} }
	cave := post{mapID: valleyCave, at: point{32800, 32800}, level: 10, stock: stock(1)}
	for i := range caveRoom - 1 {
		put(fmt.Sprintf("地監%02d", i), cave)
	}
	away := post{mapID: 4, at: rally.at, level: 9, water: caveWater, stock: stock(cavePasses)}
	for name, edit := range map[string]func(*post){
		"才 8 級": func(p *post) { p.level = caveLevel },
		"卷軸不夠":  func(p *post) { p.stock = stock(cavePasses - 1) },
		"藥水太少":  func(p *post) { p.water = caveWater - 1 },
	} {
		p := away
		edit(&p)
		put(name, p)
		if !c.wean(name, now) {
			t.Errorf("%s，不應該回地監", name)
		}
	}
	put("回來的", away)
	put("晚一步", away)
	if c.wean("回來的", now) || !c.wean("晚一步", now) {
		t.Error("地監只剩一個位子，應該剛好一個人回去")
	}
	if c.wean("回來的", now) {
		t.Error("還在路上，位子就不見了")
	}

	put("剛升級", post{mapID: beginnerMap, at: point{32689, 32842}, level: caveLevel, stock: stock(4)})
	if !c.wean("剛升級", now) || c.wean("地監00", now) {
		t.Error("地監滿了，應該是還沒進去的 8 級離開")
	}
	put("沒卷軸", post{mapID: beginnerMap, at: point{32689, 32842}, level: 9, stock: stock(1)})
	delete(c.posts, "地監01")
	if !c.wean("沒卷軸", now) {
		t.Error("卷軸不夠進地監，不要一直待在地面")
	}
	put("快畢業", post{mapID: beginnerMap, at: point{32689, 32842}, level: tutorBelow - 1, stock: stock(0)})
	if c.wean("快畢業", now) {
		t.Error("12 級的要等修練場管理員送經驗")
	}
}

// 要回地監的先離開原本的隊伍，再用卷軸回去。
func TestLeavesSquadForValleyCave(t *testing.T) {
	captain, b := squadOf(t)
	now := time.Now()
	c := b.crew
	c.posts = map[string]post{}
	for _, m := range []*companion{captain, b} {
		m.level, m.exp, m.weaned = 9, 9000, true
		m.report(now)
	}
	b.march(now)
	captain.report(now)
	b.march(now.Add(3 * time.Second))
	if b.captain == "" {
		t.Fatal("一開始應該跟著隊長")
	}
	b.give(t, 960, valleyScrollID, cavePasses, fmt.Sprintf(" (%d)", cavePasses))
	b.give(t, 961, healPotionID, caveWater, fmt.Sprintf(" (%d)", caveWater))
	b.partyAt = now.Add(5 * time.Second)
	b.report(now.Add(5 * time.Second))
	b.march(now.Add(6 * time.Second))
	if b.captain != "" || b.weaned || b.squadding() || !b.partyAt.IsZero() {
		t.Errorf("還跟著 %q，沒有離開隊伍", b.captain)
	}
	if pkt := b.resupply(now.Add(7 * time.Second)); pkt == nil || used(pkt) != 960 {
		t.Error("應該用卷軸回隱藏之谷")
	}
}

// 新手區太擠時，5 級以上的由等級高的先去說話之島，到 13 級再去大陸。
func TestCrowdedValleySendsStrongerOnesAway(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	c := b.crew
	c.posts, c.members = map[string]post{}, map[string]*companion{}
	for i := range valleyRoom + 10 {
		name := fmt.Sprintf("新手%02d", i)
		c.members[name] = b
		c.posts[name] = post{mapID: beginnerMap, at: point{32689, 32842}, level: byte(4 + i%4), hp: 100, when: now}
	}
	left := 0
	for name, p := range c.posts {
		if !c.wean(name, now) {
			continue
		}
		left++
		if p.level != 7 {
			t.Errorf("還有 7 級的，卻讓 %d 級的先走", p.level)
		}
	}
	if left != 10 {
		t.Errorf("多了 10 個人，卻走了 %d 個", left)
	}

	b.weaned, b.camp, b.level, b.exp, b.mapID, b.at, b.trip = true, islandCamp, 7, 2500, beginnerMap, point{32689, 32842}, journey{}
	b.hp, b.maxHP = 200, 200
	if b.squadding() || b.nestling() {
		t.Error("還在隱藏之谷就編隊，或是還想留下來")
	}
	if !b.seekGround(now) || b.trip.place != camps[islandCamp].place || len(b.trip.legs) != 1 || b.trip.legs[0].price != 0 {
		t.Fatalf("去說話之島的走法是 %+v", b.trip)
	}
	b.mapID, b.at, b.trip = 0, camps[islandCamp].at, journey{}
	if !b.squadding() || b.astray() || b.homesick() || !b.scrollsHome() || len(b.crew.book.pawn[islandCamp]) == 0 {
		t.Error("到了說話之島應該編隊練功，用回家卷軸也回得來")
	}

	b.give(t, 950, adenaID, 10000, " (10000)")
	if _, ok := b.tripTo(rally, squadBand, whyShop, now); ok {
		t.Error("不到 11 級就搭船去大陸，會回不來")
	}
	b.level = isleTop + 1
	if _, ok := b.tripTo(rally, squadBand, whyShop, now); !ok {
		t.Error("太強了應該能去大陸")
	}

	// 當隊長的王族升到 11 級就去大陸，隊員留下來
	c.posts = map[string]post{
		"隊長": {mapID: 0, at: b.at, level: 10, hp: 100, squad: true, when: now},
		"隊員": {mapID: 0, at: b.at, level: 9, hp: 100, squad: true, when: now},
	}
	c.members = map[string]*companion{"隊長": b, "隊員": b}
	c.follow("隊員", "隊長", now)
	if c.settle("隊長", now) != islandCamp || c.settle("隊員", now) != islandCamp {
		t.Fatal("10 級以下應該在說話之島")
	}
	c.posts["流落大陸"] = post{mapID: 4, at: rally.at, level: 9, hp: 100, squad: true, when: now}
	if !c.wean("流落大陸", now) {
		t.Error("人已經在大陸，應該去編隊，不是一個人晃")
	}
	if got := c.settle("流落大陸", now); camps[got].mapID != 4 || !camps[got].takes(9) {
		t.Errorf("回不去說話之島，應該去大陸適合 9 級的地方，卻要去第 %d 個基地", got)
	}
	p := c.posts["隊長"]
	p.level = sailLevel
	c.posts["隊長"] = p
	if got := c.settle("隊長", now); camps[got].mapID != 4 || c.settle("隊員", now) != islandCamp || len(c.squads) != 0 {
		t.Errorf("隊長 11 級去第 %d 個基地，隊伍剩下 %v", got, c.squads)
	}
}

func TestCrowdedCampSendsSquadsAway(t *testing.T) {
	now := time.Now()
	c := &crew{members: map[string]*companion{}, posts: map[string]post{}, lodgings: map[string]lodging{}, idled: map[string]time.Time{}}
	const people = 1000 // 大陸的人比全部基地原本的上限多好幾倍，又全部擠在銀騎士村
	for i := range people {
		name := fmt.Sprintf("老手%d", i)
		c.members[name] = &companion{}
		c.posts[name] = post{mapID: rally.mapID, at: rally.at, level: byte(13 + i%12), when: now}
		c.lodgings[name] = lodging{0, now.Add(-campStay)}
		c.idled[name] = now.Add(time.Hour) // 不去地下
	}
	for i := range people {
		c.settle(fmt.Sprintf("老手%d", i), now)
	}
	count, scale := make([]int, len(camps)), c.crowding()
	for name, l := range c.lodgings {
		count[l.camp]++
		if !camps[l.camp].takes(c.posts[name].level) {
			t.Fatalf("%d 級的去了第 %d 個基地", c.posts[name].level, l.camp)
		}
	}
	if scale.grown <= 1 || scale.young != 1 || count[0] > camps[0].holds(scale) {
		t.Errorf("放大 %.1f 倍後最多住 %d 人，銀騎士村卻還有 %d 人", scale.grown, camps[0].holds(scale), count[0])
	}
	for i, k := range camps {
		if k.to == 0 && k.from < strongFrom && !k.deep() && count[i] == 0 {
			t.Errorf("第 %d 個基地沒有人去", i)
		}
	}
}

// 很強的人去遺忘之島與大洞穴練功，不留在大陸搶別人的怪物。
func TestStrongOnesTrainElsewhere(t *testing.T) {
	now := time.Now()
	b := fighter(t, 60, 2300)
	b.onTerrain(t)
	b.ac, b.mr, b.str, b.bag = -119, 120, 33, nil // 換成末日刀
	b.give(t, 951, 60, 1, " ($9)")
	b.bag[0].enchant = 10
	b.give(t, 950, adenaID, 1000000, " (1000000)")
	b.crew.cfg.goal = 70
	c := &crew{members: map[string]*companion{"強": b}, posts: map[string]post{}, lodgings: map[string]lodging{}}
	settle := func(level byte, mapID int16, at point) int {
		delete(c.lodgings, "強")
		c.posts["強"] = post{mapID: mapID, at: at, level: level, when: now}
		return c.settle("強", now)
	}
	island, cavern := camps[9], camps[10]
	if got := settle(60, rally.mapID, rally.at); got != 10 {
		t.Errorf("人在大陸，卻去第 %d 個基地", got)
	}
	if got := settle(60, lostIsland, point{32650, 32700}); got != 9 {
		t.Errorf("人在遺忘之島，卻去第 %d 個基地", got)
	}
	if got := settle(60, cavernMap, cavern.at); got != 10 {
		t.Errorf("人在大洞穴，卻去第 %d 個基地", got)
	}
	fortress := camps[11]
	if got := settle(60, fortressMap, fortress.at); got != 11 {
		t.Errorf("人在狄亞得要塞，卻去第 %d 個基地", got)
	}
	for i := range cavern.room {
		who := fmt.Sprint("路人", i)
		c.members[who], c.lodgings[who] = b, lodging{10, now}
		c.posts[who] = post{mapID: cavernMap, at: cavern.at, level: 60, when: now}
	}
	if got := settle(60, cavernMap, cavern.at); got != 11 {
		t.Errorf("大洞穴滿了，應該去狄亞得要塞，卻去第 %d 個基地", got)
	}
	for _, at := range []post{{mapID: fortressMap, at: fortress.at}, {mapID: cavernMap, at: cavern.at}, {mapID: rally.mapID, at: rally.at}} {
		delete(c.lodgings, "強")
		c.posts["強"] = post{mapID: at.mapID, at: at.at, level: 60, class: classWizard, when: now}
		if got := c.settle("強", now); got == 11 || camps[got].from < strongFrom {
			t.Errorf("法師在地圖 %d，不該去要塞，也不該去一般人的基地，卻去第 %d 個基地", at.mapID, got)
		}
	}
	c.lodgings["強"] = lodging{11, now}
	c.posts["強"] = post{mapID: fortressMap, at: fortress.at, level: 60, class: classWizard, broke: true, when: now} // 剛登入，背包還沒載入
	if got := c.settle("強", now); got == 11 || camps[got].from < strongFrom {
		t.Errorf("法師剛登入時人在要塞，還是要走，卻去第 %d 個基地", got)
	}
	b.mapID, b.at, b.camp = fortressMap, fortress.at, 10
	if trip, ok := b.tripTo(b.base(), squadBand, whySquad, now); !ok || len(trip.legs) == 0 {
		t.Errorf("從要塞回大洞穴的走法是 %+v", trip)
	}
	if got := settle(strongFrom-1, rally.mapID, rally.at); camps[got].from == strongFrom {
		t.Error("等級不夠也去很強的人練功的地方")
	}

	b.mapID, b.at, b.camp = rally.mapID, rally.at, 10
	trip, ok := b.tripTo(b.base(), squadBand, whySquad, now)
	if !ok || len(trip.legs) == 0 || trip.legs[len(trip.legs)-1].toMap != cavernMap {
		t.Fatalf("去大洞穴的走法是 %+v", trip)
	}
	if b.level = strongFrom - 1; b.suitable(trip.legs[len(trip.legs)-1]) {
		t.Error("等級不夠也搭傳送去大洞穴")
	}
	b.level = 60
	for _, home := range []camp{island, cavern, fortress} {
		b.mapID, b.at, b.camp = home.mapID, home.at, slices.IndexFunc(camps, func(k camp) bool { return k.place == home.place })
		if trip, ok := b.huntTrip(true, now); !ok || trip.mapID != home.mapID || len(trip.legs) > 0 {
			t.Errorf("在地圖 %d 練功卻要去 %+v", home.mapID, trip)
		}
	}
	c.posts = map[string]post{
		"強":  {mapID: cavernMap, at: cavern.at, level: 60, hp: 100, life: eliteLife, squad: true, camp: 10, when: now},
		"強二": {mapID: cavernMap, at: cavern.at, level: 60, hp: 100, life: eliteLife, squad: true, camp: 10, when: now},
	}
	c.members["強二"] = b
	if captain, _ := c.enlist("強", now); captain != "" {
		t.Errorf("自己就打得贏，卻要跟著 %s", captain)
	}
	if b.mapID, b.at, b.camp = lostIsland, island.at, 9; !b.scrollsHome() {
		t.Error("在遺忘之島用回家卷軸，應該還在島上")
	}
}

// 練到 20 級的人不要被隊裡等級低的拖住：自己離隊去怪物比較強的基地。
func TestOutgrowsLowCamp(t *testing.T) {
	now := time.Now()
	for name, tt := range map[string]struct {
		level byte
		gold  int32
		stay  time.Duration
		full  bool
		moves bool
	}{
		"隊長帶著等級低的": {21, 5000, campStay + time.Minute, false, true},
		"等級還不夠":    {19, 5000, campStay + time.Minute, false, false},
		"付不起傳送費":   {21, 100, campStay + time.Minute, false, false},
		"剛搬來":      {21, 5000, time.Minute, false, false},
		"那邊都滿了":    {21, 5000, campStay + time.Minute, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			captain, archer := squadOf(t)
			captain.level, archer.level = tt.level, 17
			captain.give(t, 950, adenaID, tt.gold, "")
			c := captain.crew
			captain.report(now)
			archer.report(now)
			c.lodgings = map[string]lodging{captain.charName: {0, now.Add(-tt.stay)}, archer.charName: {0, now.Add(-tt.stay)}}
			c.follow(archer.charName, captain.charName, now)
			c.idled = map[string]time.Time{captain.charName: now.Add(time.Hour)} // 不去地下
			for i, k := range camps {
				for n := 0; tt.full && k.from >= riseFrom && n < k.room; n++ {
					who := fmt.Sprintf("住客%d之%d", i, n)
					c.members[who], c.lodgings[who] = &companion{}, lodging{i, now}
					c.posts[who] = post{mapID: k.mapID, at: k.at, level: strongFrom, camp: i, hp: 100, when: now}
				}
			}
			got := c.settle(captain.charName, now)
			if moved := camps[got].from >= riseFrom; moved != tt.moves {
				t.Fatalf("去了第 %d 個基地", got)
			}
			if _, follows := c.squads[archer.charName]; follows == tt.moves {
				t.Errorf("隊員還跟著是 %v", follows)
			}
			if tt.moves && camps[c.settle(archer.charName, now)].from >= riseFrom {
				t.Error("17 級的還不能去")
			}
		})
	}
}

// 奇岩村外都是很強的怪物，等級低的不要住那裡。
func TestLowLevelsAvoidGiran(t *testing.T) {
	giran := camps[5]
	if giran.at != (point{33430, 32818}) || giran.takes(21) || !giran.takes(22) {
		t.Fatalf("奇岩只收 22 級以上的：%+v", giran)
	}
	if i := campNear(post{mapID: 4, at: giran.at, level: 18, class: classKnight}); i >= 0 {
		t.Errorf("18 級的在奇岩應該去別的地方，不是留在第 %d 個基地", i)
	}
}

// 剛上線時 20 級以上的直接去好地方，不因為人在低等的村莊就留下來。
func TestLoginPrefersBetterCamp(t *testing.T) {
	now := time.Now()
	b, _ := squadOf(t)
	c := b.crew
	c.posts, c.members, c.lodgings = map[string]post{}, map[string]*companion{}, nil
	c.idled = map[string]time.Time{"強": now.Add(time.Hour), "弱": now.Add(time.Hour)} // 不去地下
	for name, level := range map[string]byte{"強": 21, "弱": 18} {
		c.members[name] = b
		c.posts[name] = post{mapID: 4, at: camps[1].at, level: level, hp: 100, squad: true, when: now}
		if got := c.settle(name, now); (camps[got].from >= riseFrom) != (level >= riseFrom) {
			t.Errorf("%d 級的去了第 %d 個基地", level, got)
		}
	}
}

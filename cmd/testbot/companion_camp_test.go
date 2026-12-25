package main

import (
	"fmt"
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
	count := make([]int, len(camps))
	for i := range 100 {
		count[arrive(fmt.Sprintf("新手%d", i), 13, rally.at)]++
	}
	for i, n := range count {
		if !camps[i].takes(13) && n > 0 || n > camps[i].room {
			t.Errorf("第 %d 個基地去了 %d 個 13 級的，位子有 %d 個", i, n, camps[i].room)
		}
	}
	if got := arrive("老手", 30, rally.at); got != campOrder[0] {
		t.Errorf("30 級的去了第 %d 個基地", got)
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
	c.squads = map[string]member{"隊員": {"隊長", now}}
	arrive("隊員", 19, rally.at)
	if got := arrive("隊長", 30, rally.at); got != 0 {
		t.Errorf("隊員才 19 級，整隊卻搬去第 %d 個基地", got)
	}
	arrive("隊員", 26, rally.at)
	if got := arrive("隊長", 30, rally.at); got != 0 {
		t.Error("剛決定留下來，不該又搬家")
	}
	c.lodgings["隊長"] = lodging{0, now.Add(-campStay)}
	if got := arrive("隊長", 30, rally.at); got == 0 || c.settle("隊員", now) != got {
		t.Errorf("整隊都夠強了：隊長去第 %d 個基地，隊員去第 %d 個", got, c.settle("隊員", now))
	}
}

// 分到別的村莊時，要搭傳送過去，不是一個人走過去；到了以後在那附近練功。
func TestTeleportsToAssignedCamp(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	b.give(t, 950, adenaID, 10000, " (10000)")
	for i := 1; i < islandCamp; i++ {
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
	c.squads = map[string]member{mate.charName: {b.charName, now}}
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
	c.lodgings[mate.charName], c.squads[mate.charName] = lodging{1, now}, member{b.charName, now}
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

// 11 級以後該離開說話之島：錢留著付船費，夠了就走，不夠就先在島上練。
func TestSavesForLeavingIsland(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	b.level, b.exp, b.weaned, b.mapID, b.at = sailLevel, 18000, true, camps[islandCamp].mapID, camps[islandCamp].at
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

// 新手區太擠時，5 級以上的由等級高的先去說話之島，到 13 級再去大陸。
func TestCrowdedValleySendsStrongerOnesAway(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	c := b.crew
	c.posts, c.members = map[string]post{}, map[string]*companion{}
	for i := range valleyRoom + 10 {
		name := fmt.Sprintf("新手%02d", i)
		c.members[name] = b
		c.posts[name] = post{mapID: beginnerMap, at: point{32689, 32842}, level: byte(4 + i%5), hp: 100, when: now}
	}
	left := 0
	for name, p := range c.posts {
		if !c.wean(name, now) {
			continue
		}
		left++
		if p.level != 8 {
			t.Errorf("還有 8 級的，卻讓 %d 級的先走", p.level)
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
	b.level = sailLevel
	if _, ok := b.tripTo(rally, squadBand, whyShop, now); !ok {
		t.Error("11 級以後應該能去大陸")
	}

	// 隊長升到 11 級就去大陸，隊員留下來
	c.posts = map[string]post{
		"隊長": {mapID: 0, at: b.at, level: 10, hp: 100, squad: true, when: now},
		"隊員": {mapID: 0, at: b.at, level: 9, hp: 100, squad: true, when: now},
	}
	c.members = map[string]*companion{"隊長": b, "隊員": b}
	c.squads = map[string]member{"隊員": {"隊長", now}}
	if c.settle("隊長", now) != islandCamp || c.settle("隊員", now) != islandCamp {
		t.Fatal("10 級以下應該在說話之島")
	}
	c.posts["流落大陸"] = post{mapID: 4, at: rally.at, level: 9, hp: 100, squad: true, when: now}
	if !c.wean("流落大陸", now) {
		t.Error("人已經在大陸，應該去編隊，不是一個人晃")
	}
	if got := c.settle("流落大陸", now); got != 0 {
		t.Errorf("回不去說話之島，卻還是要去第 %d 個基地", got)
	}
	p := c.posts["隊長"]
	p.level = sailLevel
	c.posts["隊長"] = p
	if got := c.settle("隊長", now); camps[got].mapID != 4 || c.settle("隊員", now) != islandCamp || len(c.squads) != 0 {
		t.Errorf("隊長 11 級去第 %d 個基地，隊伍剩下 %v", got, c.squads)
	}
}

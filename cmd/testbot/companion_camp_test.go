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

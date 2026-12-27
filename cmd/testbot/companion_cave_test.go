package main

import (
	"fmt"
	"testing"
	"time"
)

// cavers 是 inside 個在地監、outside 個在大陸的 10 級機器人。
func cavers(inside, outside int, now time.Time) *crew {
	c := crowd(0, now)
	put := func(name string, mapID int16, n int) {
		for i := range n {
			who := fmt.Sprintf("%s%03d", name, i)
			c.members[who] = &companion{}
			c.posts[who] = post{mapID: mapID, at: point{32800, 32800}, level: 10, hp: 100, exp: 10000, when: now}
			if mapID != valleyCave {
				if c.weaned == nil {
					c.weaned = map[string]bool{}
				}
				c.weaned[who] = true
			}
		}
	}
	put("裡面", valleyCave, inside)
	put("外面", 4, outside)
	return c
}

// pass 過了一輪，裡面和外面的人每分鐘各多了 in、out 經驗。
func (c *crew) pass(in, out int64, now time.Time) time.Time {
	now = now.Add(gaugeRound)
	for who, p := range c.posts {
		gain := out
		if p.mapID == valleyCave {
			gain = in
		}
		p.exp, p.when = p.exp+gain*int64(gaugeRound/time.Minute), now
		c.posts[who] = p
	}
	c.count(now)
	return now
}

func TestCaveOpensMoreSeatsWhileItPays(t *testing.T) {
	for name, tt := range map[string]struct {
		inside, outside int
		in, out         int64
		seats           int
	}{
		"裡面好很多":    {100, 60, 150, 40, caveRoom + caveQuota.step},
		"還有空位":     {60, 60, 150, 40, caveRoom},
		"好一點而已":    {100, 60, 70, 40, caveRoom},
		"外面的人太少":   {100, gaugeFew - 1, 150, 40, caveRoom},
		"外面倒下賠了經驗": {100, 60, 150, -20, caveRoom + caveQuota.step},
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Now()
			c := cavers(tt.inside, tt.outside, now)
			c.count(now)
			c.pass(tt.in, tt.out, now)
			if got := c.cave.seats(caveQuota); got != tt.seats {
				t.Errorf("開了 %d 個位子，應該是 %d 個", got, tt.seats)
			}
		})
	}
}

// 重新上線時不知道該開幾個位子，已經在裡面的人不要被趕出去；比較過才慢慢收回來，最少留 caveRoom 個。
func TestCaveSeatsAfterRestart(t *testing.T) {
	now := time.Now()
	c := cavers(caveRoom+45, 60, now)
	for i := range caveRoom + 45 {
		if c.wean(fmt.Sprintf("裡面%03d", i), now) {
			t.Fatalf("第 %d 個在裡面的被趕出去了", i)
		}
	}
	now = c.pass(50, 40, now)
	if got := c.cave.seats(caveQuota); got != caveRoom+45-caveQuota.step {
		t.Errorf("裡面沒有比較好，應該收回到 %d 個，現在 %d 個", caveRoom+45-caveQuota.step, got)
	}
	for range 5 {
		now = c.pass(50, 40, now)
	}
	if got := c.cave.seats(caveQuota); got != caveRoom {
		t.Errorf("最少留 %d 個，現在 %d 個", caveRoom, got)
	}
}

// 大陸上 8～16 級、付得起船費又帶夠水的回說話之島；王族與黑暗妖精會被頭目追打，只到 10 級；位子滿了就不去，到了以後練到該離開才走。
func TestVoyageBackToTheIsland(t *testing.T) {
	now := time.Now()
	base := post{mapID: rally.mapID, at: rally.at, level: 9, hp: 100, squad: true, grown: true, when: now, water: voyageWater, stock: map[int32]int32{adenaID: voyageGold}}
	for name, tt := range map[string]struct {
		change func(*post)
		taken  int
		want   bool
	}{
		"可以回去":    {func(*post) {}, 0, true},
		"錢不夠":     {func(p *post) { p.stock = map[int32]int32{adenaID: voyageGold - 1} }, 0, false},
		"水不夠":     {func(p *post) { p.water = voyageWater - 1 }, 0, false},
		"11 級的王族": {func(p *post) { p.level = sailLevel }, 0, false},
		"11 級的黑妖": {func(p *post) { p.level, p.class = sailLevel, classDarkElf }, 0, false},
		"16 級的騎士": {func(p *post) { p.level, p.class = isleTop, classKnight }, 0, true},
		"17 級的騎士": {func(p *post) { p.level, p.class = isleTop+1, classKnight }, 0, false},
		"適合隱藏之谷":  {func(p *post) { p.level = caveLevel - 1 }, 0, false},
		"島上的位子滿了": {func(*post) {}, isleQuota.least, false},
	} {
		t.Run(name, func(t *testing.T) {
			c := crowd(0, now)
			c.lodgings = map[string]lodging{}
			for i := range tt.taken {
				who := fmt.Sprint("島民", i)
				c.members[who], c.posts[who] = &companion{}, post{mapID: 0, at: camps[islandCamp].at, level: 9, when: now}
				c.lodgings[who] = lodging{islandCamp, now}
			}
			p := base
			tt.change(&p)
			c.members["甲"], c.posts["甲"] = &companion{}, p
			if got := c.settle("甲", now) == islandCamp; got != tt.want {
				t.Fatalf("回說話之島是 %v", got)
			}
			if !tt.want {
				return
			}
			p.mapID, p.at = camps[islandCamp].mapID, camps[islandCamp].at
			c.posts["甲"] = p
			if later := now.Add(campStay * 2); c.settle("甲", later) != islandCamp {
				t.Error("還適合待在島上，不要又搬回大陸")
			}
			p.level++
			c.posts["甲"] = p
			if later := now.Add(campStay * 4); p.level > isleMax(p.class) && c.settle("甲", later) == islandCamp {
				t.Error("太強了，該回大陸了")
			}
		})
	}
}

// 決定回島上的人真的找得到船，其他人不會自己跑去。
func TestVoyagerFindsTheFerry(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	b.weaned, b.level, b.exp, b.camp = true, 9, 7000, islandCamp
	b.give(t, 950, adenaID, voyageGold, fmt.Sprintf(" (%d)", voyageGold))
	if !b.seekGround(now) || b.trip.mapID != camps[islandCamp].mapID || len(b.trip.legs) == 0 {
		t.Fatalf("應該去搭傳送，實際 %+v", b.trip)
	}
	b.class, b.level, b.exp = classKnight, isleTop, 80000
	if !b.suitable(b.trip.legs[len(b.trip.legs)-1]) {
		t.Error("16 級的騎士也可以搭")
	}
	b.camp = 0
	if b.suitable(b.trip.legs[len(b.trip.legs)-1]) {
		t.Error("沒有要回去的人不要搭")
	}
}

// 島上的位子也照裡外的經驗增減。
func TestIsleOpensMoreSeatsWhileItPays(t *testing.T) {
	now := time.Now()
	c := cavers(0, 60, now)
	for i := range isleQuota.least {
		who := fmt.Sprintf("島民%03d", i)
		c.members[who], c.posts[who] = &companion{}, post{mapID: camps[islandCamp].mapID, at: camps[islandCamp].at, level: 10, exp: 10000, when: now}
		if c.lodgings == nil {
			c.lodgings = map[string]lodging{}
		}
		c.lodgings[who] = lodging{islandCamp, now}
	}
	c.count(now)
	now = now.Add(gaugeRound)
	for who, p := range c.posts {
		p.when = now
		if p.exp += 300; p.mapID == camps[islandCamp].mapID {
			p.exp += 1000
		}
		c.posts[who] = p
	}
	if c.count(now); c.isle.seats(isleQuota) != isleQuota.least+isleQuota.step {
		t.Errorf("島上好很多，應該多開位子，現在 %d 個", c.isle.seats(isleQuota))
	}
}

func TestCaveSeatsHaveALimit(t *testing.T) {
	now := time.Now()
	c := cavers(caveQuota.most+50, 60, now)
	c.count(now)
	for range 3 {
		now = c.pass(200, 20, now)
	}
	if got := c.cave.seats(caveQuota); got != caveQuota.most {
		t.Errorf("最多開 %d 個，現在 %d 個", caveQuota.most, got)
	}
}

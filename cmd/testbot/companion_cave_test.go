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
	now = now.Add(caveRound)
	for who, p := range c.posts {
		gain := out
		if p.mapID == valleyCave {
			gain = in
		}
		p.exp, p.when = p.exp+gain*int64(caveRound/time.Minute), now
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
		"裡面好很多":    {100, 60, 150, 40, caveRoom + caveStep},
		"還有空位":     {60, 60, 150, 40, caveRoom},
		"好一點而已":    {100, 60, 70, 40, caveRoom},
		"外面的人太少":   {100, caveFew - 1, 150, 40, caveRoom},
		"外面倒下賠了經驗": {100, 60, 150, -20, caveRoom + caveStep},
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Now()
			c := cavers(tt.inside, tt.outside, now)
			c.count(now)
			c.pass(tt.in, tt.out, now)
			if got := c.cave.seats(); got != tt.seats {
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
	if got := c.cave.seats(); got != caveRoom+45-caveStep {
		t.Errorf("裡面沒有比較好，應該收回到 %d 個，現在 %d 個", caveRoom+45-caveStep, got)
	}
	for range 5 {
		now = c.pass(50, 40, now)
	}
	if got := c.cave.seats(); got != caveRoom {
		t.Errorf("最少留 %d 個，現在 %d 個", caveRoom, got)
	}
}

func TestCaveSeatsHaveALimit(t *testing.T) {
	now := time.Now()
	c := cavers(caveMost+50, 60, now)
	c.count(now)
	for range 3 {
		now = c.pass(200, 20, now)
	}
	if got := c.cave.seats(); got != caveMost {
		t.Errorf("最多開 %d 個，現在 %d 個", caveMost, got)
	}
}

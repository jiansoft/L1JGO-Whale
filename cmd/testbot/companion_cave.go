package main

import (
	"fmt"
	"time"
)

// ============================================================
// 隱藏之谷地監的位子 — 看裡外的經驗差多少來決定
//
// 外面越擠，地監就越划算；地監太多人時怪物來不及重生，又會變差。適合多少人會跟著全體的人數和等級變，
// 所以不寫死，隔一陣子比較裡外同樣等級的人賺到的經驗，好很多就多開幾個位子，差不多了就收回來。
// ============================================================

const (
	caveMost  = 300              // 最多開幾個位子
	caveStep  = 30               // 一次增減幾個
	caveRound = 10 * time.Minute // 比較多久的經驗
	caveFew   = 20               // 裡外各要有這麼多人才比得準
	caveRich  = 2.0              // 裡面是外面的幾倍以上就多開
	cavePoor  = 1.5              // 裡面不到外面的幾倍就收回
)

// caveGauge 記著地監現在開幾個位子，和這一輪開始時每個人的經驗。
type caveGauge struct {
	room     int
	since    time.Time
	in, out  map[string]int64 // 這一輪開始時在裡面、外面的人各有多少經驗
	measured bool             // 至少比較過一次
}

// seats 是地監現在開幾個位子。
func (g *caveGauge) seats() int { return max(g.room, caveRoom) }

// measureCave 每隔 caveRound 比較一次裡外的經驗，調整位子。呼叫端要持有 mu。
func (c *crew) measureCave(h *headcount, now time.Time) {
	g := &c.cave
	if !g.measured { // 剛重新上線時不知道該開幾個，已經在裡面的先留著，不要趕出去
		inside := 0
		for who := range h.cave.rank {
			if c.posts[who].mapID == valleyCave {
				inside++
			}
		}
		g.room = min(max(g.room, inside), caveMost)
	}
	if !g.since.IsZero() && now.Sub(g.since) < caveRound {
		return
	}
	in, out := map[string]int64{}, map[string]int64{}
	for who, p := range c.posts {
		if p.level <= caveLevel || p.level >= tutorBelow || p.mentor || now.Sub(p.when) >= squadGrace {
			continue
		}
		if _, nests := h.cave.rank[who]; nests {
			in[who] = p.exp
		} else {
			out[who] = p.exp
		}
	}
	if !g.since.IsZero() {
		c.adjustCave(h.cave.size, now)
	}
	g.since, g.in, g.out = now, in, out
}

// adjustCave 看這一輪裡外各賺了多少，決定位子要增加還是減少。inside 是現在算在地監裡的人數。呼叫端要持有 mu。
func (c *crew) adjustCave(inside int, now time.Time) {
	g := &c.cave
	minutes := now.Sub(g.since).Minutes()
	rich, insiders := c.earned(g.in)
	poor, outsiders := c.earned(g.out)
	if insiders < caveFew || outsiders < caveFew {
		return
	}
	before := g.seats()
	switch rich, poor = rich/minutes, max(poor/minutes, 1); {
	case rich < poor*cavePoor:
		g.room = max(before-caveStep, caveRoom)
	case rich >= poor*caveRich && inside*10 >= before*9: // 還有空位時先不用加
		g.room = min(before+caveStep, caveMost)
	}
	g.measured = true
	fmt.Printf("⌂ %s 隱藏之谷地監 %d 人每分 %.0f 經驗，外面同等級每分 %.0f：位子 %d → %d\n", now.Format(time.TimeOnly), inside, rich, poor, before, g.seats())
}

// earned 是這些人從 start 到現在平均多了多少經驗，people 是還在線上的人數。呼叫端要持有 mu。
func (c *crew) earned(start map[string]int64) (each float64, people int) {
	total := int64(0)
	for who, exp := range start {
		if p, here := c.posts[who]; here {
			total += p.exp - exp
			people++
		}
	}
	return float64(total) / float64(max(people, 1)), people
}

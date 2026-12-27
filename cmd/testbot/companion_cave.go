package main

import (
	"fmt"
	"time"
)

// ============================================================
// 低等級練功的好地方要開幾個位子 — 看裡外的經驗差多少來決定
//
// 隱藏之谷地監和說話之島比大陸好很多，但人太多時怪物來不及重生，又會變差。適合多少人會跟著全體的人數和等級變，
// 所以不寫死，隔一陣子比較裡外同樣等級的人賺到的經驗，好很多就多開幾個位子，差不多了就收回來。
// ============================================================

const (
	gaugeRound = 10 * time.Minute // 比較多久的經驗
	gaugeFew   = 20               // 裡外各要有這麼多人才比得準
	gaugeRich  = 2.0              // 裡面是外面的幾倍以上就多開
	gaugePoor  = 1.5              // 裡面不到外面的幾倍就收回

	voyageGold  = 1000 // 回說話之島要五百到九百元，身上有這麼多才去
	voyageWater = 15   // 島上賣水的地方有頭目，帶夠了再去
)

// quota 是一個地方最少、最多開幾個位子，一次增減幾個。
type quota struct {
	name              string
	least, most, step int
}

var (
	caveQuota = quota{"隱藏之谷地監", caveRoom, 300, 30}
	isleQuota = quota{"說話之島", 60, 700, 100}
)

// gauge 記著一個地方現在開幾個位子，和這一輪開始時每個人的經驗。
type gauge struct {
	room     int
	since    time.Time
	in, out  map[string]int64 // 這一輪開始時在裡面、外面的人各有多少經驗
	measured bool             // 至少比較過一次
}

// seats 是現在開幾個位子。
func (g *gauge) seats(q quota) int { return max(g.room, q.least) }

// due 判斷是不是該比較了；還沒比較過時，已經在裡面的 inside 個人先留著，不要趕出去。
func (g *gauge) due(q quota, inside int, now time.Time) bool {
	if !g.measured { // 剛重新上線時不知道該開幾個
		g.room = min(max(g.room, inside), q.most)
	}
	return g.since.IsZero() || now.Sub(g.since) >= gaugeRound
}

// measureCave 每隔 gaugeRound 比較一次隱藏之谷地監裡外的經驗，調整位子。呼叫端要持有 mu。
func (c *crew) measureCave(h *headcount, now time.Time) {
	inside := 0
	for who := range h.cave.rank {
		if c.posts[who].mapID == valleyCave {
			inside++
		}
	}
	if !c.cave.due(caveQuota, inside, now) {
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
	c.adjust(&c.cave, caveQuota, h.cave.size, in, out, now)
}

// measureIsle 每隔 gaugeRound 比較一次說話之島與大陸上同樣等級的人的經驗，調整可以回去幾個人。呼叫端要持有 mu。
func (c *crew) measureIsle(h *headcount, now time.Time) {
	in, out := map[string]int64{}, map[string]int64{}
	for who, p := range c.posts {
		switch {
		case !seafarer(p.level, p.class) || p.mentor || now.Sub(p.when) >= squadGrace:
		case p.mapID == camps[islandCamp].mapID:
			in[who] = p.exp
		case p.mapID == rally.mapID:
			out[who] = p.exp
		}
	}
	if c.isle.due(isleQuota, len(in), now) {
		c.adjust(&c.isle, isleQuota, h.lodged[islandCamp], in, out, now)
	}
}

// adjust 看這一輪裡外各賺了多少，決定位子要增加還是減少，再記下新一輪的起點。size 是現在有幾個人算在裡面。呼叫端要持有 mu。
func (c *crew) adjust(g *gauge, q quota, size int, in, out map[string]int64, now time.Time) {
	last := *g
	g.since, g.in, g.out = now, in, out
	if last.since.IsZero() {
		return
	}
	minutes := now.Sub(last.since).Minutes()
	rich, insiders := c.earned(last.in)
	poor, outsiders := c.earned(last.out)
	if insiders < gaugeFew || outsiders < gaugeFew {
		return
	}
	before := g.seats(q)
	switch rich, poor = rich/minutes, max(poor/minutes, 1); {
	case rich < poor*gaugePoor:
		g.room = max(before-q.step, q.least)
	case rich >= poor*gaugeRich && size*10 >= before*9: // 還有空位時先不用加
		g.room = min(before+q.step, q.most)
	}
	g.measured = true
	fmt.Printf("⌂ %s %s %d 人每分 %.0f 經驗，外面同等級每分 %.0f：位子 %d → %d\n", now.Format(time.TimeOnly), q.name, size, rich, poor, before, g.seats(q))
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

// ---------- 回說話之島 ----------

// seafarer 判斷這個等級與職業適不適合回說話之島：更低的有隱藏之谷，再高就該去大陸了。
func seafarer(level byte, class int) bool { return level >= caveLevel && level <= isleMax(class) }

// voyage 判斷 name 該不該回說話之島練功：大陸上低等的怪物太多人搶，島上同樣等級的人經驗是三倍以上。
// 一趟只搬一次，付得起船費、水也夠的才去。呼叫端要持有 mu。
func (c *crew) voyage(name string, me post, now time.Time) bool {
	home, had := c.lodgings[name]
	switch {
	case !seafarer(me.level, me.class) || me.broke || me.founding || me.desk != 0 || me.at == (point{}):
		return false
	case me.mapID != rally.mapID || me.stock[adenaID] < voyageGold || me.water < voyageWater:
		return false
	case had && (home.camp == islandCamp || now.Sub(home.since) < campStay):
		return false
	}
	return c.count(now).lodged[islandCamp] < c.isle.seats(isleQuota)
}

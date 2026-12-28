package main

import (
	"cmp"
	"slices"
	"time"
)

// ============================================================
// 全體的統計 — 每個人都要看，但只算一次
//
// 換基地、編隊、離開新手區與挑選要保護的隊伍，都要知道別人的情況。以前每個人每兩秒各把所有人看過一遍，
// 而且拿著 crew.mu：人數變兩倍，要做的事變四倍。將近五千人時鎖一直被佔著，大家想一件事要等好幾秒。
// ============================================================

const countFor = time.Second // 人多時，一份統計用多久

// headcount 是某一刻全體的統計。
type headcount struct {
	when    time.Time
	lodged  []int         // 基地 → 住了幾個人
	crush   crush         // 見 crowding
	leads   [][]candidate // 基地 → 還收人的隊長，最想跟的排前面
	leaders []string      // 需要護衛的隊伍的隊長
	ground  lineup        // 隱藏之谷的地面
	cave    lineup        // 隱藏之谷的地監
}

// candidate 是可以當隊長的人。
type candidate struct {
	name  string
	mapID int16
	at    point
	size  int // 帶了幾個人
	class int
	level byte
}

// preferred 比較想跟誰：隊伍大小適合的先，再來是走得了前面的、等級高的。大於 0 代表 p 比較好。
func (p candidate) preferred(q candidate) int {
	return cmp.Or(cmp.Compare(appeal(p.size), appeal(q.size)), compareBool(leads(p.class), leads(q.class)), cmp.Compare(p.level, q.level), cmp.Compare(q.name, p.name))
}

// lineup 是在隱藏之谷同一區練功的人，照該留下的先後排好。
type lineup struct {
	size int
	rank map[string]int
}

// count 是全體的統計；人少時每次都重算，看到的就是最新的。呼叫端要持有 mu，也不可以修改內容。
func (c *crew) count(now time.Time) *headcount {
	if h := c.lastCount; h != nil && len(c.posts) > boardFrom && now.Sub(h.when).Abs() < countFor {
		return h
	}
	h := &headcount{when: now, lodged: make([]int, len(camps)), leads: make([][]candidate, len(camps)), crush: c.crowding()}
	for who, l := range c.lodgings {
		if c.lives(who) {
			h.lodged[l.camp]++
		}
	}
	var ground, cave []string
	for who, p := range c.posts {
		if lead, ok := c.candidate(who, now); ok {
			h.leads[p.camp] = append(h.leads[p.camp], lead)
		}
		if c.needsWarden(who, now) {
			h.leaders = append(h.leaders, who)
		}
		switch {
		case !c.nests(who, p, now):
		case p.level >= caveLevel:
			cave = append(cave, who)
		default:
			ground = append(ground, who)
		}
	}
	for _, list := range h.leads {
		slices.SortFunc(list, func(p, q candidate) int { return q.preferred(p) })
	}
	h.ground, h.cave = c.lineUp(ground), c.lineUp(cave)
	c.measureCave(h, now)
	c.measureIsle(h, now)
	c.measurePits(h, now)
	c.lastCount = h
	return h
}

// candidate 是 who 當隊長的條件；ok 是 false 代表他跟著別人、不能編隊或已經帶滿了。呼叫端要持有 mu。
func (c *crew) candidate(who string, now time.Time) (lead candidate, ok bool) {
	p := c.posts[who]
	if _, follows := c.squads[who]; follows || p.mentor || !c.able(who, now) {
		return candidate{}, false
	}
	size := c.following(who, now)
	return candidate{who, p.mapID, p.at, size, p.class, p.level}, size < p.squadRoom()
}

// captainFor 替沒有隊伍的 name 找隊長，自己當隊長最好時是空的。呼叫端要持有 mu。
func (c *crew) captainFor(name string, now time.Time) string {
	me := c.posts[name]
	mine := candidate{name, me.mapID, me.at, c.following(name, now), me.class, me.level}
	for _, old := range c.count(now).leads[me.camp] {
		if old.name == name || old.mapID != me.mapID || max(old.level, me.level)-min(old.level, me.level) > squadGap || old.at.distance(me.at) > squadReach {
			continue
		}
		lead, ok := c.candidate(old.name, now) // 統計之後可能跟了別人或收滿了
		if !ok || c.posts[old.name].camp != me.camp || !c.seated(old.name, me) {
			continue
		}
		if lead.preferred(mine) > 0 {
			return lead.name
		}
		return "" // 後面的只會更差
	}
	return ""
}

// nests 判斷 who 是不是在隱藏之谷練功，包括正要回來的。呼叫端要持有 mu。
func (c *crew) nests(who string, p post, now time.Time) bool {
	gone, set := c.weaned[who]
	return !gone && (set || inValley(p.mapID)) && p.level < tutorBelow && now.Sub(p.when) < squadGrace
}

// lineUp 把同一區的人排好：已經在地監裡的先留下，不浪費他們的卷軸，再來是等級高的。呼叫端要持有 mu。
func (c *crew) lineUp(names []string) lineup {
	slices.SortFunc(names, func(a, b string) int {
		p, q := c.posts[a], c.posts[b]
		return cmp.Or(compareBool(q.mapID == valleyCave, p.mapID == valleyCave), cmp.Compare(q.level, p.level), cmp.Compare(a, b))
	})
	l := lineup{size: len(names), rank: make(map[string]int, len(names))}
	for i, who := range names {
		l.rank[who] = i
	}
	return l
}

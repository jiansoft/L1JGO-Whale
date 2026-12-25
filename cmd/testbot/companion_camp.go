package main

import (
	"cmp"
	"maps"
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
	from byte // 整隊都到了幾級才去
	to   byte // 超過這一級就該離開；0 代表不限
	room int  // 適合多少人一起練功
}

// camps 是所有的基地；古魯丁附近的怪物經驗太少，實測只有這裡的三分之一，所以不去。第一個是銀騎士村，離開隱藏之谷時會被送到那裡，還沒安排的人也算在那裡。
var camps = []camp{
	{place: rally, from: sailLevel, room: 80},
	{place: place{4, point{33062, 32780}}, from: sailLevel, room: 50},                      // 肯特
	{place: place{4, point{33613, 33249}}, from: 16, room: 40},                             // 海音：比較容易倒下
	{place: place{4, point{34055, 32285}}, from: 22, room: 30},                             // 歐瑞：經驗多，但常常倒下，只在別的地方滿了才去
	{place: place{4, point{33722, 32494}}, from: 20, room: 50},                             // 威頓：20 級以上的隊伍比在銀騎士村快四成
	{place: place{4, point{33430, 32818}}, from: tutorBelow, room: 50},                     // 奇岩
	{place: place{0, point{32593, 32922}}, from: leaveLevel, to: sailLevel - 1, room: 200}, // 說話之島：新手區太擠時先來這裡
}

// sailLevel 是幾級以後從說話之島去大陸。島上唯一賣治癒藥水的商人就在頭目克特的地盤旁邊，
// 11 級起倒下會扣經驗，沒有水喝划不來。
const sailLevel = 11

// islandCamp 是說話之島在 camps 裡的位置。
const islandCamp = 6

// campOrder 是先考慮哪個基地：怪物給的經驗多的在前面。
var campOrder = []int{4, 0, 5, 1, 2, 3, islandCamp}

// takes 判斷這個等級適不適合這裡。
func (c camp) takes(level byte) bool { return level >= c.from && (c.to == 0 || level <= c.to) }

const (
	campStay   = 30 * time.Minute // 在一個基地至少待多久，才考慮換到更好的
	movingGold = 500              // 搬去別的基地，身上至少要有多少錢：付得起傳送費，到了還買得起幾瓶水
	sailGold   = 200              // 離開說話之島只要 50 元
)

// islanded 判斷是不是該離開說話之島了，卻還在島上。
func (b *companion) islanded() bool {
	return b.squadding() && b.level >= sailLevel && b.mapID == camps[islandCamp].mapID
}

// broke 判斷現在搬不了家：錢不夠，或是剛發現只能用走的。硬要走過去，路上會一直被打倒。
func (b *companion) broke(now time.Time) bool {
	if b.islanded() {
		return b.count(adenaID) < sailGold
	}
	return b.count(adenaID) < movingGold || now.Before(b.grounded)
}

// tooFar 判斷這趟是不是要一個人走很遠的路，沒有傳送可以搭，而附近就有能練功的基地；是的話一陣子內不搬家。
func (b *companion) tooFar(trip journey, now time.Time) bool {
	if len(trip.legs) > 0 || b.at.distance(trip.at) <= squadReach || campNear(post{mapID: b.mapID, at: b.at, level: b.level}) < 0 {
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
		return c.takes(p.level) && c.within(p.mapID, p.at, squadReach/2)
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
	if here := campNear(me); known && me.broke && me.at != (point{}) && here >= 0 { // 先在這裡練功存錢，不要勉強跟著隊長搬
		if home, had := c.lodgings[name]; had && home.camp != here {
			delete(c.squads, name)
		}
		c.lodgings[name] = lodging{here, now}
		return here
	}
	if home, had := c.lodgings[name]; had && known && !camps[home.camp].takes(me.level) { // 太強了，離開原本的隊伍自己走
		delete(c.lodgings, name)
		maps.DeleteFunc(c.squads, func(who string, m member) bool { return who == name || m.captain == name })
	}
	if known && me.mapID == rally.mapID && me.level < sailLevel { // 大陸沒有路回說話之島，就在這裡練
		c.lodgings[name] = lodging{0, now}
		return 0
	}
	if m, follows := c.squads[name]; follows {
		if home, known := c.lodgings[m.captain]; known {
			c.lodgings[name] = home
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
	lowest, size, taken := me.level, 1, make([]int, len(camps))
	for who, l := range c.lodgings {
		p, ok := c.posts[who]
		switch {
		case who == name || !ok || c.members[who] == nil:
		case c.squads[who].captain == name:
			lowest = min(lowest, p.level)
			size++
		default:
			taken[l.camp]++
		}
	}
	fits := func(i int) bool { return camps[i].takes(lowest) && taken[i]+size <= camps[i].room }
	best := -1
	for _, i := range campOrder {
		if fits(i) || had && i == home.camp && camps[i].takes(lowest) {
			best = i
			break
		}
	}
	for i := 1; !had && i < len(camps); i++ { // 剛上線時人已經在別的基地附近，就留在那裡
		if fits(i) && camps[i].within(me.mapID, me.at, squadReach/2) {
			best = i
		}
	}
	if best < 0 { // 都滿了，去最空的
		for i, k := range camps {
			if k.takes(lowest) && (best < 0 || taken[i]*camps[best].room < taken[best]*k.room) {
				best = i
			}
		}
		best = max(best, 0)
	}
	c.lodgings[name] = lodging{best, now}
	return best
}

// ---------- 新手區 ----------

// valleyRoom 是隱藏之谷適合多少人一起練功。玩家看得到的地方不會重生怪物，
// 兩三百人時整個山谷都被看住，每個人十分鐘打不到一隻。
const valleyRoom = 60

// inValley 判斷是不是在隱藏之谷或它的地監。
func inValley(mapID int16) bool { return mapID == beginnerMap || mapID == valleyCave }

// wean 決定 name 該不該提早離開隱藏之谷：人太多時，5 級以上的由等級高的先走。離開的就不再回來練功。
func (c *crew) wean(name string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	me, known := c.posts[name]
	if c.weaned[name] || !known || me.at == (point{}) || me.level < leaveLevel {
		return c.weaned[name]
	}
	var there []string
	for who, p := range c.posts {
		if inValley(p.mapID) && !c.weaned[who] && now.Sub(p.when) < squadGrace {
			there = append(there, who)
		}
	}
	slices.SortFunc(there, func(a, b string) int {
		return cmp.Or(cmp.Compare(c.posts[b].level, c.posts[a].level), cmp.Compare(a, b))
	})
	i := slices.Index(there, name)
	leaves := i >= 0 && i < len(there)-valleyRoom || me.mapID == rally.mapID || camps[islandCamp].within(me.mapID, me.at, squadReach) // 上次就已經離開了
	if leaves {
		if c.weaned == nil {
			c.weaned = map[string]bool{}
		}
		c.weaned[name] = true
	}
	return leaves
}

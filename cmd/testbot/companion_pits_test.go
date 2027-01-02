package main

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// outmatched 是大洞穴與要塞打不動的人記著的地方。
var outmatched = []place{camps[10].place, camps[11].place}

// 住在大陸村外、大洞穴打不動的高手才出征，只去高手的出征地點，位子和低等級的分開算；都滿了就留在村外。
func TestStrongPeopleHaveTheirOwnPits(t *testing.T) {
	now := time.Now()
	c := &crew{members: map[string]*companion{"甲": {}}, posts: map[string]post{}, lodgings: map[string]lodging{"甲": {24, now.Add(-campStay)}}}
	me := post{mapID: rally.mapID, at: rally.at, level: 60, hp: 100, squad: true, when: now, class: classKnight, stock: map[int32]int32{adenaID: 20000}, weak: outmatched}
	c.posts["甲"] = me
	c.mu.Lock()
	defer c.mu.Unlock()
	if got := c.pit("甲", me, now); got < 0 || !camps[got].deep() || camps[got].from < strongFrom {
		t.Fatalf("高手要出征，卻排到第 %d 個基地", got)
	}
	able := me
	able.weak = nil
	if got := c.pit("甲", able, now); got >= 0 {
		t.Errorf("大洞穴打得動，卻排去第 %d 個基地", got)
	}
	for _, home := range []map[string]lodging{{"甲": {10, now.Add(-campStay)}}, {}} {
		c.lodgings = home
		if got := c.pit("甲", me, now); got >= 0 {
			t.Errorf("住在 %v，不是大陸村外，卻排去第 %d 個基地", home, got)
		}
	}
	c.lodgings = map[string]lodging{"甲": {24, now.Add(-campStay)}}
	c.seats.room = map[int]int{}
	for i, k := range camps {
		if k.deep() && k.from >= strongFrom {
			c.seats.room[i] = 0
		}
	}
	if got := c.pit("甲", me, now); got >= 0 {
		t.Errorf("高手的地方都滿了，卻排去第 %d 個基地（%d 級起）", got, camps[got].from)
	}
}

// 很強的人住在村外時兩個一隊或自己打；出征時照樣整隊去。
func TestElitesStillFormTeamsInPits(t *testing.T) {
	for i, k := range camps {
		p := post{life: eliteLife, camp: i}
		alone, room := k.from >= strongFrom && !k.deep(), squadMost
		switch {
		case alone:
			room = 0
		case !k.deep():
			room = 1
		}
		if p.solo() != alone || p.squadRoom() != room {
			t.Errorf("第 %d 個基地：自己打 %v、帶 %d 人", i, p.solo(), p.squadRoom())
		}
	}
}

// 出征的地方不用比集合的村莊附近打不打得動：那裡怪物少，會害高手連那個村莊都不住。
func TestWeakCampsIgnoresPits(t *testing.T) {
	b := fighter(t, 60, 1500)
	b.veteran, b.mode, b.con, b.ac, b.bag = true, modeFree, 18, -75, nil
	b.mapID, b.at = camps[10].mapID, camps[10].at
	b.give(t, 1, 66, 1, " ($9)")
	b.bag[0].enchant = 8
	book := *b.crew.book // 只留大洞穴的怪物：大陸每個地方都比不上
	book.spots = slices.DeleteFunc(slices.Clone(book.spots), func(s spot) bool { return s.mapID != cavernMap })
	b.crew.book = &book
	weak := b.weakCamps(time.Now())
	if !slices.Contains(weak, camps[24].place) {
		t.Fatalf("前提是村外的基地打不到東西：%v", weak)
	}
	if slices.Contains(weak, rally) {
		t.Errorf("銀騎士村只是出征集合的地方，不該算打不動：%v", weak)
	}
}

// 高手的出征地點倒下三次就先不去，不用倒下到和位子一樣多。
func TestStrongPitsAreShunnedAfterAFewDeaths(t *testing.T) {
	team, now := delvers(t, classElf, classElf, classKnight)
	captain := team[0]
	pit := slices.IndexFunc(camps, func(k camp) bool { return k.deep() && k.from >= strongFrom })
	for _, b := range team {
		b.delving, b.camp = true, pit
	}
	for range 2 {
		captain.buried(now)
	}
	if captain.crew.graves.shuns(pit, now) {
		t.Fatal("倒下兩次還可以去")
	}
	if captain.buried(now); !captain.crew.graves.shuns(pit, now) {
		t.Error("一小時倒下三次，不要再去了")
	}
}

// 高手的出征地點也照收穫增減位子。
func TestSeatsFollowStrongPeopleToo(t *testing.T) {
	pit := slices.IndexFunc(camps, func(k camp) bool { return k.deep() && k.from >= strongFrom })
	c, turn := seatedCrew(t)
	village := gang{24, 60, 100, packed(40, camps[24].place)}
	turn(gang{pit, 60, 0, packed(camps[pit].room, camps[pit].field)}, village)
	if turn(gang{pit, 60, 3000, packed(camps[pit].room, camps[pit].field)}, village); c.seats.at(pit) <= camps[pit].room {
		t.Errorf("在那裡賺得多很多，卻只開 %d 個位子", c.seats.at(pit))
	}
}

// 每個出征的地方，從集合的村莊都走得到：照真的地形一步一步走，過路費也不超過要求帶的錢。
func TestEveryPitIsReachable(t *testing.T) {
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf)
	b := team[0]
	b.give(t, 903, adenaID, 50000, "")
	for i, k := range camps {
		if !k.deep() {
			continue
		}
		b.camp, b.level, b.delving, b.trip = i, k.from, true, journey{}
		b.mapID, b.at = k.mapID, k.at
		trip, ok := b.tripTo(k.field, townNear, whyHunt, now)
		if !ok {
			t.Errorf("第 %d 個基地：從村莊去不了圖 %d", i, k.field.mapID)
			continue
		}
		at, fare, steps := k.at, int32(0), 0
		for _, leg := range append(trip.legs, gate{mapID: k.field.mapID, at: k.field.at, action: "到了"}) {
			reach := int32(0)
			if !leg.stepped() {
				reach = dealRange
			}
			b.mapID, b.at = leg.mapID, at
			way := findPathWithin(at, leg.at, reach, padMax, b.opening(leg.at, nil), noToll)
			if end := walked(at, way); leg.mapID != k.field.mapID && end.distance(leg.at) > reach || end.distance(leg.at) > fieldReach {
				t.Errorf("第 %d 個基地（圖 %d）：圖 %d 從 %v 走不到 %v，停在 %v", i, k.field.mapID, leg.mapID, at, leg.at, end)
			}
			at, fare, steps = leg.to, fare+leg.price, steps+len(way)
		}
		if fare > delveFare {
			t.Errorf("第 %d 個基地（圖 %d）要付 %d 元，只要求帶 %d", i, k.field.mapID, fare, delveFare)
		}
		if steps > 1100 {
			t.Errorf("第 %d 個基地（圖 %d）要走 %d 步，太遠了", i, k.field.mapID, steps)
		}
	}
}

// 四面都是牆的門走不進去，不要排進路線：3.81C 客戶端改過船舶之墓，好幾個門封起來了。
func TestSkipsSealedGates(t *testing.T) {
	team, _ := delvers(t, classElf, classDragonKnight, classDarkElf)
	b := team[0]
	for _, tt := range []struct {
		from place
		to   int16
		want bool
	}{{place{4, point{32970, 33511}}, 25, true}, {place{4, point{32927, 33515}}, 26, true}, {place{4, point{32880, 33511}}, 27, true}, {place{453, point{32765, 32832}}, 454, true}, {place{554, point{32783, 32820}}, 551, false}} {
		if got := b.suitable(gate{mapID: tt.from.mapID, at: tt.from.at, toMap: tt.to}); got != tt.want {
			t.Errorf("從 %v 進圖 %d 應該是 %v", tt.from, tt.to, tt.want)
		}
	}
}

// 照正式伺服器的等級分布安排：每個出征的地方都有人，也都不超過位子。
func TestPeopleSpreadOverEveryPit(t *testing.T) {
	now := time.Now()
	c := &crew{members: map[string]*companion{}, posts: map[string]post{}, lodgings: map[string]lodging{}}
	settle := func(name string, level byte, gold int32) camp {
		c.members[name] = &companion{}
		c.posts[name] = post{mapID: rally.mapID, at: rally.at, level: level, hp: 100, squad: true, when: now, class: classKnight, stock: map[int32]int32{adenaID: gold}, weak: outmatched}
		c.lodgings[name] = lodging{0, now.Add(-campStay)}
		return camps[c.settle(name, now)]
	}
	people := map[byte]int{11: 10, 12: 10, 13: 20, 14: 20, 15: 40, 16: 60, 17: 266, 18: 734, 19: 780, 20: 569, 21: 393, 22: 291, 23: 159,
		24: 144, 25: 115, 26: 126, 27: 144, 28: 232, 29: 175, 30: 137, 31: 87, 32: 52, 33: 37, 34: 34, 35: 34,
		36: 20, 37: 27, 38: 11, 39: 4, 40: 1, 41: 1, 42: 1, 43: 1, 44: 1, 60: 299}
	for level := byte(11); level <= 60; level++ {
		for i := range people[level] {
			if k := settle(fmt.Sprintf("%d級%d", level, i), level, 20000); k.deep() && (!k.takes(level) || level >= strongFrom && k.from < strongFrom) {
				t.Fatalf("%d 級的去了收 %d～%d 級的地方", level, k.from, k.to)
			}
		}
	}
	lodged := c.count(now).lodged
	for i, k := range camps {
		if k.deep() && (lodged[i] == 0 || lodged[i] > k.room) {
			t.Errorf("圖 %d（%d～%d 級）排了 %d 人，位子 %d", k.field.mapID, k.from, k.to, lodged[i], k.room)
		}
	}
}

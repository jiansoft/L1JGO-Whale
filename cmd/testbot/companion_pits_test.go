package main

import (
	"fmt"
	"testing"
	"time"
)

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

// 四面都是牆的門走不進去，不要排進路線：3.81C 客戶端把拉斯塔巴德城的好幾個門封起來了。
func TestSkipsSealedGates(t *testing.T) {
	team, _ := delvers(t, classElf, classDragonKnight, classDarkElf)
	b := team[0]
	for _, tt := range []struct {
		from place
		to   int16
		want bool
	}{{place{4, point{32970, 33511}}, 25, true}, {place{4, point{32927, 33515}}, 26, true}, {place{4, point{32880, 33511}}, 27, true}, {place{453, point{32766, 32830}}, 454, false}} {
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
		c.posts[name] = post{mapID: rally.mapID, at: rally.at, level: level, hp: 100, squad: true, when: now, class: classKnight, stock: map[int32]int32{adenaID: gold}}
		c.lodgings[name] = lodging{0, now.Add(-campStay)}
		return camps[c.settle(name, now)]
	}
	people := map[byte]int{11: 10, 12: 10, 13: 20, 14: 20, 15: 40, 16: 60, 17: 266, 18: 734, 19: 780, 20: 569, 21: 393, 22: 291, 23: 159,
		24: 144, 25: 115, 26: 126, 27: 144, 28: 232, 29: 175, 30: 137, 31: 87, 32: 52, 33: 37, 34: 34, 35: 34,
		36: 20, 37: 27, 38: 11, 39: 4, 40: 1, 41: 1, 42: 1, 43: 1, 44: 1}
	for level := byte(11); level < strongFrom; level++ {
		for i := range people[level] {
			if k := settle(fmt.Sprintf("%d級%d", level, i), level, 20000); k.deep() && !k.takes(level) {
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

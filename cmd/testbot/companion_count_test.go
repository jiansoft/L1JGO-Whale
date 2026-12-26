package main

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// crowd 是一大群剛上線的人：一半在隱藏之谷，一半在銀騎士村。
func crowd(people int, now time.Time) *crew {
	c := &crew{members: map[string]*companion{}, posts: map[string]post{}, lodgings: map[string]lodging{}}
	for i := range people {
		name := fmt.Sprintf("路人%04d", i)
		p := post{mapID: rally.mapID, at: rally.at, level: byte(sailLevel + i%20), hp: 100, squad: true, when: now}
		if i%2 == 0 {
			p.mapID, p.level = beginnerMap, leaveLevel
		} else {
			c.lodgings[name] = lodging{0, now.Add(-campStay)}
		}
		c.members[name], c.posts[name] = &companion{}, p
	}
	return c
}

// 人多時一份統計大家共用，有人搬家時人數要馬上跟著變，不然同一秒決定的人會全擠去同一個地方。
func TestCrowdSharesOneCount(t *testing.T) {
	now := time.Now()
	c := crowd(1000, now)
	shared := c.count(now)
	for i := range 1000 {
		name := fmt.Sprintf("路人%04d", i)
		c.enlist(name, now)
		c.settle(name, now)
	}
	delete(c.squads, "路人0001")
	c.posts["離線的"] = post{mapID: rally.mapID, at: rally.at, level: 20, when: now}
	c.settle("離線的", now) // 剛離線，不算人數
	if c.count(now) != shared {
		t.Fatal("同一秒內應該共用同一份統計")
	}
	fresh := c.count(now.Add(countFor))
	if fresh == shared {
		t.Fatal("過了一秒要重算")
	}
	if !slices.Equal(shared.lodged, fresh.lodged) || slices.Max(fresh.lodged) == 0 {
		t.Errorf("搬來搬去以後各基地 %v 人，重新數是 %v", shared.lodged, fresh.lodged)
	}
	few := crowd(boardFrom, now)
	if few.count(now) == few.count(now) {
		t.Error("人少時每次都要看最新的")
	}
}

// 隱藏之谷人太多時，留下的人數剛好是坐得下的；統計之後才來的人先等下一次。
func TestCrowdLeavesValleyByCount(t *testing.T) {
	now := time.Now()
	c := crowd(1000, now)
	stay, room := 0, c.crowding().valley()
	for i := range 1000 {
		if name := fmt.Sprintf("路人%04d", i); i%2 == 0 && !c.wean(name, now) {
			stay++
		}
	}
	if stay != room || room < valleyRoom {
		t.Errorf("山谷留下 %d 人，應該是 %d 人", stay, room)
	}
	late := post{mapID: beginnerMap, at: rally.at, level: leaveLevel, when: now}
	c.members["剛來的"], c.posts["剛來的"] = &companion{}, late
	if c.wean("剛來的", now) {
		t.Error("還沒算到他，先不要趕他走")
	}
}

// 外面到處都很擠時，隱藏之谷可以多留一些人；有空位就讓卷軸夠多的回來，剛好補滿，不會一下子全跑回來。
func TestCrowdRefillsValley(t *testing.T) {
	now := time.Now()
	c := crowd(60, now) // 30 個在隱藏之谷
	passes := func(n int32) map[int32]int32 { return map[int32]int32{valleyScrollID: n} }
	for i := range 2000 {
		name := fmt.Sprintf("島民%04d", i)
		c.members[name] = &companion{}
		c.posts[name] = post{mapID: camps[islandCamp].mapID, at: camps[islandCamp].at, level: 6, hp: 100, when: now, water: caveWater, stock: passes(cavePasses + int32(i%2))}
	}
	room := c.crowding().valley()
	if room != valleyMost {
		t.Fatalf("兩千個新手時地面留 %d 人，應該是 %d 人", room, valleyMost)
	}
	back := func(now time.Time) (n int) {
		for i := range 2000 {
			name := fmt.Sprintf("島民%04d", i)
			if c.wean(name, now) {
				continue
			}
			if n++; i%2 == 0 {
				t.Fatal("剩下的卷軸要留著進地監，不要用掉")
			}
		}
		return n
	}
	if n := back(now); n != room-30 {
		t.Errorf("地面有 %d 個空位，卻回來 %d 個", room-30, n)
	}
	if n := back(now.Add(countFor)); n != room-30 {
		t.Errorf("還在路上的不變，也不再多叫人，卻變成 %d 個", n)
	}
	if few := crowd(60, now); few.crowding().valley() != valleyRoom {
		t.Error("人少時不用多留")
	}
}

// 統計之後才跟了別人的，不能再當隊長。
func TestCrowdSkipsNewFollowers(t *testing.T) {
	now := time.Now()
	c := crowd(1000, now)
	c.count(now)
	for i := range 1000 {
		c.enlist(fmt.Sprintf("路人%04d", i), now)
	}
	if len(c.squads) == 0 {
		t.Fatal("應該有人編成隊伍")
	}
	for who, m := range c.squads {
		if _, follows := c.squads[m.captain]; follows || len(c.bands[m.captain]) > squadMost {
			t.Fatalf("%s 的隊長 %s 自己也跟著別人，或帶了 %d 人", who, m.captain, len(c.bands[m.captain]))
		}
	}
}

// 五千人每兩秒各決定一次要跟誰、住哪裡；b.N 是一個人決定一次。
func BenchmarkCrowdDecides(b *testing.B) {
	start := time.Now()
	c := crowd(5000, start)
	i := 0
	for b.Loop() {
		name, now := fmt.Sprintf("路人%04d", i%5000), start.Add(time.Duration(i)*2*time.Second/5000)
		if i%2 == 0 {
			c.wean(name, now)
		}
		c.enlist(name, now)
		c.settle(name, now)
		i++
	}
}

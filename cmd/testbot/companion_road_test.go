package main

import (
	"testing"
	"time"
)

// 隔著牆、要穿過一格寬窄道的地方都不去；附近正常的路不受影響。
func TestGroundsBehindWallsAreSkipped(t *testing.T) {
	b, _ := squadOf(t)
	for _, c := range []struct {
		name     string
		from, to point
		want     bool
	}{
		{"銀騎士村西邊的牆，直線只有二十幾格", point{32908, 33470}, point{32884, 33484}, false},
		{"銀騎士村北邊只有一格寬的通道", point{33170, 33150}, point{33162, 33100}, false},
		{"銀騎士村南邊的平地", rally.at, point{33120, 33450}, true},
		{"肯特西邊的橋有三格寬", point{33035, 32790}, point{32960, 32790}, true},
	} {
		if got := b.crew.direct(4, c.from, c.to); got != c.want {
			t.Errorf("%s：好走是 %v", c.name, got)
		}
		if got := b.crew.direct(4, c.from, c.to); got != c.want { // 第二次用記得的答案
			t.Errorf("%s：第二次問變成 %v", c.name, got)
		}
	}
	now := time.Now()
	b.at = point{32908, 33470}
	for range 20 {
		if trip, ok := b.huntTrip(false, now); ok && len(trip.legs) == 0 && !b.crew.direct(4, b.at, trip.at) {
			t.Fatalf("挑了走不過去的 %v", trip.at)
		}
	}
}

// 繞遠路時前面站了人，不能又走回牆邊。
func TestLongWayRoundIsKept(t *testing.T) {
	b, _ := squadOf(t)
	b.at = point{32908, 33470}
	b.path = path{at: b.at, goal: point{32908, 33440}, reach: 2}
	for range 28 { // 本來就有一條走得到的路
		b.path.steps = append(b.path.steps, 0)
	}
	wall := map[point]bool{}
	for x := int32(32800); x < 33000; x++ { // 前面整排站滿了人
		wall[point{x, 33460}] = true
	}
	b.trip = journey{why: whyHunt, bound: b.path.goal}
	b.nextChart = time.Now().Add(time.Minute)
	if way := b.route(b.path.goal, 2, wall, noToll, time.Now()); walked(b.at, way).distance(b.path.goal) > 2 {
		t.Errorf("改走到 %v，到不了目的地", walked(b.at, way))
	}
}

// 兩群人在三格寬的橋上對著走，大家都靠右就過得去。
func TestBridgeTrafficKeepsRight(t *testing.T) {
	west, east := point{32960, 32790}, point{33035, 32790}
	first := growingCompanion(t, classKnight, 14)
	first.onTerrain(t)
	var all []*companion
	goals := map[*companion]point{}
	for i := range 50 {
		b := growingCompanion(t, classKnight, 14)
		b.crew, b.mapID, b.id = first.crew, 4, int32(1000+i)
		from, to := west, east
		if i%2 == 1 {
			from, to = east, west
		}
		b.at, goals[b] = point{from.x + int32(i/2%5), from.y - 2 + int32(i/10)}, to
		all = append(all, b)
	}
	for range 200 {
		for _, b := range all {
			b.actors = map[int32]actor{}
			for _, other := range all {
				if goal, going := goals[other]; going && other != b && other.at.distance(goal) > 12 && other.at.distance(b.at) <= 18 {
					b.actors[other.id] = actor{at: other.at, player: true, name: "路人"}
				}
			}
			b.trip = journey{place: place{4, goals[b]}, why: whyHunt, bound: goals[b]}
			b.walk(goals[b], 12)
		}
	}
	stuck := 0
	for _, b := range all {
		if b.at.distance(goals[b]) > 12 {
			stuck++
		}
	}
	if stuck > 0 {
		t.Errorf("%d 個人過不了橋", stuck)
	}
}

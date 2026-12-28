package main

import (
	"testing"
	"time"
)

// 銀騎士村和巨蟻洞穴中間隔著山壁：不管從村裡還是村外出發，都要請傳送師送到綠洲，不能用走的。
func TestTakesTheTeleporterPastTheRidge(t *testing.T) {
	b := fighter(t, 20, 260)
	b.onTerrain(t)
	b.mode, b.camp, b.delving = modeFree, 32, true
	b.give(t, 2, adenaID, 5000, " (5000)")
	oasis := point{32861, 33253}
	now := time.Now()
	for _, from := range []point{rally.at, {32969, 33276}, {32965, 33184}, {33028, 33345}} {
		b.mapID, b.at, b.exit = 4, from, exit{}
		trip, ok := b.tripHome(camps[32].field, 4, whyHunt, now)
		if !ok || len(trip.legs) != 2 || trip.legs[0].to != oasis || trip.legs[1].toMap != 44 {
			t.Errorf("從 %v 出發：%+v", from, trip.legs)
		}
		if trip, ok = b.tripTo(place{4, oasis}, 4, whyHunt, now); !ok || len(trip.legs) != 1 || trip.legs[0].to != oasis {
			t.Errorf("要去的地方就在山壁另一邊，從 %v 出發也要請傳送師送：%+v", from, trip.legs)
		}
	}
	// 傳送過去以後接著走；路上打了怪再出發，也不能又回去找傳送師
	b.at, b.exit = rally.at, exit{}
	b.trip, _ = b.tripHome(camps[32].field, 4, whyHunt, now)
	b.at, b.jumped = oasis, true
	b.travel(now)
	if len(b.exit.legs) != 1 || b.exit.legs[0].toMap != 44 {
		t.Errorf("選好的路要記得已經走過第一段：%+v", b.exit.legs)
	}
	b.trip = journey{}
	if trip, ok := b.tripHome(camps[32].field, 4, whyHunt, now); !ok || len(trip.legs) != 1 || trip.legs[0].toMap != 44 {
		t.Errorf("已經在綠洲了，接下來要走 %+v", trip.legs)
	}
	// 用卷軸回到村裡以後，不能照著在綠洲選的路走
	b.at = rally.at
	if trip, ok := b.tripHome(camps[32].field, 4, whyHunt, now); !ok || len(trip.legs) != 2 || trip.legs[0].to != oasis {
		t.Errorf("回到村裡要再請傳送師送一次：%+v", trip.legs)
	}
	// 付不起傳送費時沒有別的路，還是要有走法，不會停住
	b.lose(2)
	b.exit = exit{}
	if trip, ok := b.tripHome(camps[32].field, 4, whyHunt, now); !ok || len(trip.legs) == 0 || trip.legs[0].price > 0 {
		t.Errorf("沒錢時的走法：%+v %v", trip.legs, ok)
	}
}

// 洞口那一格不能站，要繞一大圈也看得出走得到：奇岩地監的入口直線一百格，要走 185 步。
func TestFindsTheMouthOfDungeon(t *testing.T) {
	b := fighter(t, 27, 460)
	b.onTerrain(t)
	mouth := point{33311, 33061}
	if b.crew.maps.IsPassablePoint(4, mouth.x, mouth.y) {
		t.Fatal("這一格不能站，才測得到")
	}
	if !b.walkable(stretch{place{4, point{33381, 32991}}, mouth}, 0, time.Now()) {
		t.Error("走得到洞口，卻當成走不到")
	}
}

// 走不走得到大家共用，過一陣子要重新確認，也不會越記越多。
func TestTrailsAreSharedAndExpire(t *testing.T) {
	var known trails
	now := time.Now()
	s := stretch{place{4, point{1, 2}}, point{3, 4}}
	if _, ok := known.recall(s, now); ok {
		t.Error("還沒看過就說知道")
	}
	known.learn(s, true, now)
	if open, ok := known.recall(s, now); !ok || !open {
		t.Error("剛確認過的要記得")
	}
	if _, ok := known.recall(s, now.Add(trailFresh)); ok {
		t.Error("太久了要重新確認")
	}
	for i := range trailMost {
		known.learn(stretch{s.place, point{int32(i), 0}}, false, now)
	}
	if n := len(known.known); n > trailMost {
		t.Errorf("記了 %d 段", n)
	}
}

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

// 出了地下洞穴、中途改搭別的傳送師以後，不能照舊的路走回頭：有人從歐瑞一路走回風木去找傳送師。
func TestForgetsStaleExit(t *testing.T) {
	b := fighter(t, 24, 500)
	b.onTerrain(t)
	b.mode, b.camp, b.delving = modeFree, titled(t, "歐瑞南邊的野外"), true
	b.give(t, 2, adenaID, 5000, " (5000)")
	now, oren, heine := time.Now(), point{34024, 32294}, point{33613, 33249}
	b.mapID, b.at = 307, point{32764, 32864}
	b.trip, _ = b.tripHome(b.lair(), squadBand, whyHunt, now)
	if len(b.trip.legs) < 3 {
		t.Fatalf("要走出洞口再搭好幾次傳送師：%+v", b.trip.legs)
	}
	b.mapID, b.at, b.jumped = 4, b.trip.legs[0].to, true
	b.travel(now)
	if len(b.exit.legs) == 0 || b.exit.from != 4 {
		t.Fatalf("出了洞口，還記得接下來要搭哪些傳送師：%+v", b.exit)
	}
	b.trip, b.at = journey{}, oren
	if trip, ok := b.tripHome(b.lair(), squadBand, whyHunt, now); !ok || len(trip.legs) != 0 {
		t.Errorf("已經在歐瑞了，用走的就到，卻要去搭 %+v", trip.legs)
	}

	den := camps[15].field // 倒下後在別的村莊復活，也要重新選
	b.at, b.exit = point{34100, 32580}, exit{}
	b.trip, _ = b.tripHome(den, squadBand, whyHunt, now)
	if b.trip.legs[0].at.distance(oren) > squadReach {
		t.Fatalf("在歐瑞找附近的傳送師：%+v", b.trip.legs)
	}
	b.at = heine
	if trip, _ := b.tripHome(den, squadBand, whyHunt, now); trip.legs[0].at.distance(heine) > townNear {
		t.Errorf("在海音復活，要找海音的傳送師，卻是 %v", trip.legs[0].at)
	}

	b.at, b.exit = point{34100, 32580}, exit{} // 出發的地方離傳送師很遠，搭過去以後要改記離下一個傳送師多遠
	b.trip, _ = b.tripHome(den, squadBand, whyHunt, now)
	b.at, b.jumped = b.trip.legs[0].to, true
	b.travel(now)
	if len(b.exit.legs) == 0 || b.exit.gap != b.at.distance(b.exit.legs[0].at) || b.exit.gap > townNear {
		t.Errorf("就在下一個傳送師旁邊：%+v", b.exit)
	}
	if b.at = (point{33430, 32818}); b.exit.kept(b, den, now) {
		t.Error("已經在三百格外的奇岩了，要重新選路")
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

// 搭完最後一趟傳送就到了，選好的路要忘掉：有人到了威頓以後，去追旁邊的隊長卻走回奇岩再搭一次傳送師，整隊就這樣散了。
func TestForgetsExitOnArrival(t *testing.T) {
	b := fighter(t, 40, 800)
	b.onTerrain(t)
	b.mode, b.camp, b.delving = modeFree, titled(t, "火龍窟外面"), true
	b.give(t, 2, adenaID, 50000, " (50000)")
	now := time.Now()
	home := b.base()
	b.mapID, b.at = 53, point{32735, 32800}
	b.trip, _ = b.tripHome(home, squadNear, whySquad, now)
	if len(b.trip.legs) < 2 {
		t.Fatalf("要走出洞口再搭傳送師：%+v", b.trip.legs)
	}
	var last exit
	for len(b.trip.legs) > 0 {
		b.mapID, b.at, b.jumped = b.trip.legs[0].toMap, b.trip.legs[0].to, true
		before := len(b.trip.legs)
		last = b.exit
		b.travel(now)
		if len(b.trip.legs) >= before {
			t.Fatalf("沒有接著走：%+v", b.trip)
		}
	}
	if len(b.exit.legs) != 0 {
		t.Errorf("已經到了，還記得 %+v", b.exit)
	}
	b.at, b.exit = point{33641, 32481}, last // 用別的方法回來的，還記得原本的路
	captain := place{4, point{33667, 32447}}
	if trip, ok := b.tripHome(captain, squadNear, whySquad, now); !ok || len(trip.legs) != 0 {
		t.Errorf("隊長就在旁邊，卻要去搭 %+v", trip.legs)
	}
}

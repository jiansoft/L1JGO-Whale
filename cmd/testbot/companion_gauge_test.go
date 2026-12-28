package main

import (
	"slices"
	"testing"
	"time"
)

// 很強的人照身上的裝備挑練功的地方：打不動大洞穴時去大陸，裝備夠好了才過去。
func TestStrongPickCampByGear(t *testing.T) {
	cavern, fortress, giran := camps[10].place, camps[11].place, place{4, point{33430, 32818}}
	knight := func(weapon int32, plus, ac int) *companion {
		b := fighter(t, 60, 1500)
		b.veteran, b.mode, b.con, b.ac, b.bag = true, modeFree, 18, ac, nil
		b.mapID, b.at = cavern.mapID, cavern.at
		b.give(t, 1, weapon, 1, " ($9)")
		b.bag[0].enchant = plus
		return b
	}
	now := time.Now()
	plain, rich := knight(148, 6, -22), knight(66, 8, -90) // 傷害是擲骰估的，每次差一點；離門檻要夠遠，不然偶爾會剛好不到
	if weak := plain.weakCamps(now); !slices.Contains(weak, cavern) || !slices.Contains(weak, fortress) || slices.Contains(weak, giran) {
		t.Errorf("普通裝備打不動的地方是 %v", weak)
	}
	if weak := rich.weakCamps(now); slices.Contains(weak, cavern) || slices.Contains(weak, giran) {
		t.Errorf("裝備很好的打得動大洞穴，卻是 %v", weak)
	}
	plain.bag, plain.ac = rich.bag, rich.ac
	if !slices.Contains(plain.weakCamps(now.Add(time.Minute)), cavern) {
		t.Error("不用每次都重算")
	}
	if slices.Contains(plain.weakCamps(now.Add(gearCheck+time.Second)), cavern) {
		t.Error("換了裝備，過一陣子要重新看")
	}
	if young := fighter(t, 30, 400); young.weakCamps(now) != nil {
		t.Error("45 級以下的不去那些地方，不用算")
	}

	c := &crew{lodgings: map[string]lodging{"強": {10, now}}, members: map[string]*companion{"強": plain}}
	weak := []place{cavern, fortress}
	c.posts = map[string]post{"強": {mapID: cavern.mapID, at: cavern.at, level: 60, life: 1500, weak: weak, when: now}}
	c.members["先來的"], c.lodgings["先來的"] = rich, lodging{24, now}
	c.posts["先來的"] = post{mapID: 4, at: giran.at, level: 60, life: 1500, when: now}
	got := c.settle("強", now)
	if k := camps[got]; k.from < strongFrom || k.place != giran {
		t.Errorf("打不動大洞穴，馬上要搬去奇岩，還有位子就不用去別處，卻去了第 %d 個基地", got)
	}
	if p := c.posts["強"]; !(post{life: p.life, camp: got}).solo() {
		t.Error("在大陸也自己打")
	}
	c.posts["強"] = post{mapID: 4, at: camps[got].at, level: 60, life: 1500, when: now}
	if back := c.settle("強", now.Add(campStay+time.Second)); back != 10 {
		t.Errorf("裝備夠好了要回大洞穴，卻是第 %d 個", back)
	}
	if n := camps[24].holds(crush{grown: 5}); n != camps[24].room {
		t.Errorf("一般的人再擠，強者的位子也不變，卻是 %d", n)
	}
}

// 從大洞穴搬去奇岩：選好出口就走到底，走到一半另一個出口比較近也不折返。平常離開只走東邊，攻城的人兩個出口都能走。
func TestKeepsToOneExit(t *testing.T) {
	b := fighter(t, 60, 1500)
	b.veteran, b.mode, b.camp, b.sieging = true, modeFree, 24, true
	b.onTerrain(t)
	b.give(t, 2, adenaID, 500_000, " (500000)")
	b.mapID, b.at = cavernMap, point{32571, 32676}
	now, giran := time.Now(), camps[24].at
	leg := func(now time.Time) gate {
		t.Helper()
		b.trip = journey{}
		if !b.seekGround(now) || b.trip.place != b.base() || len(b.trip.legs) == 0 {
			t.Fatalf("要去奇岩，卻是 %+v", b.trip)
		}
		return b.trip.legs[0]
	}
	first := leg(now)
	b.at = point{32535, 32778} // 繞路時離另一個出口比較近
	if again := leg(now.Add(time.Minute)); again != first {
		t.Errorf("本來要走 %v，卻折返去 %v", first.at, again.at)
	}
	if trip, ok := b.tripHome(b.base(), squadNear, whyRally, now.Add(time.Minute)); !ok || trip.legs[0] != first || trip.why != whyRally {
		t.Errorf("去集合也走同一個出口：%+v", trip)
	}
	if trip, _ := b.tripHome(place{4, point{giran.x + 50, giran.y}}, squadNear, whySquad, now.Add(time.Minute)); trip.legs[0] != first || trip.at.x != giran.x+50 {
		t.Errorf("隊長在基地附近，去找他也走同一個出口：%+v", trip)
	}
	b.camp = 25
	if other := leg(now.Add(time.Minute)); other == first {
		t.Error("換了基地要重新選路")
	}
	b.camp, b.at = 24, point{32571, 32676}
	first = leg(now)
	b.at = point{32535, 32778}
	b.noWay = map[place]time.Time{{first.mapID, first.at}: now.Add(noWayFor)}
	if other := leg(now.Add(time.Minute)); other == first {
		t.Error("過不去的出口要換掉")
	}
	b.noWay = map[place]time.Time{}
	b.at, b.exit = point{32571, 32676}, exit{}
	first = leg(now)
	b.learnDeath(now)
	if other := leg(now.Add(time.Minute)); other == first {
		t.Error("在路上倒下了，要改走另一個出口")
	}
	b.noWay = map[place]time.Time{}
	b.at, b.exit = point{32571, 32676}, exit{}
	first = leg(now)
	b.at = point{32535, 32778}
	if other := leg(now.Add(exitFor + time.Second)); other == first {
		t.Error("太久沒走到，要重新選")
	}
}

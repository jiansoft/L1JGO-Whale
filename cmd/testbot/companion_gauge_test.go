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
	plain, rich := knight(148, 6, -22), knight(66, 8, -75)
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

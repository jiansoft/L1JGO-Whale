package main

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// reachableFrom 判斷城門都照現在的樣子時，從 from 走不走得到 to。
func (b *companion) reachableFrom(mapID int16, from, to point) bool {
	b.mapID, b.at = mapID, from
	way := findPathWithin(from, to, 1, surveyPad, b.opening(to, nil), func(point) int32 { return 0 })
	return walked(from, way).distance(to) <= 1
}

// crown 讓 clan 成為城主。
func (w *warroom) crown(castle int32, clan string, next time.Time) {
	w.change(castle, func(s *battle) { s.owner, s.ownerAt, s.next = clan, time.Now(), next })
}

// 守城門的位置都在門的裡面，門關著時外面的人走不到，而且留了一條路。
func TestGatePostsAreInside(t *testing.T) {
	b := army(t, "甲盟", 30, 1)[0]
	b.sieging = true
	guarded := 0
	for _, hold := range b.crew.book.holds {
		if len(hold.posts) != len(hold.gates) {
			t.Fatalf("%s城 有 %d 道門，卻有 %d 組位置", hold.name, len(hold.gates), len(hold.posts))
		}
		for i, posts := range hold.posts {
			if len(posts) < gateLeast {
				t.Errorf("%s城 第 %d 道門後面只站得下 %d 個人", hold.name, i, len(posts))
				continue
			}
			guarded++
			for _, spot := range []point{posts[0], posts[len(posts)-1]} {
				b.crew.shutGates(hold.id)
				if b.reachableFrom(hold.mapID, hold.muster, spot) && len(hold.posts) == 1 { // 奇巖的外門還有一條很遠的路可以繞
					t.Errorf("%s城 的 %v 在門的外面", hold.name, spot)
				}
				for _, w := range hold.gates[:i+1] {
					w.open.Store(true)
				}
				if !b.reachableFrom(hold.mapID, hold.muster, spot) {
					t.Errorf("%s城 門開著時還是走不到 %v", hold.name, spot)
				}
			}
		}
		b.crew.shutGates(hold.id)
	}
	if guarded < 6 {
		t.Errorf("只有 %d 道門有人守", guarded)
	}
}

// 開戰前先進城：請守門人開門、站到門後面；開戰後門關上也不離開，門破了退到塔邊。
func TestGarrisonEntersBeforeWar(t *testing.T) {
	now := time.Now()
	troops := army(t, "甲盟", 26, 8)
	lord, knight := troops[0], troops[1]
	book, w := lord.crew.book, &lord.crew.war
	hold := book.hold(kent)
	w.crown(kent, "甲盟", now.Add(2*time.Hour))
	if _, _, ok := knight.siege(now); ok || knight.mustering(now) {
		t.Fatal("還早，先去練功")
	}
	if !knight.bracing(now) || knight.thirstyBelow() != siegeLow {
		t.Error("快開戰了要多帶水")
	}
	w.crown(kent, "甲盟", now.Add(guardEarly-time.Minute))
	lord.siege(now)
	if c, ok := w.campaign("甲盟"); !ok || !c.defend || c.castle != kent {
		t.Fatalf("要提早去守城：%+v", c)
	}
	keeper := book.helpers[hold.gates[0].keeper][0]
	knight.at = point{keeper.at.x, keeper.at.y + 1}
	knight.actors[950] = actor{at: keeper.at, name: keeper.nameID}
	knight.nextVanish = now.Add(time.Hour)
	pkt, _, _ := knight.siege(now)
	if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_HACTION {
		t.Fatalf("要請守門人開門：%v", pkt)
	}
	if r := packet.NewReader(pkt.RawBytes()); r.ReadD() != 950 || r.ReadS() != "openigate" {
		t.Error("說錯話了")
	}
	hold.gates[0].open.Store(true)
	for range 400 {
		knight.siege(now)
	}
	spot, ok := knight.gatePost(hold, false)
	if !ok || knight.at != spot {
		t.Fatalf("要站到門後面的 %v，卻在 %v", spot, knight.at)
	}
	if _, ok := lord.gatePost(hold, false); ok {
		t.Error("盟主守塔就好")
	}
	taken, tower := map[point]bool{}, 0
	for _, b := range troops[1:] {
		b.siege(now)
		if spot, ok := b.gatePost(hold, false); !ok {
			tower++
		} else if taken[spot] {
			t.Errorf("%s 和別人站同一格 %v", b.charName, spot)
		} else {
			taken[spot] = true
		}
	}
	if tower == 0 || len(taken) <= tower {
		t.Errorf("%d 個人守門、%d 個人守塔", len(taken), tower)
	}

	lord.observe(warNews(eventWarBegin, kent))
	if hold.gates[0].open.Load() || knight.mustering(now) {
		t.Fatal("開戰後城門會關上")
	}
	if knight.siege(now); knight.at != spot {
		t.Errorf("開戰後要留在門後面，卻走到 %v", knight.at)
	}
	hold.gates[0].open.Store(true)
	w.turn.Add(1)
	for range 400 {
		knight.siege(now)
	}
	if d := knight.at.distance(hold.tower); d > 12 {
		t.Errorf("門破了要退到塔邊，還差 %d 格", d)
	}
}

// 過了時間還沒開戰就回去練功，不要一直等。
func TestGarrisonGivesUpWaiting(t *testing.T) {
	now := time.Now()
	troops := army(t, "甲盟", 26, 4)
	w := &troops[0].crew.war
	w.crown(kent, "甲盟", now.Add(time.Minute))
	troops[0].siege(now)
	troops[1].siege(now)
	if !troops[1].sieging {
		t.Fatal("要去守城")
	}
	later := now.Add(time.Minute + lateStart)
	troops[0].nextPlan = time.Time{}
	troops[0].siege(later)
	if _, ok := w.campaign("甲盟"); ok {
		t.Error("沒有開戰，要解散")
	}
}

// 隔著關著的城門時，近戰不繞出去追，弓箭手照樣射。
func TestGuardsHoldTheGate(t *testing.T) {
	const foe = 7001
	now := time.Now()
	troops := army(t, "甲盟", 26, 4)
	lord, knight, archer := troops[0], troops[1], troops[2]
	hold := lord.crew.book.hold(kent)
	lord.crew.war.crown(kent, "甲盟", time.Time{})
	lord.observe(warNews(eventWarBegin, kent))
	lord.siege(now)
	gate := hold.gates[0]
	for _, b := range []*companion{knight, archer} {
		b.stands(foe, 0, point{gate.at.x - 2, gate.at.y}, 0, "敵盟")
		b.actors[foe] = func(a actor) actor { a.player = true; return a }(b.actors[foe])
		b.siege(now)
		b.at, _ = b.gatePost(hold, true)
		b.nextAttack = time.Time{}
	}
	archer.bag = slices.DeleteFunc(archer.bag, func(it bagItem) bool { return it.id == 900 })
	archer.class = classElf
	archer.give(t, 902, 169, 1, " ($9)")
	archer.give(t, 903, arrowID, 500, " (500)")
	post := knight.at
	for range 5 {
		if pkt, _, _ := knight.siege(now); struckAt(pkt) == foe || knight.at != post {
			t.Fatalf("騎士打不到門外的人，要留在 %v，卻在 %v", post, knight.at)
		}
	}
	c, _ := lord.crew.war.campaign("甲盟")
	archer.at = point{gate.at.x + 3, gate.at.y}
	if !archer.seesAt(archer.actors[foe].at) {
		t.Skip("這裡看不到門外")
	}
	pkt, _, ok := archer.repel(hold, c, now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_FAR_ATTACK || packet.NewReader(pkt.RawBytes()).ReadD() != foe {
		t.Errorf("弓箭手要射門外的人：%v", pkt)
	}
}

// 城主走到守衛旁邊問攻城時間，問到了就記下來，並安排開戰前再去領一次錢。
func TestLordAsksWhenWarStarts(t *testing.T) {
	now := time.Now()
	lord := army(t, "甲盟", 26, 2)[0]
	lord.give(t, 930, adenaID, 5000, "")
	if _, _, ok := lord.inquire(now); ok {
		t.Fatal("沒有城堡，不用問")
	}
	lord.crew.war.crown(kent, "甲盟", time.Time{})
	lord.keep, lord.nextAudit = kent, now.Add(3*time.Hour)
	if _, _, ok := lord.inquire(now); !ok || lord.trip.why != whyInquire || !lord.trip.apart {
		t.Fatalf("要去找守衛，正在 %q", lord.trip.why)
	}
	guard := lord.crew.book.helpers[keepGuards[kent][0]][2]
	lord.at = point{guard.at.x + 1, guard.at.y}
	lord.actors[960] = actor{at: guard.at, name: guard.nameID}
	if pkt, _, ok := lord.inquire(now); !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DIALOG {
		t.Fatal("先和守衛說話")
	}
	if r := lord.queued(t); r.ReadD() != 960 || r.ReadS() != "askwartime" {
		t.Error("要問攻城時間")
	}
	if _, _, ok := lord.inquire(now); !ok {
		t.Error("等他回答")
	}
	next := now.Add(3 * time.Hour).Truncate(time.Minute)
	page := func(words ...string) []byte {
		w := packet.NewWriterWithOpcode(packet.S_OPCODE_HYPERTEXT)
		w.WriteD(960)
		w.WriteS("ktguard7")
		w.WriteH(1)
		w.WriteH(uint16(len(words)))
		for _, s := range words {
			w.WriteS(s)
		}
		return w.Bytes()
	}
	n := strconv.Itoa
	lord.observe(page("", "看", "不", "懂", "的", "字"))
	if !lord.realm().next.IsZero() {
		t.Error("看不懂的不要記")
	}
	lord.observe(page("", n(next.Year()), n(int(next.Month())), n(next.Day()), n(next.Hour()), n(next.Minute())))
	if got := lord.realm().next; !got.Equal(next) {
		t.Fatalf("攻城時間記成 %v，應該是 %v", got, next)
	}
	if !lord.nextAudit.Equal(next.Add(-lastAudit)) {
		t.Errorf("開戰前要再去領一次錢，卻排在 %v", lord.nextAudit)
	}
	if _, _, ok := lord.inquire(now); ok {
		t.Error("問到了就不用再問")
	}

	lord.crew.war.crown(kent, "甲盟", now.Add(-time.Hour)) // 打完了，要問下一次
	lord.inquire(now)
	if _, _, ok := lord.inquire(now.Add(choreWait + time.Second)); ok || !now.Before(lord.nextInquiry) {
		t.Error("沒有回答，晚一點再來")
	}
}

// 有城的血盟：盟主馬上把稅金存進血盟倉庫，盟員照需要領，先算水再算想買的東西；沒缺就不領。
func TestCastleClanSpendsTax(t *testing.T) {
	_, god, lord, mate, now := temple(t)
	f := &lord.crew.fund
	lord.crew.war.crown(kent, wolfName, time.Time{})
	lord.keep = kent
	lord.holds(t, 131_000)
	lord.levy = 130_000
	lord.at = point{lord.at.x + 3, lord.at.y}
	pkt, _, _ := lord.bank(now)
	if kind, _, _, qty := lord.opens(t, pkt, 0); kind != vaultPut || qty != 130_000 {
		t.Fatalf("要把稅金全部存進去，卻是 %d：%d", kind, qty)
	}
	lord.holds(t, 1000)
	if lord.bank(now); lord.levy != 0 {
		t.Errorf("存好了，卻還有 %d 要存", lord.levy)
	}

	mate.standing = world.ClanRankProbation
	mate.holds(t, 3000)
	mate.str, mate.con = 18, 18
	mate.desire = ambition{}
	water := min(siegeFull-mate.potions(), mate.canCarry()) * bottleGold
	if water <= 3000 || mate.shortfall() != water-3000 {
		t.Fatalf("水錢要 %d，還差 %d", water, mate.shortfall())
	}
	pkt, _, _ = mate.dole(now)
	if kind, _, _, qty := mate.opens(t, pkt, 130_000); kind != vaultTake || qty != min(water-3000, 130_000/keepPart) {
		t.Fatalf("盟員領的是 %d：%d", kind, qty)
	}
	mate.holds(t, 3000+water)
	mate.dole(now)
	if f.Doled == 0 || mate.shortfall() != 0 {
		t.Errorf("領到了，還差 %d", mate.shortfall())
	}
	if _, _, ok := mate.dole(now.Add(keepRest + time.Second)); ok {
		t.Error("不缺錢就不用領")
	}
	mate.desire = ambition{item: weaponScrollID, price: 75_000}
	if _, _, ok := mate.dole(now.Add(keepRest + time.Second)); !ok || mate.draw != 130_000/keepPart && mate.draw != f.pot(wolfName)/keepPart {
		t.Errorf("想買東西就再領，要領 %d", mate.draw)
	}
	if mate.wishName() != mate.crew.book.items.Get(weaponScrollID).Name {
		t.Errorf("想買的是 %s", mate.wishName())
	}

	god.crew.war.crown(sharedKeep, templeName, time.Time{})
	if god.endowed() || !mate.endowed() {
		t.Error("狄亞得的稅金是要分給別人的，自己不能花")
	}
	if mate.count(adenaID) > stockGold && mate.growing() && mate.stockUpTo() != siegeFull {
		t.Errorf("守城的人水要帶到 %d 瓶", siegeFull)
	}
}

// 分紅不給有城堡的血盟，盟員平均等級低的先送。
func TestDividendGoesToTheNeedy(t *testing.T) {
	zeus, god, lord, mate, now := temple(t)
	f := &zeus.crew.fund
	weak, rich := fighter(t, 12, 200), fighter(t, 30, 400)
	for i, b := range []*companion{weak, rich} {
		b.crew, b.id, b.charName = lord.crew, int32(21+i), []string{"新手盟主", "有城的盟主"}[i]
		b.clan, b.standing, b.class = []string{"新手盟", "有城盟"}[i], world.ClanRankPrince, classRoyal
		b.mode, b.mapID, b.at = modeFree, 4, point{god.at.x + 200, god.at.y}
		b.crew.members[b.charName] = b
	}
	god.standing = world.ClanRankGuardian
	tell(now, zeus, god, lord, mate, weak, rich)
	zeus.crew.war.crown(kent, "有城盟", time.Time{})
	zeus.crew.war.crown(sharedKeep, templeName, time.Time{})
	zeus.crew.allHere.Store(true)
	f.see(templeName, 10_000)
	zeus.apportion(now)
	if f.Clans != 2 || f.Share != 5000 || f.Levels["有城盟"] != 0 || f.Levels["新手盟"] != 12 {
		t.Fatalf("應該只分給沒有城堡的兩個血盟：%+v", f.ledger)
	}
	if want := (int32(lord.level) + int32(mate.level)) / 2; f.Levels[wolfName] != want {
		t.Errorf("平均等級是 %d，應該是 %d", f.Levels[wolfName], want)
	}
	if !god.takeJob(now) || god.parcel.to != weak.charName {
		t.Errorf("等級低的先送，雖然比較遠，卻要送給 %s", god.parcel.to)
	}
	f.drop(god.charName)
	god.parcel, god.nextParcel = parcel{}, time.Time{}
	delete(f.Levels, "新手盟")
	if !god.takeJob(now) || god.parcel.to != lord.charName {
		t.Errorf("不在名單上的不送，卻要送給 %s", god.parcel.to)
	}
}

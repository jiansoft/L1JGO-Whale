package main

import (
	"path/filepath"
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
	way := findPathWithin(from, to, 1, surveyPad, b.opening(to, nil), noToll)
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
	if _, _, ok := lord.inquire(now.Add(choreWait + time.Second)); ok || !now.Before(lord.inquiry.next) {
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

	god.crew.war.crown(diad, templeName, time.Time{})
	if !god.endowed() || !mate.endowed() {
		t.Error("每一座城的稅金都給自己的血盟花")
	}
	if mate.count(adenaID) > stockGold && mate.growing() && mate.stockUpTo() != siegeFull {
		t.Errorf("守城的人水要帶到 %d 瓶", siegeFull)
	}
}

// 在歐姆地監的村莊重生、身上沒有水的城主，先請傳送師送去買水，不要就這樣走出村莊去問攻城時間；沒錢的先養血。
func TestLordBuysWaterBeforeAsking(t *testing.T) {
	now := time.Now()
	lord := army(t, "甲盟", 26, 2)[0]
	lord.crew.war.crown(kent, "甲盟", time.Time{})
	lord.keep, lord.nextAudit = kent, now.Add(3*time.Hour)
	lord.entered, lord.veteran, lord.mode, lord.level, lord.con = true, true, modeFree, 50, 18
	lord.mapID, lord.at, lord.hp, lord.maxHP = oumMap, point{32800, 32800}, 70, 577
	if !lord.crew.maps.IsSafetyZone(lord.mapID, lord.at.x, lord.at.y) {
		t.Fatal("這裡應該是村莊")
	}
	lord.lose(901) // army 給的水
	lord.give(t, 930, adenaID, 1000, "")
	if !lord.recuperate(now) {
		t.Error("付不起傳送費又沒有水，要先在村裡養血")
	}
	lord.lose(930)
	lord.give(t, 930, adenaID, 300000, "")
	if lord.recuperate(now) {
		t.Error("有錢就去買水，不用在這裡等")
	}
	if _, _, ok := lord.inquire(now); ok {
		t.Error("沒有水就要走出村莊去問攻城時間")
	}
	if _, _, ok := lord.shopping(now, shopFar); !ok || lord.trip.why != whyShop || len(lord.trip.legs) == 0 || lord.trip.legs[0].stepped() {
		t.Errorf("要請村裡的傳送師送去買水，卻是 %q %v", lord.trip.why, lord.trip.legs)
	}
	lord.dropPlans()
	lord.give(t, 931, healPotionID, 40, " (40)")
	if _, _, ok := lord.inquire(now); !ok {
		t.Error("有水就可以去問")
	}
}

// atWindwood 是站在風木城北門外的城主，城門都關著，看得到每一個守衛與守門人。
func atWindwood(t *testing.T) (b *companion, gates map[int32]*bulwark, guards map[int32]point, now time.Time) {
	t.Helper()
	const windwood = 3
	b, now = lordOf(t)
	b.onTerrain(t)
	if err := testForts(); err != nil {
		t.Fatal(err)
	}
	b.crew.war.crown(kent, "", time.Time{})
	b.crew.war.crown(windwood, b.clan, time.Time{})
	b.keep, b.mapID, b.at = windwood, 4, point{32701, 33406}
	b.give(t, 812, adenaID, 5000, " (5000)")
	b.give(t, 813, healPotionID, 20, " (20)")
	hold := b.crew.book.hold(windwood)
	gates, guards = map[int32]*bulwark{}, map[int32]point{}
	id := int32(600)
	for at, w := range b.crew.book.bulwarks {
		if !hold.holds(at.mapID, w.at) {
			continue
		}
		w.open.Store(false)
		t.Cleanup(func() { w.open.Store(false) })
		for _, s := range b.crew.book.helpers[w.keeper] {
			b.actors[id], gates[id] = actor{at: s.at, name: s.nameID}, w
			id++
		}
	}
	for _, s := range b.crew.book.helpers[keepGuards[windwood][0]] {
		b.actors[id], guards[id] = actor{at: s.at, name: s.nameID}, s.at
		id++
	}
	return b, gates, guards, now
}

// askGuard 讓城主一直走到問了守衛為止，回傳請人開了幾道門、穿過關著的門幾次、問的是哪一個守衛。
func (b *companion) askGuard(t *testing.T, gates map[int32]*bulwark, now time.Time) (opened, walls int, guard int32) {
	t.Helper()
	for range 600 {
		now = now.Add(time.Second)
		from := b.at
		pkt, _, ok := b.inquire(now)
		if !ok {
			t.Fatalf("在 %v 就放棄了，開了 %d 道門", b.at, opened)
		}
		for _, w := range gates {
			if !w.open.Load() && w.parts(from, b.at) {
				walls++
			}
		}
		if !b.inquiry.at.IsZero() {
			r := b.queued(t)
			if guard = r.ReadD(); r.ReadS() != "askwartime" {
				t.Error("要問守衛攻城時間")
			}
			return opened, walls, guard
		}
		if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_HACTION {
			continue
		}
		r := packet.NewReader(pkt.RawBytes())
		if who := r.ReadD(); r.ReadS() == "openigate" && gates[who] != nil {
			gates[who].open.Store(true)
			opened++
		}
	}
	t.Fatalf("一直沒有走到守衛旁邊，停在 %v，開了 %d 道門", b.at, opened)
	return opened, walls, guard
}

// 直線最近的守衛站在關著的城門裡面，外面又沒有守門人時，改去找走得到的，不要在門口一直等。
func TestLordAsksAGuardHeCanReach(t *testing.T) {
	b, gates, guards, now := atWindwood(t)
	opened, walls, guard := b.askGuard(t, gates, now)
	if at := guards[guard]; opened != 0 || walls != 0 || at.y != 33441 {
		t.Errorf("南門外就有守衛，走過去問就好；卻問了 %v 的，開了 %d 道門，穿過關著的門 %d 次", at, opened, walls)
	}
}

// 走得到的守衛都不在時，請南門外的守門人開門，再走進去問；他不肯開就算了。
func TestLordPassesTheGateToAsk(t *testing.T) {
	b, gates, guards, now := atWindwood(t)
	for _, at := range guards {
		if at.y == 33441 {
			b.noWay[place{4, at}] = now.Add(time.Hour)
		}
	}
	opened, walls, guard := b.askGuard(t, gates, now)
	if at := guards[guard]; opened != 1 || walls != 0 || at.y > 33436 {
		t.Errorf("請守門人開南門再走進去問；卻問了 %v 的，開了 %d 道門，穿過關著的門 %d 次", at, opened, walls)
	}

	b, gates, guards, now = atWindwood(t)
	for _, at := range guards {
		if at.y == 33441 || at.x == 32585 { // 站在南門與西門外面的
			b.noWay[place{4, at}] = now.Add(time.Hour)
		}
	}
	for _, w := range gates {
		b.refused = append(b.refused, w)
	}
	if _, _, ok := b.inquire(now); ok || !b.inquiry.next.Equal(now.Add(inquireRest)) || b.trip.why != "" {
		t.Error("守門人都不肯開門，晚一點再來，不要一直請他")
	}
}

// 狄亞得的守衛要穿過整座地下洞穴才走得到：帶夠水才出發，路上水喝完了就先回去買，不要空手往前走。
func TestLordTakesWaterToTheFortress(t *testing.T) {
	now := time.Now()
	lord := army(t, "甲盟", 26, 2)[0]
	lord.crew.war.crown(diad, "甲盟", time.Time{})
	lord.keep, lord.nextAudit = diad, now.Add(3*time.Hour)
	lord.entered, lord.veteran, lord.mode, lord.level, lord.con = true, true, modeFree, 60, 18
	lord.lose(901) // army 給的水
	lord.give(t, 930, adenaID, 300000, "")
	lord.give(t, 931, healPotionID, siegeLow-1, "")
	if !lord.faraway() || !lord.bracing(now) || lord.thirstyBelow() != siegeLow || lord.stockUpTo() != siegeFull {
		t.Error("要走很危險的路，先多買一點水")
	}
	if _, _, ok := lord.inquire(now); ok {
		t.Error("水不夠先不要出發")
	}
	lord.give(t, 931, healPotionID, 1, "")
	if _, _, ok := lord.inquire(now); !ok || lord.trip.why != whyInquire {
		t.Fatal("水夠了就出發")
	}
	lord.lose(931)
	lord.give(t, 931, healPotionID, potionsLow+1, "")
	if _, _, ok := lord.inquire(now); !ok {
		t.Error("路上喝掉一些還是繼續走")
	}
	lord.lose(931)
	lord.give(t, 931, healPotionID, potionsLow, "")
	if _, _, ok := lord.inquire(now); ok || lord.trip.why != "" {
		t.Error("水喝完了，不要再往前走")
	}

	lord.crew.war.crown(diad, "甲盟", now.Add(24*time.Hour))
	if lord.bracing(now) {
		t.Error("問到了，不用多帶水")
	}
	lord.crew.war.crown(kent, "甲盟", time.Time{})
	lord.crew.war.crown(diad, "乙盟", time.Time{})
	lord.keep = kent
	if lord.faraway() || lord.bracing(now) {
		t.Error("肯特的守衛就在城門旁邊")
	}
}

// 問到的攻城時間要存下來：重新上線、或分開執行的另一批機器人，時間還沒到就不用再走一趟。
func TestRemembersWarTime(t *testing.T) {
	now := time.Now()
	dir := t.TempDir()
	first, second := army(t, "甲盟", 30, 2)[0], army(t, "甲盟", 30, 2)[0]
	for _, b := range []*companion{first, second} {
		b.crew.cfg.notes, b.crew.cfg.prefix = filepath.Join(dir, "notes.json"), "buddy"
	}
	first.crew.war.crown(kent, "甲盟", time.Time{})
	first.crew.passOn()
	next := now.Add(30 * time.Hour).Truncate(time.Minute)
	n := strconv.Itoa
	first.onWarTime(kent, []string{n(next.Year()), n(int(next.Month())), n(next.Day()), n(next.Hour()), n(next.Minute())}, now)
	if err := second.crew.recallAll(second.crew.cfg.notes); err != nil {
		t.Fatal(err)
	}
	if got := second.crew.war.battle(kent); !got.next.Equal(next) || got.owner != "甲盟" {
		t.Fatalf("重新上線要記得攻城時間與城主，卻是 %v %q", got.next, got.owner)
	}
	second.keep = kent
	if second.wonders(now) {
		t.Error("知道時間了，不用再去問")
	}
	later := next.Add(time.Hour)
	second.crew.war.change(kent, func(s *battle) { s.next = later })
	second.crew.listen(time.Now().Add(2 * hearEvery)) // 剛剛讀過，隔幾秒才會再讀
	if got := second.crew.war.battle(kent).next; !got.Equal(later) {
		t.Errorf("自己後來問到的不要被蓋掉，卻是 %v", got)
	}
	second.crew.war.change(kent, func(s *battle) { s.next = time.Time{} })
	second.crew.listen(next.Add(time.Second))
	if got := second.crew.war.battle(kent).next; !got.IsZero() {
		t.Errorf("過了的時間沒有用，卻記成 %v", got)
	}
}

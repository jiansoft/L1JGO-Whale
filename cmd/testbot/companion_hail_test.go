package main

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// prince 是站在銀騎士村裡、魔力剛好夠呼喚一個盟友的王族，和 trapped 同一個血盟。
func prince(t *testing.T, trapped *companion) *companion {
	t.Helper()
	if err := testForts(); err != nil {
		t.Fatal(err)
	}
	b := growingCompanion(t, classRoyal, 60)
	b.crew, b.charName, b.clan = trapped.crew, "王子", trapped.clan
	b.mode, b.mapID, b.at, b.hp, b.maxHP = modeFree, 4, point{33084, 33391}, 700, 700
	b.mp, b.maxMP = 30, 150
	b.teach(callClanID, 117)
	return b
}

// hailed 是最後排好要放的呼喚盟友叫的是誰；沒有時是空的。
func (b *companion) hailed() string {
	for i := len(b.tasks) - 1; i >= 0; i-- {
		if skill, _ := casting(b.tasks[i].pkt); skill == callClanID {
			r := packet.NewReader(b.tasks[i].pkt.RawBytes())
			_, _ = r.ReadC(), r.ReadC()
			return r.ReadS()
		}
	}
	return ""
}

// 困在大洞穴又沒有水的人，血盟裡有人會呼喚盟友時就在村莊等，不和別人一起往外衝；王族在村莊裡對他放，他就答應。
func TestCalledOutOfTheCavern(t *testing.T) {
	now := time.Now()
	b := cavern(t)
	b.clan = "甲盟"
	royal := prince(t, b)
	if b.awaitCall(now) {
		t.Fatal("還不知道有誰會叫人")
	}
	b.observe(askPacket(askCallClan, ""))
	if answered(t, b) {
		t.Error("沒有困住的人不要被叫走")
	}
	if _, _, ok := royal.hail(now); ok || royal.hoarding(now) {
		t.Error("沒有人在等")
	}
	for _, name := range []string{"一", "二", "三", "四"} {
		b.crew.exodus.join(name, now)
	}
	b.hp = b.maxHP
	if _, _, ok := b.evacuate(now); !ok || b.trip.why != "" || !b.stayed.Equal(now) {
		t.Fatalf("有人會來叫，就算大家都要出發也留在村莊裡，卻是 %q", b.trip.why)
	}
	royal.mp = royal.maxMP
	if !royal.hoarding(now) || royal.buff(now, royal.id, royal.at) != nil {
		t.Error("有人在等，王族要把魔力留著")
	}
	if idle := now.Add(hailAlive + time.Second); royal.hoarding(idle) || royal.buff(idle, royal.id, royal.at) == nil {
		t.Error("沒有人在等了，照常放輔助魔法")
	}
	royal.teach(1)
	royal.hp = royal.maxHP / 2
	royal.give(t, 930, healPotionID, 20, "")
	if skill, _ := casting(royal.support(now)); skill == 1 {
		t.Error("有水就喝水，不要用魔力補血")
	}
	royal.lose(930)
	if skill, _ := casting(royal.support(now)); skill != 1 {
		t.Errorf("沒有水了還是要補血，卻放了 %d", skill)
	}
	royal.hp, royal.mp = royal.maxHP, 30

	now = now.Add(hailEvery * 2)
	heading := royal.heading
	ahead := royal.at.step(heading)
	royal.actors[700] = actor{at: ahead, name: "擋住的人", player: true}
	pkt, wait, ok := royal.errands(now)
	if !ok || pkt.RawBytes()[0] != packet.C_OPCODE_CHANGE_DIRECTION || royal.heading == heading || wait != hailPause {
		t.Fatal("面前站了人，先轉向空著的地方，再站著等他過來")
	}
	if got := royal.hailed(); got != b.charName {
		t.Errorf("叫的是 %q，應該是 %q", got, b.charName)
	}
	other := prince(t, b)
	if _, _, ok := other.hail(now); ok {
		t.Error("剛剛有人叫過了，不要大家都叫")
	}
	b.observe(askPacket(askCallClan, ""))
	if !answered(t, b) {
		t.Error("有人來叫了，要答應")
	}
	b.awaitCall(now.Add(hailAgain))
	if _, _, ok := other.hail(now.Add(hailAgain)); !ok {
		t.Error("一分鐘後他還在等，再叫一次")
	}
	if _, _, ok := royal.hail(now.Add(time.Second)); ok {
		t.Error("隔幾秒才看一次有沒有人在等")
	}
}

// 剛上線就在大洞穴裡、血又很少時，也要先知道自己該離開，馬上請人來叫，不要等血養滿。
func TestAsksForACallAtOnce(t *testing.T) {
	now := time.Now()
	b := cavern(t)
	b.clan, b.camp, b.hp = "甲盟", 0, b.maxHP/10
	prince(t, b).hail(now)
	b.crew.members[b.charName] = b
	b.report(now)
	if _, _, ok := b.evacuate(now); !ok || !b.stayed.Equal(now) || camps[b.camp].from < strongFrom {
		t.Errorf("要等人來叫：%v，基地 %d", b.stayed.Equal(now), b.camp)
	}
	b.camp = 0
	b.evacuate(now)
	if b.camp != 0 {
		t.Error("安排過了就照平常的時間重新安排")
	}
	b.nextEnlist, b.mapID, b.at = time.Time{}, rally.mapID, rally.at
	b.evacuate(now)
	if b.camp != 0 {
		t.Error("不在大洞穴裡，照平常的時間安排就好")
	}
}

// 魔力不夠、不在大陸的村莊裡、在城堡範圍裡、正在被打，或四面都站了人時，先不叫。
func TestCallsOnlyFromAVillage(t *testing.T) {
	now := time.Now()
	b := cavern(t)
	b.clan = "甲盟"
	for _, tt := range []struct {
		name string
		bad  func(t *testing.T, royal *companion)
	}{
		{"魔力不夠", func(_ *testing.T, royal *companion) { royal.mp = 29 }},
		{"野外", func(_ *testing.T, royal *companion) { royal.at = point{33700, 32400} }},
		{"別的地圖的村莊", func(_ *testing.T, royal *companion) { royal.mapID, royal.at = cavernMap, point{32563, 32680} }},
		{"海音城的範圍", func(_ *testing.T, royal *companion) { royal.at = point{33561, 33315} }},
		{"正在被打", func(t *testing.T, royal *companion) {
			royal.actors[500] = actor{monster: true, at: royal.at.step(2), hp: 100, foe: royal.crew.book.foeNames["狼人"][0]}
			royal.foes[500] = foe{seen: now, mine: true}
		}},
		{"四面都是人", func(_ *testing.T, royal *companion) {
			for h := range byte(8) {
				royal.actors[int32(700+int(h))] = actor{at: royal.at.step(h), player: true}
			}
		}},
		{"不會這個魔法", func(_ *testing.T, royal *companion) { clear(royal.spells[:]) }},
		{"沒有血盟", func(_ *testing.T, royal *companion) { royal.clan = "" }},
		{"不是王族", func(_ *testing.T, royal *companion) { royal.class = classKnight }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b.crew.hails = hails{}
			b.crew.hails.attend(b.clan, now)
			b.awaitCall(now)
			royal := prince(t, b)
			if tt.name == "海音城的範圍" && !b.crew.maps.IsSafetyZone(4, 33561, 33315) {
				t.Fatal("這裡應該是安全區")
			}
			tt.bad(t, royal)
			if _, _, ok := royal.hail(now); ok || royal.hailed() != "" {
				t.Error("不該叫")
			}
			if _, _, ok := prince(t, b).hail(now); !ok {
				t.Error("條件都符合的人叫得到")
			}
		})
	}
}

// 等最久的人先叫；走了的人不叫；叫人的王族下線太久，或等太久了，就不再等。
func TestWaitsForACallOnlySoLong(t *testing.T) {
	now := time.Now()
	var h hails
	h.attend("甲盟", now)
	if h.wait("外人", "乙盟", now) {
		t.Error("乙盟沒有人會叫")
	}
	if !h.wait("先來的", "甲盟", now) || !h.wait("後來的", "甲盟", now.Add(time.Second)) {
		t.Fatal("甲盟有人會叫")
	}
	if got := h.next("乙盟", now.Add(time.Second)); got != "" {
		t.Errorf("不是自己血盟的人叫不動，卻叫了 %q", got)
	}
	at := now.Add(2 * time.Second)
	if first, second, third := h.next("甲盟", at), h.next("甲盟", at), h.next("甲盟", at); first != "先來的" || second != "後來的" || third != "" {
		t.Errorf("叫的順序是 %q %q %q", first, second, third)
	}
	if gone := now.Add(hailAlive + 2*time.Second); h.wanted("甲盟", gone) || h.next("甲盟", gone.Add(hailAgain)) != "" {
		t.Error("很久沒有出聲的人已經走了")
	}
	if h.wait("先來的", "甲盟", now.Add(hailFresh+time.Second)) {
		t.Error("會叫人的王族很久沒有出現了")
	}

	h = hails{}
	for past := time.Duration(0); past < hailPatient; past += hailAlive {
		h.attend("甲盟", now.Add(past))
		if !h.wait("先來的", "甲盟", now.Add(past)) {
			t.Fatal("還可以再等", past)
		}
	}
	h.attend("甲盟", now.Add(hailPatient))
	if h.wait("先來的", "甲盟", now.Add(hailPatient)) {
		t.Error("一直沒有人來叫，自己走")
	}
}

// 在大洞穴倒下太多次，掉到四十五級以下的人，也要離開。
func TestLeavesCavernBelowVeteranLevel(t *testing.T) {
	b := cavern(t)
	b.level, b.camp = 44, 0
	if !b.cavebound() {
		t.Error("基地在大陸的人不該留在大洞穴")
	}
}

// 王族在外面帶隊時也要讓大家知道會叫人；有人在等、魔力也夠了，就用卷軸回村莊叫，叫不到也不要一直來回跑。
func TestRoyalComesBackToCall(t *testing.T) {
	now := time.Now()
	b := cavern(t)
	b.clan, b.hp = "甲盟", b.maxHP
	royal := prince(t, b)
	royal.at, royal.crew.cfg.goal = point{33700, 32400}, 70 // 還在練功
	royal.give(t, 940, homeScrollID, 3, "")
	royal.volunteer(now)
	if _, _, ok := royal.rescue(now); ok {
		t.Fatal("沒有人在等，不用回去")
	}
	if _, _, ok := b.evacuate(now); !ok || !b.stayed.Equal(now) {
		t.Fatal("王族在外面，困住的人也要知道他會來叫")
	}
	royal.mp = 29
	if _, _, ok := royal.rescue(now); ok {
		t.Error("魔力還不夠，先不要回去")
	}
	royal.mp = 30
	pkt, _, ok := royal.rescue(now)
	if !ok || pkt.RawBytes()[0] != packet.C_OPCODE_USE_ITEM {
		t.Fatal("魔力夠了，用卷軸回村莊")
	}
	if _, _, ok := royal.rescue(now.Add(hailAlive / 2)); ok {
		t.Error("剛回去過，不要一直來回跑")
	}
	royal.at, royal.rescueAt = point{33084, 33391}, time.Time{}
	if _, _, ok := royal.rescue(now); !ok || royal.hailed() != b.charName {
		t.Errorf("在村莊裡就直接叫，卻叫了 %q", royal.hailed())
	}
	royal.volunteer(now.Add(hailOffer / 2))
	if royal.awaitCall(now) {
		t.Error("會叫人的就是自己，不要等")
	}
}

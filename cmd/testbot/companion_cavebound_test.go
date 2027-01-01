package main

import (
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// cavern 是一個 60 級、基地在大陸，卻困在大洞穴村莊裡的人。
func cavern(t *testing.T) *companion {
	t.Helper()
	b := fighter(t, 60, 830)
	b.onTerrain(t)
	b.veteran, b.mode, b.con, b.camp, b.level, b.exp = true, modeFree, 18, 24, 60, 400_000_000
	b.mapID, b.at = cavernMap, point{32563, 32680}
	b.lose(healPotionID)
	b.bag = slices.DeleteFunc(b.bag, func(it bagItem) bool { return it.heals > 0 })
	b.give(t, 903, adenaID, 100_000, "")
	return b
}

// 困在大洞穴的人先在村莊養血，等人一起從東邊的洞口跑出去：一個人時路上不打怪；快倒下才用卷軸回村莊，撐得到洞口就直接衝。
func TestRunsOutOfCavern(t *testing.T) {
	now, exit := time.Now(), point{32706, 32637}
	b := cavern(t)
	b.hp, b.crew.exodus.off = 400, now // 就算別人剛出發
	if pkt, _, ok := b.evacuate(now); !ok || b.trip.why != "" || pkt != nil && pkt.Bytes()[0] == packet.C_OPCODE_USE_ITEM {
		t.Fatal("血還沒養滿，在安全的村莊裡等")
	}
	b.hp, b.crew.exodus.off = 800, time.Time{}
	if pkt, _, ok := b.evacuate(now); !ok || b.trip.why != "" || pkt != nil && pkt.Bytes()[0] == packet.C_OPCODE_USE_ITEM {
		t.Fatal("血夠了，但只有一個人，先等別人")
	}
	for _, name := range []string{"一", "二", "三", "四"} {
		b.crew.exodus.join(name, now)
	}
	if _, _, ok := b.evacuate(now); !ok || b.trip.why != whyLeave || b.trip.legs[0].at != exit {
		t.Fatalf("人夠了就一起從東邊的洞口出去：%+v", b.trip)
	}
	b.report(now)
	if !b.crew.posts[b.charName].leaving {
		t.Error("要讓別人知道自己正要離開")
	}

	b.at = point{32640, 32655}
	b.actors[500] = actor{monster: true, foe: &data.NpcTemplate{NpcID: 1, Level: 32, HP: 300, AtkSpeed: 1000, Agro: true}, at: b.at.step(2), hp: 100}
	b.foes[500] = foe{seen: now, mine: true}
	b.target = 500
	if _, _, ok := b.evacuate(now); !ok || b.target != 0 || b.trip.why != whyLeave {
		t.Error("路上被打也繼續跑，不要停下來打怪")
	}
	b.give(t, 910, homeScrollID, 2, "")
	b.gashes = []gash{{now, 300}}
	b.hp = 400
	if pkt, _, ok := b.evacuate(now); !ok || pkt != nil && pkt.Bytes()[0] == packet.C_OPCODE_USE_ITEM {
		t.Error("還不到最後關頭，繼續跑；太早退會一直出不去")
	}
	b.hp = 250
	if pkt, _, ok := b.evacuate(now); !ok || pkt.Bytes()[0] != packet.C_OPCODE_USE_ITEM || b.trip.why != "" {
		t.Error("再幾秒就要倒下，離洞口還很遠，用卷軸回村莊")
	}
	near := func() {
		b.trip = journey{why: whyLeave, legs: []gate{{mapID: cavernMap, at: exit, toMap: cavernPass}}, place: camps[24].place, by: now.Add(time.Minute), spot: -1}
		b.at, b.nextVanish = point{32700, 32640}, time.Time{}
		b.ran = lap{b.at, now}
	}
	near()
	b.hp = 250
	if pkt, _, ok := b.evacuate(now); ok && pkt != nil && pkt.Bytes()[0] == packet.C_OPCODE_USE_ITEM {
		t.Error("洞口就在眼前，撐得到，直接衝出去")
	}
	near()
	b.hp = 100
	if pkt, _, _ := b.evacuate(now); pkt == nil || pkt.Bytes()[0] != packet.C_OPCODE_USE_ITEM {
		t.Error("剩幾步也撐不到了，用卷軸回村莊")
	}
	near()
	b.hp, b.ran.when = 250, now.Add(-blockedFor-time.Second)
	if pkt, _, _ := b.evacuate(now); pkt == nil || pkt.Bytes()[0] != packet.C_OPCODE_USE_ITEM {
		t.Error("被圍住走不動了，洞口再近也過不去")
	}
	near()
	b.at, b.gashes, b.trip.by = point{32640, 32655}, nil, now.Add(-time.Second)
	if _, _, ok := b.evacuate(now); ok || b.trip.why != "" || !b.noWay[place{cavernMap, exit}].IsZero() {
		t.Error("一路打怪才會逾時，下次還是走這個洞口")
	}
}

// 沒水的人湊滿五個再一起走，剛出發時準備好的也跟上；不再等的人不算；等太久就自己走。
func TestLeavesCavernTogether(t *testing.T) {
	now := time.Now()
	var e exodus
	for _, name := range []string{"一", "二", "三", "四", "一"} {
		if e.join(name, now) {
			t.Error("才四個人", name)
		}
	}
	if !e.join("五", now) || !e.join("一", now.Add(time.Second)) || !e.join("遲到的", now.Add(2*time.Second)) {
		t.Error("滿五個就一起走，晚兩秒的也跟上")
	}
	if e.join("二", now.Add(exodusGrace)) {
		t.Error("大家都走遠了，等下一批")
	}

	e = exodus{}
	for _, name := range []string{"一", "二", "三", "四"} {
		e.join(name, now)
	}
	if e.join("五", now.Add(exodusWait/10+time.Second)) {
		t.Error("其他人早就不等了")
	}

	e = exodus{}
	for past := time.Duration(0); past < exodusWait; past += 30 * time.Second {
		if e.join("一", now.Add(past)) {
			t.Fatal("還可以再等一下", past)
		}
	}
	if e.join("一", now.Add(exodusWait)) {
		t.Error("一個人走不到洞口，繼續等")
	}
	if e.join("二", now.Add(exodusWait)) || !e.join("一", now.Add(exodusWait)) {
		t.Error("等很久了，有一個伴就走")
	}
}

// 身邊有兩個以上也要離開的人，就合力清掉附近的怪物：血最少的先打，差不多時打原來的；只有一個人時直接跑。
func TestSweepsTheWayOutTogether(t *testing.T) {
	now := time.Now()
	b := cavern(t)
	b.at, b.hp = point{32640, 32655}, b.maxHP
	fierce, meek := &data.NpcTemplate{NpcID: 1, Level: 32, HP: 300, AtkSpeed: 1000, Agro: true}, &data.NpcTemplate{NpcID: 2, Level: 32, HP: 300, AtkSpeed: 1000}
	b.actors[500] = actor{monster: true, foe: fierce, at: b.at.step(2), hp: 100}
	b.actors[501] = actor{monster: true, foe: fierce, at: b.at.step(6), hp: 40}
	b.actors[502] = actor{monster: true, foe: meek, at: b.at.step(4), hp: 10}
	b.actors[503] = actor{monster: true, foe: fierce, at: point{b.at.x + sweepRange + 1, b.at.y}, hp: 5}
	b.actors[504] = actor{monster: true, foe: fierce, at: b.at.step(0), hp: 5, hidden: true}
	here := post{mapID: cavernMap, at: b.at, leaving: true, when: now}
	b.crew.posts = map[string]post{b.charName: here, "一": here}
	if b.sweep(0, now) != 0 {
		t.Error("身邊只有一個人，打不完，直接跑")
	}
	stay, far, gone := here, here, here
	stay.leaving, far.at, gone.when = false, point{b.at.x + 20, b.at.y}, now.Add(-time.Minute)
	b.crew.posts["二"], b.crew.posts["三"], b.crew.posts["四"] = stay, far, gone
	if b.sweep(0, now) != 0 {
		t.Error("沒有要走的、離很遠的、下線的都幫不上忙")
	}
	b.crew.posts["五"] = here
	if got := b.sweep(500, now); got != 501 {
		t.Errorf("先打血最少又會主動打人的，選了 %d", got)
	}
	hurt := b.actors[501]
	hurt.hp = 97
	b.actors[501] = hurt
	if got := b.sweep(500, now); got != 500 {
		t.Errorf("差不多時打原來的，選了 %d", got)
	}

	b.crew.exodus.off = now
	b.trip = journey{why: whyLeave, legs: []gate{{mapID: cavernMap, at: point{32706, 32637}, toMap: cavernPass}}, place: camps[24].place, by: now.Add(time.Second), spot: -1}
	b.ran = lap{b.at, now}
	if _, _, ok := b.evacuate(now); !ok || b.target == 0 || !b.trip.by.After(now.Add(30*time.Second)) {
		t.Errorf("停下來一起打（目標 %d），打怪的時間不算在路上", b.target)
	}
	delete(b.crew.posts, "五")
	if _, _, ok := b.evacuate(now.Add(time.Second)); !ok || b.target != 0 {
		t.Error("同伴走了，繼續跑")
	}
}

// 出發時把加速和勇敢藥水都喝了，不用等遇到怪；路被怪物擋住時打開一條路。
func TestHurriesOutOfCavern(t *testing.T) {
	now := time.Now()
	b := cavern(t)
	b.hp = b.maxHP
	b.give(t, 911, longHasteID, 2, " (2)")
	b.give(t, 912, bravePotionID, 2, " (2)")
	if b.boost(now) != nil {
		t.Error("還在村裡養血，先不要喝")
	}
	b.crew.exodus.off = now // 別人剛出發，馬上跟上
	b.evacuate(now)
	if b.trip.why != whyLeave || used(b.boost(now)) != 912 {
		t.Error("出發就先喝勇敢藥水")
	}
	b.brave = 1
	if used(b.boost(now.Add(3*time.Second))) != 911 {
		t.Error("接著喝加速藥水")
	}
	if b.blocker() != 0 {
		t.Error("前面沒有怪物")
	}
	b.actors[500] = actor{monster: true, foe: &data.NpcTemplate{NpcID: 1, Level: 32, HP: 300, AtkSpeed: 1000, Agro: true}, at: b.at.step(b.path.steps[0]), hp: 100}
	if b.blocker() != 500 {
		t.Error("下一步站了怪物")
	}
	b.path.steps = nil
	if b.blocker() != 0 {
		t.Error("還沒有路，不知道誰擋住")
	}
}

// 在野外沒有卷軸又殘血的先找地方坐下來；有卷軸的回村莊再出發。穿過通道時快撐不住也回村莊。錢只夠搭傳送的照樣出得來。
func TestRestsOrReturnsBeforeLeavingCavern(t *testing.T) {
	now := time.Now()
	b := cavern(t)
	b.at, b.hp = point{32640, 32655}, 300
	if _, _, ok := b.evacuate(now); ok {
		t.Error("殘血、沒有卷軸也沒有人打他，先休息")
	}
	b.give(t, 910, homeScrollID, 2, "")
	if pkt, _, ok := b.evacuate(now); !ok || pkt.Bytes()[0] != packet.C_OPCODE_USE_ITEM {
		t.Error("有卷軸就先回村莊")
	}
	if pkt, _, _ := b.evacuate(now.Add(time.Second)); pkt != nil && pkt.Bytes()[0] == packet.C_OPCODE_USE_ITEM {
		t.Error("卷軸剛用過，還沒送到之前不要再用一張")
	}

	b = cavern(t)
	b.give(t, 910, homeScrollID, 2, "")
	b.mapID, b.at, b.hp, b.gashes = cavernPass, point{32768, 32791}, 200, []gash{{now, 200}}
	b.actors[500] = actor{monster: true, foe: &data.NpcTemplate{NpcID: 1, Level: 32, HP: 300, AtkSpeed: 1000, Agro: true}, at: b.at.step(2), hp: 100}
	b.foes[500] = foe{seen: now, mine: true}
	if pkt, _, ok := b.evacuate(now); !ok || pkt == nil || pkt.Bytes()[0] != packet.C_OPCODE_USE_ITEM {
		t.Error("通道裡快撐不住了，回村莊重來")
	}

	b = cavern(t)
	b.lose(903)
	b.give(t, 903, adenaID, 1200, "")
	b.hp, b.crew.exodus.off = b.maxHP, now
	if _, _, ok := b.evacuate(now); !ok || b.trip.why != whyLeave {
		t.Error("身上的錢夠搭一次傳送就出得來")
	}
}

// 一小時內有三個人在大洞穴倒下，還沒去的人就都先不要去；分散在幾小時裡的不算。已經在裡面撐得住的不用急著出來。
func TestCavernWarnsEveryone(t *testing.T) {
	now := time.Now()
	b := cavern(t)
	b.mapID, b.at = rally.mapID, rally.at
	den := camps[10].place
	if b.clan = "甲盟"; !slices.Contains(b.offLimits(now), den) {
		t.Error("血盟裡沒有王族會呼喚，進去就出不來，不要去")
	}
	b.crew.hails.attend(b.clan, now)
	for i, name := range []string{"一", "二", "三"} {
		b.crew.scars.add(name, now.Add(time.Duration(i-2)*50*time.Minute))
	}
	if slices.Contains(b.offLimits(now), den) {
		t.Error("一百分鐘內才倒下三個，還可以去")
	}
	b.crew.scars.add("四", now)
	if !slices.Contains(b.offLimits(now), den) || !slices.Contains(b.offLimits(now), camps[11].place) {
		t.Error("一小時內倒下三個，大家都先不要去")
	}
	if slices.Contains(b.offLimits(now), camps[24].place) {
		t.Error("大陸照樣可以去")
	}
	b.mapID = cavernMap
	if len(b.offLimits(now)) > 0 {
		t.Error("在裡面撐得住的不用急著出來")
	}
	b.mapID = rally.mapID
	b.crew.hails.attend(b.clan, now.Add(scarFor))
	if len(b.offLimits(now.Add(scarFor+time.Minute))) > 0 {
		t.Error("過了幾天可以再試")
	}
}

// 只有該離開的人才跑：基地在大洞穴而且還有水的、攻城的、等級不夠的、已經出來的都照常。
func TestWhoLeavesCavern(t *testing.T) {
	b := cavern(t)
	if !b.cavebound() {
		t.Fatal("基地在大陸的要離開")
	}
	for name, change := range map[string]func(){
		"基地在這裡，還有水":  func() { b.camp = 10; b.give(t, 920, healPotionID, 50, "") },
		"正在攻城":       func() { b.sieging = true },
		"已經在大陸":      func() { b.mapID = rally.mapID },
		"還沒安排基地":     func() { b.camp = 0 },
		"等級不夠，被帶進來的": func() { b.level, b.veteran = 40, false },
	} {
		b = cavern(t)
		change()
		if b.cavebound() {
			t.Error(name, "：不用跑")
		}
		if _, _, ok := b.evacuate(time.Now()); ok {
			t.Error(name, "：照常做自己的事")
		}
	}
	b = cavern(t)
	west := gate{mapID: cavernMap, toMap: fortressMap}
	if b.suitable(west) {
		t.Error("要離開的不走西邊，那裡會主動打人的怪物多好幾倍")
	}
	b.camp = 10
	b.hp, b.crew.exodus.off = b.maxHP, time.Now()
	if _, _, ok := b.evacuate(time.Now()); !ok || b.trip.mapID != rally.mapID {
		t.Errorf("水喝完了就出去買：%+v", b.trip)
	}
	b.give(t, 920, healPotionID, 50, "")
	if !b.suitable(west) {
		t.Error("在這裡練功的兩邊都能走")
	}
}

// 照實際掉血的速度判斷再幾秒會倒下；換裝備讓上限變少的不算，過了幾秒也不算。
func TestDoomedByBleeding(t *testing.T) {
	b := fighter(t, 60, 830)
	b.veteran, b.mode, b.exp = true, modeFree, 400_000_000
	now := time.Now()
	b.feel(700, b.maxHP, now)
	if b.doomed(now) {
		t.Error("五秒掉 130 點，還很安全")
	}
	b.feel(400, b.maxHP, now.Add(time.Second))
	if !b.doomed(now.Add(time.Second)) {
		t.Error("五秒掉 430 點，剩 400，再打下去就倒了")
	}
	if b.doomed(now.Add(time.Minute)) {
		t.Error("已經沒有人在打了")
	}
	b.gashes = nil
	b.feel(100, 500, now)
	if b.doomed(now) {
		t.Error("血量上限變了，不是受傷")
	}
}

// 血掉得很快，但旁邊的隊友一起打，撐得到怪物都倒下就不用走；一個人，或倒下一次損失很大的人照舊。
func TestHoldsOutUntilTheMonstersFall(t *testing.T) {
	for name, tt := range map[string]struct {
		level byte
		alone bool
		lost  int32
		want  bool
	}{
		"隊友一起打": {level: 26, lost: 150},
		"掉得太快":  {level: 26, lost: 390, want: true},
		"一個人":   {level: 26, lost: 150, alone: true, want: true},
		"高等的人":  {level: 50, lost: 150, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			team, now := delvers(t, classElf, classDragonKnight, classDarkElf)
			b := team[0]
			b.crew.cfg.goal, b.level, b.hp = 60, tt.level, 180
			for _, mate := range team[1:] {
				if mate.level = tt.level; tt.alone {
					mate.at.x += 2 * squadSoon
				}
			}
			reports(team, now)
			ogre := &data.NpcTemplate{NpcID: 1, Level: 20, HP: 400, STR: 20, AtkSpeed: 1500}
			ogre.HP = int32(12 * b.damageRate(ogre)) // 一個人要打十二秒
			b.actors[500] = actor{monster: true, foe: ogre, at: b.at.step(2), hp: 100}
			b.foes[500] = foe{seen: now, mine: true}
			b.gashes = []gash{{now, tt.lost}}
			if got := b.doomed(now); got != tt.want {
				t.Errorf("快倒了：%v，應該是 %v（幫手 %.1f）", got, tt.want, b.squadHelp(squadSoon))
			}
		})
	}
}

// 估計打得贏，血卻掉得很快時要逃；怪物馬上就倒了則不用。
func TestFleesWhenBleedingFast(t *testing.T) {
	now := time.Now()
	b := fighter(t, 60, 830)
	b.veteran, b.mode, b.exp = true, modeFree, 400_000_000
	weak := &data.NpcTemplate{NpcID: 1, Level: 20, HP: 400, AtkSpeed: 1500}
	b.actors[500] = actor{monster: true, foe: weak, at: b.at.step(2), hp: 100}
	b.foes[500] = foe{seen: now, mine: true}
	b.hp = 600
	if b.losing(now) {
		t.Fatal("弱的怪物，照資料算打得贏")
	}
	b.gashes = []gash{{now, 350}}
	if !b.losing(now) {
		t.Error("實際上血一直掉，要逃")
	}
	a := b.actors[500]
	a.hp = 1
	b.actors[500] = a
	weak.HP = 100
	if b.losing(now) {
		t.Error("怪物再一下就倒了，不用逃")
	}
}

// 大洞穴的通道分成三塊，互相走不過去。直線最近的出口在另外一塊時，不能當成走得到，一直往牆壁走。
func TestLeavesTheSplitPass(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		from  point
		opens bool
	}{{point{32768, 32791}, true}, {point{32808, 32794}, false}, {point{32801, 32853}, false}} {
		b := cavern(t)
		b.mapID, b.at = cavernPass, c.from
		trip, ok := b.tripTo(camps[24].place, townNear, whyLeave, now)
		if ok != c.opens {
			t.Errorf("從 %v 走得出去嗎：%v %+v", c.from, ok, trip.legs)
		}
		if b.trip = trip; ok && b.finish(t).mapID != rally.mapID {
			t.Errorf("從 %v 出發，最後停在圖 %d %v", c.from, b.mapID, b.at)
		}
	}
}

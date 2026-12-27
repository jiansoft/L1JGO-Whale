package main

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

const templeName, wolfName = "諸神殿堂", "蒼狼騎士團"

// temple 是城主宙斯、一個護衛、別的血盟的盟主和他的盟員，都在銀騎士村的倉庫旁邊。
func temple(t *testing.T) (zeus, god, lord, mate *companion, now time.Time) {
	t.Helper()
	lord, mate = squadOf(t)
	lord.class = classRoyal
	zeus, god = fighter(t, 60, eliteLife), fighter(t, 60, eliteLife)
	zeus.class, zeus.keep, zeus.charName, god.charName = classRoyal, sharedKeep, "宙斯", "護衛"
	now = time.Now()
	keeper, ok := lord.standNear(vaultKeeper, now)
	if !ok {
		t.Fatal("銀騎士村附近沒有倉庫管理員")
	}
	for i, b := range []*companion{zeus, god, lord, mate} {
		b.crew, b.id = lord.crew, int32(11+i)
		b.crew.members[b.charName] = b
		b.mode, b.mapID, b.at = modeFree, 4, point{keeper.at.x + int32(i), keeper.at.y + 1}
		b.clan, b.standing = wolfName, world.ClanRankPublic
		at, _ := b.standNear(vaultKeeper, now) // 村裡有兩個，各找最近的
		b.actors[900] = actor{at: at.at, name: at.nameID}
	}
	for _, b := range []*companion{zeus, god} {
		b.mentor, b.warden, b.clan = true, true, templeName
	}
	zeus.standing, lord.standing = world.ClanRankPrince, world.ClanRankPrince
	tell(now, zeus, god, lord, mate)
	return zeus, god, lord, mate, now
}

func tell(now time.Time, team ...*companion) {
	for _, b := range team {
		b.report(now)
	}
}

// holds 讓 b 身上剛好有這麼多錢。
func (b *companion) holds(t *testing.T, gold int32) {
	t.Helper()
	b.bag = slices.DeleteFunc(b.bag, func(it bagItem) bool { return it.info != nil && it.info.ItemID == adenaID })
	b.give(t, 800+b.id, adenaID, gold, "")
}

// opens 讓 b 打開血盟倉庫，看到裡面有 pot 金幣，回傳接下來送出的那一筆。
func (b *companion) opens(t *testing.T, pkt *packet.Writer, pot int32) (kind byte, count uint16, item, qty int32) {
	t.Helper()
	if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_HACTION {
		t.Fatalf("%s 應該請倉庫管理員打開血盟倉庫：%v", b.charName, pkt)
	}
	if r := packet.NewReader(pkt.RawBytes()); r.ReadD() != 900 || r.ReadS() != "retrieve-pledge" {
		t.Fatal("說錯話了")
	}
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_RETRIEVE_LIST)
	w.WriteD(900)
	w.WriteH(2)
	w.WriteC(vaultList)
	for id, name := range []string{"金幣袋", fmt.Sprintf("金幣 (%d)", pot)} {
		w.WriteD(int32(7000 + id))
		w.WriteC(0)
		w.WriteH(0)
		w.WriteC(1)
		w.WriteD(pot)
		w.WriteC(1)
		w.WriteS(name)
	}
	w.WriteD(vaultFee)
	b.observe(w.Bytes())
	r := b.queued(t)
	if r.ReadD() != 900 {
		t.Fatal("要向同一個倉庫管理員說")
	}
	kind, count = r.ReadC(), r.ReadH()
	if count > 0 {
		item, qty = r.ReadD(), r.ReadD()
	}
	return kind, count, item, qty
}

// 整個流程：城主存稅金 → 護衛領一份 → 交易給盟主 → 盟主存進自己的倉庫 → 缺錢的盟員去領。
func TestSharesCastleTax(t *testing.T) {
	zeus, god, lord, mate, now := temple(t)
	f := &zeus.crew.fund

	zeus.holds(t, 101_000)
	zeus.levy = 100_000
	pkt, _, _ := zeus.bank(now)
	if _, _, ok := zeus.bank(now); !ok {
		t.Error("還在等倉庫打開")
	}
	kind, _, item, qty := zeus.opens(t, pkt, 200)
	if kind != vaultPut || item != 811 || qty != 100_000 {
		t.Fatalf("要存 100000，卻是 %d：道具 %d 數量 %d", kind, item, qty)
	}
	zeus.holds(t, 1000)
	if _, _, ok := zeus.bank(now); ok || zeus.levy != 0 {
		t.Fatalf("存好了，身上不該再有要存的 %d", zeus.levy)
	}
	if zeus.bank(now); f.Share != 0 {
		t.Fatalf("大家還在陸續上線，先不要分：分給 %d 個血盟", f.Clans)
	}
	zeus.crew.allHere.Store(true)
	god.keep = 1
	if god.bank(now); f.Share != 0 {
		t.Fatal("只有狄亞得的城主能決定")
	}
	god.keep = 0
	zeus.bank(now)
	if f.Share != 100_200 || f.Clans != 1 {
		t.Fatalf("只有一個別的血盟，全部給他，卻是 %d 份、每份 %d", f.Clans, f.Share)
	}

	if _, _, ok := god.courier(now); ok {
		t.Fatal("最低階級不能用倉庫，還不能去送")
	}
	god.standing = world.ClanRankGuardian
	tell(now, god)
	pkt, _, ok := god.courier(now)
	if !ok || god.parcel.to != lord.charName {
		t.Fatalf("要去送給 %s，卻是 %+v", lord.charName, god.parcel)
	}
	if _, again := f.assign("別人", post{clan: templeName}, god.crew.lords(now), nil, 0, now); again {
		t.Error("已經有人去送了，不用兩個人去")
	}
	god.holds(t, 500)
	if kind, _, item, qty = god.opens(t, pkt, 100_200); kind != vaultTake || item != 7001 || qty != 100_200 {
		t.Fatalf("要領一份，卻是 %d：道具 %d 數量 %d", kind, item, qty)
	}
	god.holds(t, 100_670)
	god.courier(now)
	if god.parcel.gold != 100_200 || f.bound(god.charName, lord.charName) != 100_200 {
		t.Fatalf("領好了：%+v", god.parcel)
	}

	god.at = point{lord.at.x + 1, lord.at.y}
	tell(now, god, lord)
	god.see(lord.id, lord)
	lord.see(god.id, god)
	god.heading, lord.heading = 0, 0
	if pkt, _, _ = god.courier(now); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_CHANGE_DIRECTION {
		t.Fatal("要先轉過去面對盟主")
	}
	if pkt, _, ok = lord.takeGift(now); !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_CHANGE_DIRECTION {
		t.Fatal("盟主要停下來轉過去")
	}
	god.see(lord.id, lord)
	a := god.actors[lord.id]
	a.heading = lord.heading
	god.actors[lord.id] = a
	if pkt, _, _ = god.courier(now); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_ASK_XCHG {
		t.Fatal("面對面之後提出交易")
	}
	lord.observe(askPacket(askTrade, god.charName))
	if !answered(t, lord) {
		t.Fatal("盟主要答應")
	}
	status := func(b *companion, opcode byte, write func(w *packet.Writer)) {
		w := packet.NewWriterWithOpcode(opcode)
		write(w)
		b.observe(w.Bytes())
	}
	status(god, packet.S_OPCODE_TRADE, func(w *packet.Writer) { w.WriteS(lord.charName) })
	status(lord, packet.S_OPCODE_TRADE, func(w *packet.Writer) { w.WriteS(god.charName) })
	give := god.handOver()
	if give == nil {
		t.Fatal("要把錢放進交易視窗")
	}
	if r := packet.NewReader(give.RawBytes()); r.ReadD() != 0 || r.ReadD() != 100_200 {
		t.Error("放進去的不是那一份錢")
	}
	for _, b := range []*companion{god, lord} { // 護衛先收到完成的通知，盟主也要記得是分紅
		status(b, packet.S_OPCODE_TRADESTATUS, func(w *packet.Writer) { w.WriteC(0) })
	}
	if god.parcel.to != "" || god.call.to != "" || f.Given != 100_200 || lord.levy != 100_200 {
		t.Fatalf("送完了：%+v，一共送出 %d，盟主要存 %d", god.parcel, f.Given, lord.levy)
	}
	god.nextParcel, f.Left = time.Time{}, f.Share
	if god.takeJob(now) {
		t.Error("這一輪已經送過了")
	}

	lord.holds(t, 100_300)
	pkt, _, _ = lord.bank(now)
	if kind, _, _, qty = lord.opens(t, pkt, 0); kind != vaultPut || qty != 100_200 {
		t.Fatalf("盟主要存進自己的倉庫，卻是 %d：%d", kind, qty)
	}
	lord.holds(t, 100)
	lord.bank(now)
	if f.pot(wolfName) != 100_200 {
		t.Fatalf("倉庫裡有 %d", f.pot(wolfName))
	}

	mate.holds(t, 200)
	if _, _, ok := mate.dole(now); ok {
		t.Fatal("最低階級不能用倉庫")
	}
	mate.standing = world.ClanRankProbation
	pkt, _, _ = mate.dole(now)
	if kind, _, _, qty = mate.opens(t, pkt, 100_200); kind != vaultTake || qty != doleMost {
		t.Fatalf("盟員領的是 %d：%d", kind, qty)
	}
	mate.holds(t, 200+doleMost-vaultFee)
	if _, _, ok := mate.dole(now); ok || f.Doled != doleMost || f.pot(wolfName) != 100_200-doleMost {
		t.Errorf("領走 %d，剩 %d", f.Doled, f.pot(wolfName))
	}
	mate.holds(t, 100)
	if _, _, ok := mate.dole(now); ok {
		t.Error("剛領過，先不要再領")
	}
	if f.report() == "" {
		t.Error("要印出分了多少")
	}
}

// 倉庫的錢不夠、被別人先領走時按取消，別人才能用。
func TestCancelsEmptyVault(t *testing.T) {
	_, _, _, mate, now := temple(t)
	mate.standing = world.ClanRankProbation
	mate.holds(t, 200)
	mate.crew.fund.see(wolfName, 5000)
	pkt, _, _ := mate.dole(now)
	if kind, count, _, _ := mate.opens(t, pkt, 10); kind != vaultTake || count != 0 {
		t.Errorf("要按取消，卻是 %d：%d 筆", kind, count)
	}
	if mate.crew.fund.hold(wolfName, "別人", now) {
		t.Error("還在用，別人要等")
	}
	if _, _, ok := mate.dole(now.Add(choreWait + time.Second)); ok || !mate.crew.fund.hold(wolfName, "別人", now) {
		t.Error("沒有領到就離開，換別人用")
	}
	if mate.draw != 0 || !now.Before(mate.nextVault) {
		t.Error("晚一點再來")
	}
}

// 送不到的錢改送給別人；都送過了就存回倉庫。
func TestCourierReturnsMoney(t *testing.T) {
	_, god, lord, _, now := temple(t)
	f := &god.crew.fund
	god.standing = world.ClanRankGuardian
	tell(now, god)
	f.see(templeName, 1000)
	f.begin(templeName, map[string]int32{wolfName: 20, "另一個血盟": 10}, now)
	if !god.takeJob(now) || f.Left != 500 {
		t.Fatalf("沒有接到工作，剩 %d", f.Left)
	}
	god.fail(now)
	if f.Left != 1000 || len(f.jobs) != 0 {
		t.Fatalf("還沒領就放棄，要留給別人：剩 %d", f.Left)
	}
	if god.nextParcel = (time.Time{}); god.takeJob(now) {
		t.Fatal("剛剛去不了的盟主先不要再去")
	}
	god.avoid, god.nextParcel = nil, time.Time{}
	god.takeJob(now)
	god.holds(t, 600)
	god.parcel.gold = 500
	f.drew(god.charName, 500)
	delete(god.crew.members, lord.charName) // 盟主下線了
	if _, _, ok := god.courier(now); ok || god.parcel.to != "" || god.parcel.gold != 500 {
		t.Fatalf("盟主不在，要換人送：%+v", god.parcel)
	}
	god.nextParcel = time.Time{}
	if god.takeJob(now); god.levy != 500 || god.parcel.gold != 0 {
		t.Fatalf("沒有人可以送了，要存回去：%d", god.levy)
	}
	f.refund(templeName, 500)
	if f.Left != 1000 {
		t.Errorf("存回去以後還有 %d 可以送", f.Left)
	}
	if f.refund(wolfName, 500); f.Left != 1000 {
		t.Error("別的血盟存自己的錢，和這一輪沒關係")
	}
}

// 盟主幫最低階級的盟員升階，40 級以上的可以當守護騎士。
func TestLordPromotesMembers(t *testing.T) {
	zeus, god, lord, mate, now := temple(t)
	if mate.promote(now) != nil {
		t.Error("只有盟主能升階")
	}
	for _, c := range []struct {
		by, who *companion
		rank    int16
	}{{lord, mate, world.ClanRankProbation}, {zeus, god, world.ClanRankGuardian}} {
		pkt := c.by.promote(now)
		if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_RANK_CONTROL {
			t.Fatalf("%s 要幫盟員升階", c.by.charName)
		}
		if r := packet.NewReader(pkt.RawBytes()); r.ReadC() != 1 || int16(r.ReadC()) != c.rank || r.ReadS() != c.who.charName {
			t.Errorf("%s 升成的階級或對象不對", c.who.charName)
		}
		news := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
		news.WriteC(eventRank)
		news.WriteC(byte(c.rank))
		news.WriteS(c.who.charName)
		c.by.observe(news.Bytes())
		c.who.observe(news.Bytes())
		if c.who.standing != c.rank || c.by.standing != world.ClanRankPrince || !c.who.mayBank() {
			t.Errorf("%s 現在是 %d", c.who.charName, c.who.standing)
		}
		tell(now, c.who)
		if c.by.promote(now.Add(time.Minute)) != nil {
			t.Error("都升好了")
		}
	}
}

// 攻城開始時金庫會歸零，所以全部領出來。
func TestDrawsWholeTreasury(t *testing.T) {
	zeus, _, _, _, now := temple(t)
	for keep, want := range map[int32]int32{sharedKeep: 1000, 1: 1000} {
		zeus.steward = steward{keep: keep, auditBy: now.Add(time.Minute), askedAt: now, chore: 3}
		if chores[zeus.chore].action != "withdrawal" {
			t.Fatal("第四件事應該是領錢")
		}
		zeus.observe(window(packet.S_OPCODE_DRAWAL, zeus.id, func(w *packet.Writer) { w.WriteD(1000) }))
		if r := zeus.queued(t); r.ReadD() != zeus.id || r.ReadD() != want {
			t.Errorf("城堡 %d 要領 %d", keep, want)
		}
	}
}

// 每個基地都找得到倉庫；人在別的地方時去最近的村莊，遠的話用卷軸。
func TestVaultNearEveryCamp(t *testing.T) {
	b := growingCompanion(t, classKnight, 60)
	b.mode = modeFree
	book, now := b.crew.book, time.Now()
	for i, k := range camps {
		b.camp, b.mapID, b.at = i, k.mapID, k.at
		town := b.vaultTown()
		if !book.vaultNear(town, 2*townNear) {
			t.Errorf("第 %d 個基地 %v 要去 %v，那裡沒有倉庫", i, k.place, town)
		}
		if book.vaultNear(k.place, townNear) && town != k.place {
			t.Errorf("第 %d 個基地 %v 旁邊就有倉庫，卻要去 %v", i, k.place, town)
		}
	}

	// 狄亞得要塞下面的歐姆地監：走出去要經過好幾層，用卷軸回銀騎士村
	b.onTerrain(t)
	b.mapID, b.at, b.nextHome = 310, point{32783, 32894}, time.Time{}
	town := b.vaultTown()
	if town.mapID != 4 || b.vaultScroll(town, now) != nil {
		t.Fatalf("要去大陸的村莊，沒有卷軸時不能用：%v", town)
	}
	b.give(t, 811, homeScrollID, 1, "")
	if pkt := b.vaultScroll(town, now); used(pkt) != 811 {
		t.Error("有卷軸就用卷軸回去")
	}
	if b.vaultScroll(town, now) != nil {
		t.Error("剛用過，等送到了再說")
	}
	b.mapID, b.at, b.nextHome = town.mapID, point{town.at.x + scrollFrom, town.at.y}, time.Time{}
	if b.vaultScroll(town, now) != nil {
		t.Error("很近就用走的")
	}
}

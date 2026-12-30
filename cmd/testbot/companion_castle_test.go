package main

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// lordOf 是肯特城的城主，已經可以回城辦事。
func lordOf(t *testing.T) (royal *companion, now time.Time) {
	t.Helper()
	royal, _ = court(t)
	now = time.Now()
	royal.observe(clanPacket(royal.id, "蒼狼騎士團", true))
	crown := packet.NewWriterWithOpcode(packet.S_OPCODE_CASTLEMASTER)
	crown.WriteC(1)
	crown.WriteD(royal.id)
	royal.observe(crown.RawBytes())
	if royal.keep != 1 || royal.wantsAudit(now) {
		t.Fatalf("剛上線先不急著回城，城堡是 %d", royal.keep)
	}
	royal.nextAudit = now.Add(-time.Second)
	return royal, now
}

// opcodeOf 是最後一個排好要送的封包。
func (b *companion) queued(t *testing.T) *packet.Reader {
	t.Helper()
	if len(b.tasks) == 0 {
		t.Fatal("沒有回答")
	}
	return packet.NewReader(b.tasks[len(b.tasks)-1].pkt.RawBytes())
}

func window(opcode byte, id int32, rest func(w *packet.Writer)) []byte {
	w := packet.NewWriterWithOpcode(opcode)
	w.WriteD(id)
	rest(w)
	return w.RawBytes()
}

// 侍從長就在附近時直接走過去，買不起卷軸的城主也能領到錢；太遠或走不到就還是要卷軸。
func TestLordWalksToTheKeep(t *testing.T) {
	b, now := lordOf(t)
	b.onTerrain(t)
	b.keep, b.mapID = 6, 66
	b.at = point{32600, 32800}
	if _, _, ok := b.audit(now); ok {
		t.Error("離侏儒城很遠，要用卷軸")
	}
	b.at = point{32796, 32839}
	if _, _, ok := b.audit(now); !ok || !b.auditing() {
		t.Fatal("侍從長就在附近，走過去就好")
	}
	if pkt, _, ok := b.audit(now); !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_MOVE {
		t.Error("要往侍從長那裡走")
	}
}

// 城主買好血盟傳送卷軸就回城，依序請侍從長辦每一件事，最後去地監看看再離開。
func TestLordRunsTheCastle(t *testing.T) {
	b, now := lordOf(t)
	if n := b.crew.book.items.Get(clanScrollID); n == nil {
		t.Fatal("沒有血盟傳送卷軸")
	}
	b.give(t, 811, homeScrollID, 1, "")
	if _, _, ok := b.audit(now); ok {
		t.Fatal("沒有血盟傳送卷軸，先去買")
	}
	b.give(t, 810, clanScrollID, 1, "")
	b.give(t, 812, adenaID, 20000, " (20000)")
	pkt, _, ok := b.audit(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_USE_ITEM || !b.auditing() {
		t.Fatal("用血盟傳送卷軸回城")
	}
	b.report(now)
	if p, _ := b.crew.post(b.charName); p.squad {
		t.Error("回城辦事時不帶隊伍")
	}

	stands := b.crew.book.helpers
	chamberlain, porter := stands[70553][0], stands[50023][0]
	b.mapID, b.at = 15, point{chamberlain.at.x + 1, chamberlain.at.y}
	b.actors[501] = actor{at: chamberlain.at, name: chamberlain.nameID}
	ask := func(action string) {
		t.Helper()
		now = now.Add(2 * time.Second)
		pkt, _, _ := b.audit(now)
		if pkt == nil {
			t.Fatalf("沒有請侍從長辦「%s」", action)
		}
		raw := packet.NewReader(pkt.RawBytes())
		if _ = raw.ReadD(); action != "" && raw.ReadS() != action || !b.asking(action) {
			t.Fatalf("這時候應該辦「%s」", action)
		}
	}
	settle := func() {
		t.Helper()
		if n := b.chore; !b.replied {
			t.Errorf("「%s」伺服器回應了，卻沒有收到", chores[n].name)
		}
		b.audit(now.Add(time.Second))
	}
	ask("")
	b.observe(window(packet.S_OPCODE_HYPERTEXT, 501, func(w *packet.Writer) { w.WriteS("ishmael1") }))
	settle()
	ask("inex")
	notice := packet.NewWriterWithOpcode(packet.S_OPCODE_MESSAGE_CODE)
	notice.WriteH(msgTreasury)
	notice.WriteC(2)
	notice.WriteS("肯特")
	notice.WriteS("102922")
	b.observe(notice.RawBytes())
	settle()
	ask("tax")
	b.observe(window(packet.S_OPCODE_TAXRATE, b.id, func(w *packet.Writer) { w.WriteC(10); w.WriteC(50) }))
	if r := b.queued(t); r.ReadD() != b.id {
		t.Error("調稅率要附上自己的編號")
	} else if rate := r.ReadC(); rate < 10 || rate > 15 {
		t.Errorf("稅率調成 %d%%，應該在 10～15%%", rate)
	}
	settle()
	ask("withdrawal")
	b.observe(window(packet.S_OPCODE_DRAWAL, b.id, func(w *packet.Writer) { w.WriteD(1000) }))
	if r := b.queued(t); r.ReadD() != b.id || r.ReadD() != 1000 {
		t.Error("從金庫全部領出來")
	}
	b.replied = true
	settle()
	ask("cdeposit")
	b.observe(window(packet.S_OPCODE_DEPOSIT, b.id, func(*packet.Writer) {}))
	if r := b.queued(t); r.ReadD() != b.id || r.ReadD() != depositGold {
		t.Error("存一點錢進金庫")
	}
	b.replied = true
	settle()
	ask("castlegate")
	fixed := packet.NewWriterWithOpcode(packet.S_OPCODE_MESSAGE_CODE)
	fixed.WriteH(msgGateFixed)
	fixed.WriteC(0)
	b.observe(fixed.RawBytes())
	settle()

	b.at = point{porter.at.x + 1, porter.at.y}
	b.actors[502] = actor{at: porter.at, name: porter.nameID}
	now = now.Add(2 * time.Second)
	pkt, _, _ = b.audit(now)
	if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_HACTION {
		t.Fatal("辦完事去地監看看")
	}
	b.mapID, b.at = 240, point{32721, 33087}
	b.audit(now)
	if b.delveBy.IsZero() {
		t.Fatal("進到地監了")
	}
	pkt, _, _ = b.audit(now.Add(delveFor + time.Second))
	if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_USE_ITEM {
		t.Fatal("看完用卷軸離開")
	}
	b.mapID = 4
	if _, _, ok := b.audit(now.Add(delveFor + 4*time.Second)); ok || b.auditing() || b.wantsAudit(now) || b.keep != 1 {
		t.Error("辦完就回去練功，過幾個小時再來")
	}
}

// 伺服器沒有回應時不會一直卡在同一件事，太久就放棄。
func TestLordGivesUpWhenIgnored(t *testing.T) {
	b, now := lordOf(t)
	b.give(t, 810, clanScrollID, 1, "")
	b.give(t, 811, homeScrollID, 1, "")
	b.audit(now)
	at := b.crew.book.helpers[70553][0]
	b.mapID, b.at = 15, point{at.at.x + 1, at.at.y}
	b.actors[501] = actor{at: at.at, name: at.nameID}
	b.audit(now)
	b.audit(now.Add(time.Second))
	if b.chore != 0 {
		t.Error("先等一下回應")
	}
	if b.audit(now.Add(choreWait + time.Second)); b.chore != 1 {
		t.Error("沒有回應就辦下一件")
	}
	if _, _, ok := b.audit(now.Add(auditFor + time.Second)); ok || b.auditing() {
		t.Error("太久就算了")
	}
}

// 侍從長在關著的門後面時，城主先請守門人開門；辦完事再把外面的城門打開，攻城後被關在城裡的人才出得去。
func TestLordOpensTheGates(t *testing.T) {
	b, now := lordOf(t)
	b.onTerrain(t)
	if err := testForts(); err != nil {
		t.Fatal(err)
	}
	b.keep, b.mapID, b.at = 6, 66, point{32818, 32805}
	b.give(t, 812, adenaID, 100, " (100)")
	inner, west, south := b.crew.book.bulwarks[place{66, point{32845, 32812}}], b.crew.book.bulwarks[place{66, point{32780, 32859}}], b.crew.book.bulwarks[place{66, point{32811, 32887}}]
	for _, w := range []*bulwark{inner, west, south} {
		w.open.Store(false)
		t.Cleanup(func() { w.open.Store(false) })
	}
	chamberlain := b.crew.book.helpers[70665][0]
	b.actors[501] = actor{at: chamberlain.at, name: chamberlain.nameID}
	for i, w := range []*bulwark{inner, west, south} {
		for j, s := range b.crew.book.helpers[w.keeper] {
			b.actors[int32(510+i*10+j)] = actor{at: s.at, name: s.nameID}
		}
	}
	var asked []*bulwark
	walls := 0
	for step := range 1500 {
		now = now.Add(time.Second)
		from := b.at
		pkt, _, ok := b.audit(now)
		if !ok {
			if step == 0 {
				t.Fatal("侍從長就在門後面，請人開門就到得了")
			}
			break
		}
		for _, w := range []*bulwark{inner, west, south} {
			if !w.open.Load() && w.parts(from, b.at) {
				walls++
			}
		}
		if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_HACTION {
			b.replied = b.replied || !b.askedAt.IsZero()
			continue
		}
		r := packet.NewReader(pkt.RawBytes())
		if id := r.ReadD(); r.ReadS() == "openigate" {
			w := []*bulwark{inner, west, south}[(id-510)/10]
			if asked = append(asked, w); w != south { // 南邊的守門人不理他
				w.open.Store(true)
			}
		}
	}
	if len(asked) != 3 || asked[0] != inner || walls != 0 {
		t.Fatalf("先請人開裡面的門，再開外面兩道，各請一次；實際請了 %d 次，穿過關著的門 %d 次", len(asked), walls)
	}
	if b.auditing() || b.chore != 0 {
		t.Error("開不了的門不要一直等，辦完就回去練功")
	}
	if _, ok := b.trek(point{32770, 32862}); !ok {
		t.Error("門打開以後走得出去")
	}

	// 沒有守門人肯開時，侍從長就是走不到
	inner.open.Store(false)
	b.at, b.nextAudit, b.noWay = point{32818, 32805}, now.Add(-time.Second), map[place]time.Time{}
	keepers := b.crew.book.helpers[inner.keeper]
	b.crew.book.helpers[inner.keeper] = nil
	defer func() {
		b.crew.book.helpers[inner.keeper] = keepers
	}()
	if _, _, ok := b.audit(now); ok {
		t.Error("沒有人可以開門，要用卷軸")
	}
}

// 城主該回城時，附近的店沒有賣血盟傳送卷軸也要特地去買；不然一直在野外的人永遠回不了城。
func TestLordTravelsForScroll(t *testing.T) {
	b := fighter(t, 60, eliteLife)
	b.onTerrain(t)
	now := time.Now()
	b.class, b.mode, b.mapID, b.at, b.keep = classRoyal, modeFree, 4, point{33550, 32630}, diad
	b.give(t, 700, adenaID, 500_000, "")
	b.give(t, 701, healPotionID, 200, " (200)")
	b.give(t, 702, homeScrollID, 5, " (5)")
	b.nextFarShop, b.nextAudit = now.Add(time.Hour), now.Add(time.Hour)
	if m, _, ok := b.planShopping(shopRange, now); ok && sells(m.shop, clanScrollID) && b.deal(m.shop, 0) != nil {
		t.Errorf("還不用回城，不該去 %v 買", m.place)
	}
	b.nextAudit = now.Add(-time.Second)
	m, _, ok := b.planShopping(shopRange, now)
	if !ok || !sells(m.shop, clanScrollID) {
		t.Fatalf("要去買血盟傳送卷軸：%v %v", ok, m.place)
	}
	b.give(t, 703, clanScrollID, 1, "")
	if m, _, ok = b.planShopping(shopRange, now); ok && b.deal(m.shop, 0) == nil {
		t.Error("已經有了，不用再去")
	}
}

// 困在歐姆地監、沒有錢也沒有卷軸的城主走路回城辦事，不然永遠領不到稅金。
func TestStrandedLordWalksHome(t *testing.T) {
	b := fighter(t, 49, 500)
	b.onTerrain(t)
	now := time.Now()
	b.class, b.mode, b.mapID, b.at, b.keep = classRoyal, modeFree, oumMap, point{32818, 32806}, diad
	b.nextAudit = now.Add(-time.Second)
	pkt, _, ok := b.audit(now)
	if !ok || pkt != nil || !b.auditing() {
		t.Fatalf("要開始走回城：ok %v", ok)
	}
	if pkt, _, ok = b.audit(now); !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_MOVE {
		t.Fatal("要往地監的出口走")
	}
	if b.trip.why != whyKeep || len(b.trip.legs) == 0 {
		t.Fatalf("要搭出口回城：%q %d 道門", b.trip.why, len(b.trip.legs))
	}
	if !b.auditBy.After(b.trip.by) {
		t.Error("還在路上不能算逾時")
	}
	chamberlain := b.crew.book.helpers[keepStaffs[diad].chamberlain][0]
	b.mapID, b.at = chamberlain.mapID, point{chamberlain.at.x + 1, chamberlain.at.y}
	b.actors[960] = actor{at: chamberlain.at, name: chamberlain.nameID}
	if pkt, _, ok = b.audit(now); !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DIALOG {
		t.Errorf("到了就和侍從長說話，卻是 %v", ok)
	}
	if b.trip.why == whyKeep {
		t.Error("到了就不用再走")
	}
}

package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

func clanPacket(id int32, clan string, joined bool) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CLANNAME)
	w.WriteD(id)
	w.WriteS(clan)
	w.WriteD(0)
	w.WriteC(0)
	if joined {
		w.WriteC(0x0a)
	} else {
		w.WriteC(0x0b)
	}
	w.WriteD(0)
	return w.Bytes()
}

func askPacket(question uint16, from string) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_YES_NO)
	w.WriteH(0)
	w.WriteD(0)
	w.WriteH(question)
	w.WriteS(from)
	return w.Bytes()
}

// answered 是最後一次回答詢問視窗的內容。
func answered(t *testing.T, b *companion) bool {
	t.Helper()
	for i := len(b.tasks) - 1; i >= 0; i-- {
		if raw := b.tasks[i].pkt.RawBytes(); raw[0] == packet.C_OPCODE_ATTR {
			r := packet.NewReader(raw)
			_ = r.ReadH()
			return r.ReadC() == 1
		}
	}
	t.Fatal("沒有回答")
	return false
}

// court 是同在銀騎士村的一個王族和一個妖精，兩人相鄰，也看得到對方。
func court(t *testing.T) (royal, elf *companion) {
	t.Helper()
	royal, elf = squadOf(t)
	royal.class, royal.number = classRoyal, 3
	royal.crew.cfg.bots = 7
	royal.id, elf.id = 11, 12
	elf.at = point{royal.at.x + 1, royal.at.y}
	royal.observe(objectPacket(objectSpec{id: elf.id, at: elf.at, name: elf.charName}))
	elf.observe(objectPacket(objectSpec{id: royal.id, at: royal.at, name: royal.charName}))
	return royal, elf
}

func TestLateCompanionsAreNotRoyal(t *testing.T) {
	cfg := companionConfig{bots: maxCompanions}
	if n := cfg.royals(); n != 143 {
		t.Errorf("王族有 %d 個，應該只有前 %d 個裡的 143 個", n, royalCrew)
	}
	names := map[string]bool{}
	for i := range maxCompanions {
		if classFor(i) != classRoyal {
			continue
		}
		b := &companion{clanlife: clanlife{number: i}}
		name := b.clanName(0)
		if names[name] || len([]rune(name)) > 6 {
			t.Errorf("血盟名稱「%s」重複或太長", name)
		}
		names[name] = true
	}
}

func TestFoundsClanWhenRich(t *testing.T) {
	royal, _ := court(t)
	now := time.Now()
	royal.give(t, 800, adenaID, clanCost-1, " (29999)")
	royal.report(now)
	if !royal.founding() || royal.afford(100, 5) {
		t.Fatal("還沒有血盟的王族要把錢存下來")
	}
	if pkt, _, _ := royal.host(now); pkt != nil && pkt.RawBytes()[0] == packet.C_OPCODE_CREATE_PLEDGE {
		t.Error("錢不夠還不能創盟")
	}
	royal.bag[len(royal.bag)-1].count = clanCost
	pkt, _, ok := royal.host(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_CREATE_PLEDGE {
		t.Fatal("錢夠了就要創盟")
	}
	first := packet.NewReader(pkt.RawBytes()).ReadS()
	royal.hearNotice(99, "") // 名稱有人用了
	pkt, _, _ = royal.host(now.Add(time.Minute))
	if second := packet.NewReader(pkt.RawBytes()).ReadS(); second == first || !strings.HasPrefix(second, royal.charName) {
		t.Errorf("「%s」有人用了，要換一個名稱，卻是「%s」", first, second)
	}
	royal.observe(clanPacket(royal.id, first, true))
	if royal.clan != first || royal.founding() || !royal.afford(100, 5) {
		t.Error("創好之後就不用再存錢")
	}
}

// 要創盟的王族在村裡等，買完東西的人用交易把多的錢拿給他。
func TestPaysRoyalByTrade(t *testing.T) {
	royal, elf := court(t)
	now := time.Now()
	royal.give(t, 800, adenaID, 25000, " (25000)")
	elf.give(t, 801, adenaID, 20000, " (20000)")
	royal.report(now)
	elf.report(now)
	royal.host(now)
	if !royal.hosting {
		t.Fatal("輪到的王族要在村裡等")
	}
	royal.heading, elf.heading = 0, 0
	turned := func(b, other *companion) {
		a := other.actors[b.id]
		a.heading = b.heading
		other.actors[b.id] = a
	}
	pkt, _, ok := elf.visitRoyal(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_CHANGE_DIRECTION {
		t.Fatalf("要先轉過去面對他：%v", elf.call)
	}
	if elf.call.gold != 5000 {
		t.Errorf("只差 5000，卻要給 %d", elf.call.gold)
	}
	turned(elf, royal)
	if pkt, _, _ := elf.visitRoyal(now); pkt != nil {
		t.Error("對方還沒轉過來，不能開始交易")
	}
	if pkt, _, _ := royal.host(now); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_CHANGE_DIRECTION {
		t.Fatal("王族要轉向來找他的人")
	}
	turned(royal, elf)
	if pkt, _, _ := elf.visitRoyal(now); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_ASK_XCHG {
		t.Fatal("面對面之後要提出交易")
	}
	royal.observe(askPacket(askTrade, elf.charName))
	if !answered(t, royal) {
		t.Fatal("王族要答應隊友的交易")
	}
	open := packet.NewWriterWithOpcode(packet.S_OPCODE_TRADE)
	open.WriteS(royal.charName)
	elf.observe(open.Bytes())
	give := elf.handOver()
	if give == nil {
		t.Fatal("要把錢放進交易視窗")
	}
	r := packet.NewReader(give.RawBytes())
	if id, gold := r.ReadD(), r.ReadD(); id != 0 || gold != 5000 {
		t.Errorf("放進去的是 %d 號 %d 個", id, gold)
	}
	if elf.handOver() != nil {
		t.Error("只放一次")
	}
	done := packet.NewWriterWithOpcode(packet.S_OPCODE_TRADESTATUS)
	done.WriteC(0)
	elf.observe(done.Bytes())
	if elf.call.to != "" || royal.crew.guest(royal.charName, now) != "" {
		t.Error("交易完就離開，換下一個人")
	}
	// 沒有在等的人不接受隊友的交易
	elf.observe(askPacket(askTrade, royal.charName))
	if answered(t, elf) {
		t.Error("不是在等創盟的人不應該答應交易")
	}
}

func TestJoinsNearbyClan(t *testing.T) {
	royal, elf := court(t)
	now := time.Now()
	royal.observe(clanPacket(royal.id, "蒼狼騎士團", true))
	royal.report(now)
	elf.report(now)
	pkt, _, ok := elf.visitRoyal(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_JOIN_PLEDGE {
		t.Fatal("看到盟主要過去申請加入")
	}
	if pkt, _, _ := elf.visitRoyal(now); pkt != nil {
		t.Error("還在等回答，不要一直問")
	}
	royal.observe(askPacket(askJoinClan, elf.charName))
	if !answered(t, royal) {
		t.Error("盟主要同意隊友加入")
	}
	royal.observe(askPacket(askJoinClan, "陌生人"))
	if answered(t, royal) {
		t.Error("不認識的人不能直接加入")
	}
	elf.observe(clanPacket(elf.id, "蒼狼騎士團", true))
	if elf.clan != "蒼狼騎士團" || elf.call.to != "" {
		t.Errorf("加入之後血盟是「%s」，還在找「%s」", elf.clan, elf.call.to)
	}
	if elf.nextVisit(now.Add(time.Minute)).to != "" {
		t.Error("已經有血盟就不用再申請")
	}
	elf.observe(clanPacket(elf.id, "蒼狼騎士團", false))
	if elf.clan != "" {
		t.Error("離開之後就沒有血盟了")
	}
}

// 王族還沒都創好盟之前平均分；人數滿了就找別人。
func TestSharesMembersEvenly(t *testing.T) {
	royal, elf := court(t)
	now := time.Now()
	royal.crew.cfg.bots = 14 // 兩個王族，每盟七人
	royal.observe(clanPacket(royal.id, "蒼狼騎士團", true))
	royal.report(now)
	elf.report(now)
	for _, name := range []string{"一", "二", "三", "四", "五"} {
		royal.crew.enroll(name, "蒼狼騎士團")
	}
	if got := royal.crew.liegeFor(elf.charName, townNear, nil, now); got != royal.charName {
		t.Errorf("還有一個位子，卻找 %q", got)
	}
	royal.crew.enroll("六", "蒼狼騎士團")
	if got := royal.crew.liegeFor(elf.charName, townNear, nil, now); got != "" {
		t.Errorf("已經滿七個人，不該再找 %q", got)
	}
	royal.crew.enroll("另一個王族", "烈焰聯盟")
	if got := royal.crew.liegeFor(elf.charName, townNear, nil, now); got != royal.charName {
		t.Error("王族都創好之後，剩下的人哪裡都可以加入")
	}
}

// 附近有好幾個盟主時隨機挑一個，收滿的不挑。
func TestJoinsRandomClan(t *testing.T) {
	royal, elf := court(t)
	now := time.Now()
	royal.crew.cfg.bots = 28 // 四個王族，每盟七人
	royal.report(now)
	elf.report(now)
	c := royal.crew
	for lord, clan := range map[string]string{"乙": "烈焰聯盟", "丙": "銀月軍團", "丁": "暴風王朝"} {
		c.posts[lord], c.members[lord] = c.posts[royal.charName], royal
		c.enroll(lord, clan)
	}
	c.enroll(royal.charName, "蒼狼騎士團")
	for i := range clanMost {
		c.enroll(fmt.Sprint("盟員", i), "暴風王朝")
	}
	picked := map[string]int{}
	for range 300 {
		picked[c.liegeFor(elf.charName, townNear, nil, now)]++
	}
	if picked["丁"] > 0 || len(picked) != 3 || picked["乙"] < 50 || picked["丙"] < 50 || picked[royal.charName] < 50 {
		t.Errorf("挑到的次數是 %v", picked)
	}
}

package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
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

// 血盟還沒收滿時，盟主去村裡等人；自己的基地沒有人可以收就去別的基地，收滿就回去練功。
func TestLordOpensDesk(t *testing.T) {
	royal, elf := court(t)
	now := time.Now()
	royal.crew.cfg.bots = 26
	royal.observe(clanPacket(royal.id, "蒼狼騎士團", true))
	tell := func(home int) {
		elf.camp = home
		royal.report(now)
		elf.report(now)
	}
	tell(0)
	royal.mentor = true
	if royal.review(now); royal.hosting {
		t.Error("帶人練功的王族，血盟不收這裡的人，不用去等")
	}
	royal.mentor, royal.nextReview = false, time.Time{}
	if royal.review(now); !royal.hosting || royal.deskAt() != camps[0].place {
		t.Fatalf("銀騎士村有人還沒加入血盟，應該在那裡等，卻是 %v %v", royal.hosting, royal.deskAt())
	}
	tell(0)
	if n := royal.crew.pledges(now).hosts[0]; n != 1 {
		t.Errorf("銀騎士村有 %d 個盟主在等，應該是一個", n)
	}
	if royal.review(now.Add(3 * hostFor)); royal.hosting || !royal.nextHost.After(now) {
		t.Error("等很久沒有人來就先去練功")
	}
	royal.nextHost = time.Time{}
	tell(4)
	if royal.review(now); !royal.hosting || royal.deskAt() != camps[4].place {
		t.Fatalf("只有威頓有人還沒加入，應該去那裡，卻是 %v", royal.deskAt())
	}
	if royal.review(now); !royal.hosting {
		t.Error("還沒有人來，要繼續等")
	}
	for i := range clanMost {
		royal.crew.enroll(fmt.Sprint("盟員", i), "蒼狼騎士團")
	}
	if royal.review(now); royal.hosting || royal.desk != 0 {
		t.Error("收滿了就不用再等")
	}
	elf.observe(clanPacket(elf.id, "烈焰聯盟", true))
	royal.crew.clans = map[string]string{royal.charName: "蒼狼騎士團", elf.charName: "烈焰聯盟"}
	tell(0)
	if royal.review(now); royal.hosting {
		t.Error("大家都有血盟了，不用等")
	}
}

// 剛離開新手區的人都在說話之島，那裡沒有盟主住：大陸的盟主錢夠時搭傳送過去收人，錢不夠就不去。
func TestLordSailsToIsland(t *testing.T) {
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	royal, elf := court(t)
	royal.crew.book = book
	royal.onTerrain(t)
	now := time.Now()
	royal.crew.cfg.bots = 26
	royal.observe(clanPacket(royal.id, "蒼狼騎士團", true))
	royal.mapID, royal.at, royal.camp = 4, camps[1].at, 1
	elf.mapID, elf.at, elf.camp = 0, camps[islandCamp].at, islandCamp
	for _, tc := range []struct {
		gold  int32
		sails bool
	}{{crossGold - 1, false}, {crossGold, true}} {
		royal.hosting, royal.desk, royal.nextHost = false, 0, time.Time{}
		royal.bag = nil
		royal.give(t, 900, adenaID, tc.gold, "")
		royal.report(now)
		elf.report(now)
		if royal.openDesk(now); royal.hosting != tc.sails {
			t.Fatalf("身上有 %d 元，要不要去說話之島：%v", tc.gold, royal.hosting)
		}
	}
	if _, _, ok := royal.goHost(now); !ok || royal.trip.place != camps[islandCamp].place {
		t.Fatalf("要出發去說話之島，卻要去 %+v", royal.trip.place)
	}
	last := royal.trip.legs[len(royal.trip.legs)-1]
	if last.toMap != 0 || last.price == 0 || int32(last.price) > crossGold {
		t.Errorf("要找傳送師過去：%+v", last)
	}
	royal.mapID, royal.at, royal.trip = 0, last.to, journey{}
	royal.hosting, royal.desk = false, 0
	if trip, ok := royal.tripTo(royal.base(), squadBand, whyHunt, now); !ok || trip.legs[0].toMap != 4 {
		t.Errorf("收完人要回得了大陸：%v %+v", ok, trip)
	}
}

// 還沒有血盟的人聽說盟主在村裡等，會回去申請；沒有盟主在等就繼續練功。
func TestGoesToPledge(t *testing.T) {
	royal, elf := court(t)
	now := time.Now()
	royal.crew.cfg.bots = 26
	royal.observe(clanPacket(royal.id, "蒼狼騎士團", true))
	elf.at = point{elf.at.x + 60, elf.at.y}
	royal.report(now)
	elf.report(now)
	if _, _, ok := elf.goPledge(now); ok {
		t.Fatal("沒有盟主在等，不用回村")
	}
	royal.hosting = true
	royal.report(now)
	elf.nextPledge = time.Time{}
	if pkt, _, ok := elf.goPledge(now); !ok || pkt == nil || elf.trip.why != whyJoin {
		t.Fatalf("盟主在村裡等，應該回去申請，卻要%q", elf.trip.why)
	}
	elf.at = point{royal.at.x + 1, royal.at.y}
	elf.report(now)
	if pkt, _, ok := elf.goPledge(now); !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_JOIN_PLEDGE || elf.trip.why != "" {
		t.Fatal("到了盟主旁邊就申請加入")
	}
	elf.observe(clanPacket(elf.id, "蒼狼騎士團", true))
	if _, _, ok := elf.goPledge(now); ok || !elf.pledgeBy.IsZero() {
		t.Error("加入以後就去做別的事")
	}
}

func TestLateCompanionsAreNotRoyal(t *testing.T) {
	cfg := companionConfig{bots: royalEnd}
	if n := cfg.royals(); n != 181 || n*clanMost != royalEnd {
		t.Errorf("王族有 %d 個，每盟 %d 人，應該剛好是 %d 個人", n, clanMost, royalEnd)
	}
	if n := (companionConfig{bots: royalAgain}).royals(); n != 143 || n*clanMost != royalAgain {
		t.Errorf("前 %d 個裡有 %d 個王族，應該是 143 個", royalAgain, n)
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
	royal.observe(clanPacket(royal.id, "蒼狼騎士團", true))
	royal.report(now)
	elf.report(now)
	c := royal.crew
	for lord, clan := range map[string]string{"乙": "烈焰聯盟", "丙": "銀月軍團", "丁": "暴風王朝"} {
		p := c.posts[royal.charName]
		p.clan = clan
		c.posts[lord], c.members[lord] = p, royal
		c.enroll(lord, clan)
	}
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

// 很強的王族退團自創血盟：王族從 181 個變 222 個，多出來的位子由 4706 之後的新人補，新人裡沒有王族。
func TestSeceding(t *testing.T) {
	cfg := companionConfig{bots: 5731, mentors: 20, wardens: 279, secede: leadersOf("諸神殿堂:宙斯,神之騎士團:亞瑟,壞掉的")}
	if n := cfg.royals(); n != 222 {
		t.Errorf("王族 %d 個，應該是 222 個", n)
	}
	if cfg.bots+41 != 222*clanMost {
		t.Errorf("%d 人填不滿 222 個血盟", cfg.bots+41)
	}
	for i := royalEnd; i < cfg.bots; i++ {
		if classFor(i) == classRoyal {
			t.Fatalf("第 %d 個是王族", i)
		}
	}

	now := time.Now()
	b := growingCompanion(t, classRoyal, 60)
	b.crew.cfg.secede, b.crew.cfg.goal = cfg.secede, 45
	b.charName, b.veteran = "宙斯", true
	if b.secession(); b.seceder || !b.veteran {
		t.Error("盟主不能退")
	}
	b.charName = "奧丁"
	if b.secession(); !b.seceder || b.elite() || !b.growing() {
		t.Error("改當一般人，60 級也照樣自己練功")
	}
	b.joinClan("諸神殿堂")
	if len(b.crew.roster()) != 0 {
		t.Error("原本的血盟不算進名冊")
	}
	b.standing = world.ClanRankPrince
	if b.secede(now) != nil {
		t.Error("盟主退出會解散血盟")
	}
	b.standing = world.ClanRankPublic
	pkt := b.secede(now)
	if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_LEAVE_PLEDGE || packet.NewReader(pkt.RawBytes()).ReadS() != "諸神殿堂" {
		t.Fatal("應該退團")
	}
	if b.secede(now) != nil {
		t.Error("不要一直送")
	}
	b.joinClan("")
	if !strings.HasPrefix(b.clanName(0), "奧丁") {
		t.Errorf("血盟名稱 %s", b.clanName(0))
	}
}

// 退團的王族到還沒有血盟的人多的村莊等，那裡的人才拿得到錢給他。
func TestSecederWaitsWhereTheClanlessAre(t *testing.T) {
	now := time.Now()
	posts := map[string]post{"奧丁": {class: classRoyal, grown: true, founding: true, camp: 5, desk: 2, hp: 100, when: now}}
	g := canvass(maps.All(posts), map[string]int{}, clanMost, now)
	if !slices.Contains(g.founders[1], "奧丁") || len(g.founders[5]) != 0 {
		t.Errorf("應該算在去等的村莊：%v", g.founders)
	}
}

// 同時好幾個人申請時，收滿了盟主要拒絕，走到一半的人也不用再問。
func TestFullClanTurnsAway(t *testing.T) {
	royal, elf := court(t)
	now := time.Now()
	royal.observe(clanPacket(royal.id, "蒼狼騎士團", true))
	royal.report(now)
	elf.report(now)
	if _, _, ok := elf.visitRoyal(now); !ok {
		t.Fatal("看到盟主要過去申請加入")
	}
	for i := range clanMost {
		royal.crew.enroll(fmt.Sprint("盟員", i), "蒼狼騎士團")
	}
	royal.observe(askPacket(askJoinClan, elf.charName))
	if answered(t, royal) {
		t.Error("收滿了還同意，會超收")
	}
	if pkt, _, ok := elf.visitRoyal(now.Add(callAgain)); ok || pkt != nil || elf.call.to != "" {
		t.Error("對方已經收滿，不用再問")
	}
}

// 分到一般血盟的騎士團成員也算人數；騎士團自己的血盟不算。
func TestSpreadEliteCounts(t *testing.T) {
	royal, elf := court(t)
	royal.crew.cfg.secede = leadersOf("諸神殿堂:宙斯")
	royal.mentor, elf.mentor = true, true
	royal.joinClan("諸神殿堂")
	elf.joinClan("蒼狼騎士團")
	royal.crew.mu.Lock()
	defer royal.crew.mu.Unlock()
	if size := royal.crew.roster(); size["蒼狼騎士團"] != 1 || size["諸神殿堂"] != 0 {
		t.Errorf("名冊是 %v", size)
	}
}

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

const (
	kent, giran, heine, dwarf, aden = 1, 4, 5, 6, 7

	towerID = firstNpcID + 500
	crownID = firstNpcID + 501
	gateID  = firstDoorID + 7
)

// testForts 把城堡與城門加進測試用的遊戲資料。
var testForts = sync.OnceValue(func() error {
	book, err := testBook()
	if err != nil {
		return err
	}
	maps, err := testTerrain()
	if err != nil {
		return err
	}
	if err := os.Chdir("../.."); err != nil {
		return err
	}
	defer func() { _ = os.Chdir("cmd/testbot") }()
	return book.fortify(maps)
})

// army 是一個血盟：盟主和 n-1 個騎士站在肯特城外，四面都看得到真的地形。
func army(t *testing.T, clan string, level byte, n int) []*companion {
	t.Helper()
	lord := growingCompanion(t, classRoyal, level)
	lord.onTerrain(t)
	if err := testForts(); err != nil {
		t.Fatal(err)
	}
	for _, h := range lord.crew.book.holds {
		lord.crew.shutGates(h.id)
	}
	lord.crew.cfg.goal = 45
	delete(lord.crew.members, lord.charName)
	troops := []*companion{lord}
	for range n - 1 {
		b := growingCompanion(t, classKnight, level)
		b.crew = lord.crew
		troops = append(troops, b)
	}
	now := time.Now()
	for i, b := range troops {
		b.charName, b.id, b.number, b.clan = fmt.Sprintf("%s%d", clan, i), int32(100+i), i, clan
		b.mode, b.mapID, b.at = modeFree, 4, point{33060 + int32(i)%4, 32770 + int32(i)/4}
		b.hp, b.maxHP, b.str, b.dex, b.ac, b.exp = 400, 400, 18, 14, -10, 500000
		b.give(t, 900, 35, 1, " ($9)")
		b.give(t, 901, healPotionID, 100, " (100)")
		lord.crew.members[b.charName] = b
		b.report(now)
	}
	return troops
}

func warNews(kind byte, castle int32) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(kind)
	w.WriteC(byte(castle))
	w.WriteH(0)
	return w.Bytes()
}

func crowned(castle, lord int32) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CASTLEMASTER)
	w.WriteC(byte(castle))
	w.WriteD(lord)
	return w.Bytes()
}

func warBetween(kind byte, attacker, defender string) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_WAR)
	w.WriteC(kind)
	w.WriteS(attacker)
	w.WriteS(defender)
	return w.Bytes()
}

func doorAction(id int32, action byte) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ACTION)
	w.WriteD(id)
	w.WriteC(action)
	return w.Bytes()
}

// stands 讓機器人看到 at 站著一個外型是 gfx 的東西。
func (b *companion) stands(id int32, gfx uint16, at point, status byte, clan string) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_PUT_OBJECT)
	w.WriteH(uint16(at.x))
	w.WriteH(uint16(at.y))
	w.WriteD(id)
	w.WriteH(gfx)
	for _, v := range []byte{status, 0, 0, 0} {
		w.WriteC(v)
	}
	w.WriteD(0)
	w.WriteH(0)
	w.WriteS("某某")
	w.WriteS("")
	w.WriteC(4)
	w.WriteD(0)
	w.WriteS(clan)
	w.WriteS("")
	for _, v := range []byte{0, 0xff, 0, 0} {
		w.WriteC(v)
	}
	b.observe(w.Bytes())
}

// struckAt 回傳攻擊封包打的是誰；不是攻擊封包時是 0。
func struckAt(pkt *packet.Writer) int32 {
	if pkt == nil {
		return 0
	}
	raw := pkt.RawBytes()
	if raw[0] != packet.C_OPCODE_ATTACK {
		return 0
	}
	return packet.NewReader(raw).ReadD()
}

// plan 讓盟主立刻做一次決定。
func (b *companion) plan(now time.Time) (campaign, bool) {
	b.nextPlan = time.Time{}
	b.command(now)
	return b.crew.war.campaign(b.clan)
}

// 從外面走到塔的路上有哪些城門，要照真的地形算；城牆旁邊只有一格寬的縫不算路。
func TestFortifyFindsWayIn(t *testing.T) {
	book := army(t, "甲盟", 30, 1)[0].crew.book
	if len(book.holds) != 8 {
		t.Fatalf("應該有 8 座城，實際 %d", len(book.holds))
	}
	for id, want := range map[int32][]point{
		kent: {{33112, 32771}}, giran: {{33580, 32678}, {33609, 32677}}, heine: {{33525, 33344}}, dwarf: {{32780, 32859}}, aden: nil,
	} {
		h := book.hold(id)
		var gates []point
		for _, w := range h.gates {
			gates = append(gates, w.at)
		}
		if !slices.Equal(gates, want) {
			t.Errorf("%s城 要打的城門是 %v，應為 %v", h.name, gates, want)
		}
		if h.holds(h.mapID, h.muster) || h.muster.distance(h.low) > 200 {
			t.Errorf("%s城 的集合點 %v 應該在旗子外面不遠的地方", h.name, h.muster)
		}
		if h.tough != (id == aden) {
			t.Errorf("%s城 難打=%v", h.name, h.tough)
		}
	}
}

// 每座城從集合點都要走得到第一道城門（沒有門的走到塔），城門都破了之後走得到塔。
func TestEveryCastleIsReachable(t *testing.T) {
	now := time.Now()
	b := army(t, "甲盟", 60, 1)[0]
	b.sieging = true
	for _, h := range b.crew.book.holds {
		b.mapID, b.at, b.path = h.mapID, h.muster, path{}
		reaches := func(goal point, reach int32) bool {
			b.path, b.nextChart = path{}, time.Time{}
			_, _, ok := b.approach(goal, reach, now)
			b.at = h.muster
			return ok && len(b.path.steps) > 0 && walked(b.at.step(b.heading), b.path.steps).distance(goal) <= reach
		}
		goal := h.tower
		if w := b.barrier(h, now); w != nil {
			goal = w.at
			if reaches(h.tower, 1) {
				t.Errorf("%s城 不打城門就走得到塔", h.name)
			}
		}
		if !reaches(goal, 2) {
			t.Errorf("%s城 從集合點 %v 走不到 %v", h.name, h.muster, goal)
		}
		for _, w := range h.gates {
			b.crew.war.move(w, true)
		}
		if !reaches(h.tower, 1) {
			t.Errorf("%s城 城門破了還是走不到塔", h.name)
		}
	}
}

// 關著的城門過不去；打倒之後就能通行，修好又過不去。
func TestClosedGateBlocksPath(t *testing.T) {
	b := army(t, "甲盟", 30, 1)[0]
	at := b.crew.book.hold(kent).gates[0].at
	b.at = point{at.x - 2, at.y}
	crosses := func() bool {
		w := b.crew.book.bulwarks[place{4, at}]
		return !slices.ContainsFunc(b.crew.book.seams[4][point{at.x - 1, at.y}], func(s *bulwark) bool {
			return !s.open.Load() && s.parts(point{at.x - 1, at.y}, at)
		}) && w.open.Load()
	}
	if crosses() {
		t.Fatal("一開始城門應該關著")
	}
	b.stands(gateID, 2736, at, doorShut, "")
	b.observe(doorAction(gateID, 33)) // 裂開還是過不去
	if crosses() {
		t.Error("裂開的城門過不去")
	}
	b.observe(doorAction(gateID, doorDown))
	if !crosses() {
		t.Error("倒下的城門應該過得去")
	}
	b.observe(doorAction(gateID, doorShut))
	if crosses() {
		t.Error("修好的城門過不去")
	}
	b.observe(doorAction(gateID, doorOpen))
	if !crosses() {
		t.Error("打開的城門應該過得去")
	}
	b.stands(gateID, 2736, at, 35, "")
	if crosses() {
		t.Error("看到關著的城門就要記下來")
	}
}

// 開戰之後，等級夠的盟主挑最近、沒有主人的城；等級不夠或人太少就不打。
func TestLordChoosesCastle(t *testing.T) {
	now := time.Now()
	troops := army(t, "甲盟", 26, 5)
	lord := troops[0]
	if _, _, ok := troops[1].siege(now); ok {
		t.Error("還沒開戰不該有動作")
	}
	for _, id := range []int32{kent, heine, aden} {
		troops[2].observe(warNews(eventWarBegin, id))
	}
	lord.level = declareLevel - 1
	if _, ok := lord.plan(now); ok {
		t.Error("盟主等級不夠不能攻城")
	}
	lord.level = 26
	if _, ok := troops[1].plan(now); ok {
		t.Error("不是盟主不能決定")
	}
	c, ok := lord.plan(now)
	if !ok || c.castle != kent || c.muster || c.enemy != "" || c.defend {
		t.Fatalf("應該直接去打最近的肯特城，實際 %+v", c)
	}
	if again, _ := lord.plan(now); again != c {
		t.Error("目標沒有變就不要改")
	}
	lord.crew.war.shunCastle("甲盟", kent, now.Add(time.Minute))
	if c, _ = lord.plan(now); c.castle != heine {
		t.Errorf("肯特城打不成時應該換海音城，實際 %+v；一般血盟不去亞丁城", c)
	}

	few := army(t, "乙盟", 26, siegeLeast-1)
	few[0].observe(warNews(eventWarBegin, kent))
	if _, ok := few[0].plan(now); ok {
		t.Error("人太少不該去攻城")
	}
	elite := army(t, "丙盟", 60, 5)
	for _, id := range []int32{kent, aden} {
		elite[0].observe(warNews(eventWarOn, id))
	}
	if c, _ := elite[0].plan(now); c.castle != aden {
		t.Errorf("很強的血盟應該去亞丁城，實際 %+v", c)
	}
}

// 人在城的另一邊時，也要繞到擋路的城門；已經在裡面就直接打塔。
func TestFindsGateFromAnySide(t *testing.T) {
	now := time.Now()
	b := army(t, "甲盟", 26, 1)[0]
	hold := b.crew.book.hold(3) // 風木城
	b.mapID, b.at = hold.mapID, point{32622, 33360}
	gate := b.barrier(hold, now)
	if gate == nil || gate.at != (point{32590, 33409}) {
		t.Fatalf("從北邊來也要先打西邊的城門，實際 %v", gate)
	}
	b.sieging = true
	if _, _, ok := b.approach(gate.at, 2, now); !ok || walked(b.at, b.path.steps).distance(gate.at) > 2 {
		t.Errorf("應該繞得到城門，實際走到 %v", walked(b.at, b.path.steps))
	}
	b.at = point{hold.tower.x - 2, hold.tower.y}
	if gate := b.barrier(hold, now); gate != nil {
		t.Errorf("已經在塔旁邊了，不用打城門 %v", gate.at)
	}
	b.at = point{32622, 33360}
	b.crew.war.move(gate, true)
	if gate := b.barrier(hold, now); gate != nil {
		t.Errorf("城門破了就直接進去，不用打 %v", gate.at)
	}
}

// 走不出去的地方要用卷軸離開；在遺忘之島用卷軸只會回到島上，所以那裡的人不出征。
func TestLeavesByScroll(t *testing.T) {
	now := time.Now()
	troops := army(t, "丙盟", 60, 4)
	lord := troops[0]
	lord.observe(warNews(eventWarBegin, aden))
	book := *lord.crew.book // 地下洞穴的出口都不能走
	book.gatesOn = map[int16][]int{}
	lord.crew.book = &book
	lord.mapID, lord.at = 308, point{32751, 32823}
	if _, ok := lord.plan(now); ok {
		t.Fatal("沒有卷軸離不開")
	}
	lord.give(t, 950, homeScrollID, 3, " (3)")
	if c, ok := lord.plan(now); !ok || c.castle != aden {
		t.Fatalf("有卷軸就能去亞丁城，實際 %+v", c)
	}
	pkt, _, ok := lord.siege(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_USE_ITEM {
		t.Error("應該先用卷軸離開")
	}
	lord.mapID = lostIsland
	if lord.scrollOut() != 0 {
		t.Error("在遺忘之島用卷軸離不開")
	}
	lord.report(now)
	if _, names := lord.crew.troops("丙盟"); slices.Contains(names, lord.charName) {
		t.Error("島上的人不列入出征名單")
	}
}

// 分開執行的兩批機器人，要靠檔案知道對方占領了哪座城；自己後來看到的比較新，不能被舊消息蓋掉。
func TestSharesCastleOwners(t *testing.T) {
	now := time.Now()
	dir := t.TempDir()
	ours, theirs := army(t, "甲盟", 30, 3)[0], army(t, "丙盟", 60, 3)[0]
	ours.crew.cfg.notes, ours.crew.cfg.prefix = filepath.Join(dir, "notes.json"), "buddy"
	theirs.crew.cfg.notes, theirs.crew.cfg.prefix = filepath.Join(dir, "notes-pan.json"), "pantheon"
	for _, b := range []*companion{ours, theirs} {
		b.observe(warNews(eventWarBegin, kent))
		b.observe(warNews(eventWarBegin, aden))
		b.observe(warNews(eventWarTaken, aden))
	}
	theirs.observe(crowned(aden, theirs.id))
	if ours.crew.war.battle(aden).owner != someoneElse {
		t.Fatal("一開始不知道是誰占領的")
	}
	ours.plan(now.Add(time.Minute))
	if got := ours.crew.war.battle(aden).owner; got != "丙盟" {
		t.Errorf("應該從檔案知道城主是丙盟，實際 %q", got)
	}
	ours.crew.war.change(aden, func(s *battle) { s.owner, s.ownerAt = "乙盟", now.Add(time.Hour) })
	ours.plan(now.Add(2 * time.Minute))
	if got := ours.crew.war.battle(aden).owner; got != "乙盟" {
		t.Errorf("比較舊的消息不能蓋掉新的，實際 %q", got)
	}
}

// 盟員跟著去集合，等級太低的照常練功；走到城門前先打城門，打破之後打塔。
func TestTroopsBreakGateThenTower(t *testing.T) {
	now := time.Now()
	troops := army(t, "甲盟", 26, 5)
	lord, knight := troops[0], troops[1]
	rookie := troops[4]
	rookie.level = siegeLevel - 1
	rookie.report(now)
	lord.observe(warNews(eventWarBegin, kent))
	lord.plan(now)
	if _, _, ok := rookie.siege(now); ok {
		t.Error("等級太低的不用去")
	}
	hold := lord.crew.book.hold(kent)
	gate := hold.gates[0]
	knight.at = point{33060, 32771}
	if pkt, _, ok := knight.siege(now); !ok || pkt == nil || knight.trip.why != whySiege || !knight.sieging {
		t.Fatalf("盟員應該出發去集合點，正在做 %q", knight.trip.why)
	}
	if knight.report(now); knight.crew.posts[knight.charName].squad {
		t.Error("攻城的時候不編隊練功")
	}
	knight.at = point{gate.at.x - 1, gate.at.y}
	knight.stands(gateID, 2736, gate.at, doorShut, "")
	if pkt, _, _ := knight.siege(now); struckAt(pkt) != gateID {
		t.Errorf("站在城門前應該打城門，實際打 %d", struckAt(pkt))
	}
	if _, left := knight.actors[gateID]; left {
		t.Error("城門不是怪物，打完不要留在名單裡")
	}
	knight.observe(doorAction(gateID, doorDown))
	knight.at, knight.nextAttack = point{hold.tower.x - 1, hold.tower.y}, time.Time{}
	knight.stands(towerID, 2377, hold.tower, 0, "")
	if pkt, _, _ := knight.siege(now); struckAt(pkt) != towerID {
		t.Errorf("城門破了之後應該打塔，實際打 %d", struckAt(pkt))
	}
}

// 皇冠出現後只有盟主去點，其他人讓開；占領後改成守城，攻城結束就回去練功。
func TestLordTakesCrownThenDefends(t *testing.T) {
	now := time.Now()
	troops := army(t, "甲盟", 26, 4)
	lord, knight := troops[0], troops[1]
	lord.observe(warNews(eventWarBegin, kent))
	lord.plan(now)
	hold := lord.crew.book.hold(kent)
	for _, w := range hold.gates {
		w.open.Store(true)
	}
	for i, b := range troops[:2] {
		b.at = point{hold.tower.x - 1, hold.tower.y + int32(i)}
		b.stands(crownID, b.crew.book.crownGfx, hold.tower, 0, "")
	}
	if pkt, _, _ := lord.siege(now); struckAt(pkt) != crownID {
		t.Errorf("盟主應該點皇冠，實際 %d", struckAt(pkt))
	}
	if pkt, _, _ := knight.siege(now); struckAt(pkt) != 0 || pkt == nil {
		t.Error("盟員不能點皇冠，要走開讓路")
	}
	spots := map[point]bool{}
	for rank := range siegeCrowd { // 所有人站好之後，盟主還是走得到塔
		knight.rank, knight.trip = rank, journey{}
		knight.standBy(hold, now)
		spot := knight.trip.at
		d := point{spot.x - hold.tower.x, spot.y - hold.tower.y}
		if max(d.x, -d.x) < 3 || max(d.y, -d.y) < 3 || spots[spot] {
			t.Fatalf("第 %d 個人站在 %v，擋到路或和別人重疊", rank, d)
		}
		spots[spot] = true
	}
	knight.rank = 1

	lord.observe(crowned(kent, lord.id))
	lord.observe(warNews(eventWarTaken, kent))
	if s := lord.crew.war.battle(kent); s.owner != "甲盟" {
		t.Fatalf("城主應該是甲盟，實際 %q", s.owner)
	}
	if hold.gates[0].open.Load() {
		t.Error("占領後城門會修好")
	}
	c, ok := lord.plan(now)
	if !ok || !c.defend || c.castle != kent {
		t.Fatalf("占領後應該守城，實際 %+v", c)
	}
	hold.gates[0].open.Store(true)
	const foe = 7001
	knight.at, knight.target = point{hold.tower.x - 2, hold.tower.y}, 0
	knight.loseObject(crownID)
	knight.stands(foe, 0, point{hold.tower.x - 3, hold.tower.y}, 0, "敵盟")
	knight.actors[foe] = func(a actor) actor { a.player = true; return a }(knight.actors[foe])
	knight.nextAttack = time.Time{}
	if pkt, _, _ := knight.siege(now); struckAt(pkt) != foe {
		t.Errorf("守城時要趕走外人，實際打 %d", struckAt(pkt))
	}

	lord.observe(warNews(eventWarEnd, kent))
	if _, ok := lord.plan(now); ok {
		t.Error("攻城結束後不該還有目標")
	}
	knight.at = hold.muster
	if _, _, ok := knight.siege(now); ok || knight.sieging {
		t.Error("攻城結束後應該回去練功")
	}
}

// 有主人的城要先在旗子外面集合，全員離開旗子後才宣戰；沒有盟徽的要先設。
func TestDeclaresWarFromOutside(t *testing.T) {
	now := time.Now()
	troops := army(t, "甲盟", 30, 4)
	lord := troops[0]
	lord.observe(warNews(eventWarBegin, kent))
	lord.crew.war.change(kent, func(s *battle) { s.owner = "敵盟" })
	c, ok := lord.plan(now)
	if !ok || !c.muster || c.enemy != "敵盟" {
		t.Fatalf("有主人的城要先集合，實際 %+v", c)
	}
	hold := lord.crew.book.hold(kent)
	for _, b := range troops {
		b.at = hold.muster
	}
	troops[3].at = hold.tower
	for _, b := range troops {
		b.report(now)
	}
	sent := func() (crest, war bool) {
		for {
			pkt := lord.dueTask(now.Add(time.Hour))
			if pkt == nil {
				return crest, war
			}
			switch raw := pkt.RawBytes(); raw[0] {
			case packet.C_OPCODE_UPLOAD_EMBLEM:
				crest = len(raw) >= 1+384
			case packet.C_OPCODE_WAR:
				r := packet.NewReader(raw)
				war = r.ReadC() == 0 && r.ReadS() == "敵盟"
			}
		}
	}
	sent()
	lord.plan(now)
	if _, war := sent(); war {
		t.Error("還有盟員在旗子裡面時不能宣戰")
	}
	troops[3].at = hold.muster
	troops[3].report(now)
	lord.plan(now)
	if crest, war := sent(); !crest || !war {
		t.Errorf("人到齊後應該設盟徽並宣戰：盟徽=%v 宣戰=%v", crest, war)
	}
	if pkt, _, ok := troops[1].siege(now); !ok || struckAt(pkt) != 0 || troops[1].at != hold.muster {
		t.Error("宣戰成功之前要在外面等")
	}
	lord.observe(warBetween(warDeclared, "甲盟", "敵盟"))
	if c, _ = lord.plan(now); !c.declared || c.muster {
		t.Fatalf("宣戰成功後應該進攻，實際 %+v", c)
	}
	lord.observe(warBetween(warCeased, "甲盟", "敵盟")) // 盟主倒下
	if c, _ = lord.plan(now); c.declared || !c.muster {
		t.Errorf("戰爭結束後要重新集合，實際 %+v", c)
	}
	for range declareTries + 1 {
		now = now.Add(declareWait + musterFor)
		for _, b := range troops {
			b.report(now)
		}
		c, ok = lord.plan(now)
	}
	if ok && c.castle == kent {
		t.Errorf("一直宣戰不成功就換一座城，實際 %+v", c)
	}
}

// 亞丁城要先打倒三座子塔，主塔才打得動。
func TestAdenNeedsSubTowers(t *testing.T) {
	b := army(t, "丙盟", 60, 4)[1]
	hold := b.crew.book.hold(aden)
	b.fallen = map[point]bool{}
	b.at = point{hold.subs[0].x + 1, hold.subs[0].y}
	b.stands(towerID, 2377, hold.subs[0], 0, "")
	if next, left := b.nextSub(hold); !left || next != hold.subs[0] {
		t.Errorf("應該先打旁邊的子塔，實際 %v %v", next, left)
	}
	b.loseObject(towerID)
	if next, _ := b.nextSub(hold); next == hold.subs[0] {
		t.Error("倒下的子塔不用再打")
	}
	b.fallen[hold.subs[1]], b.fallen[hold.subs[2]] = true, true
	if _, left := b.nextSub(hold); left {
		t.Error("倒了三座就可以打主塔")
	}
}

// 沒有主人的城先搶先贏：水不夠時盟員先去買，盟主直接去。要宣戰的城，盟主倒下戰爭就結束，還是要先買水。
func TestLordSkipsShopping(t *testing.T) {
	now := time.Now()
	troops := army(t, "甲盟", 26, 4)
	lord, knight := troops[0], troops[1]
	lord.observe(warNews(eventWarBegin, kent))
	for _, tt := range []struct {
		b     *companion
		enemy string
		shops bool
	}{{lord, "", false}, {knight, "", true}, {lord, "敵盟", true}} {
		b := tt.b
		b.crew.war.assign("甲盟", campaign{castle: kent, enemy: tt.enemy, muster: tt.enemy != "", since: now})
		b.at = b.crew.book.hold(kent).muster
		for i := range b.bag {
			if b.bag[i].info != nil && b.bag[i].info.ItemID == healPotionID {
				b.bag[i].count = 1
			}
		}
		b.nextPlan, b.nextShop = now.Add(time.Hour), time.Time{}
		b.siege(now)
		if shops := !b.nextShop.IsZero(); shops != tt.shops {
			t.Errorf("%s 對手 %q：去買水 %v，應該是 %v", b.charName, tt.enemy, shops, tt.shops)
		}
	}
}

// 亞丁城的反王肯恩站在塔的旁邊：進攻時不理他，照樣打塔、點皇冠；占領之後大家一起打他。
func TestBossByTheTower(t *testing.T) {
	const kane, bossID = 45680, firstNpcID + 77
	now := time.Now()
	troops := army(t, "神盟", 50, 4)
	lord, knight := troops[0], troops[1]
	lord.observe(warNews(eventWarBegin, aden))
	hold := lord.crew.book.hold(aden)
	lord.crew.war.assign("神盟", campaign{castle: aden, since: now})
	for i, b := range troops[:2] {
		at := point{hold.tower.x - 1, hold.tower.y + int32(i)}
		b.at = at
		b.wild(t, bossID, kane, point{hold.tower.x + 2, hold.tower.y + 2})
		if _, _, ok := b.shun(now); !ok {
			t.Fatal("這隻頭目平常應該要躲開")
		}
		b.at, b.sieging, b.lord, b.troopAt = at, true, lord.charName, now.Add(time.Hour)
		b.fallen = map[point]bool{hold.subs[0]: true, hold.subs[1]: true, hold.subs[2]: true}
		b.stands(towerID, 2377, hold.tower, 0, "")
		b.nextAttack = time.Time{}
		if pkt, _ := b.decide(now); struckAt(pkt) != towerID {
			t.Errorf("第 %d 個人應該照樣打塔，實際打 %d", i, struckAt(pkt))
		}
		b.loseObject(towerID)
		b.stands(crownID, b.crew.book.crownGfx, hold.tower, 0, "")
	}
	if pkt, _ := lord.decide(now); struckAt(pkt) != crownID {
		t.Errorf("盟主應該點皇冠，實際 %d", struckAt(pkt))
	}

	lord.crew.war.assign("神盟", campaign{castle: aden, defend: true, since: now})
	knight.loseObject(crownID)
	knight.at, knight.nextAttack = point{hold.tower.x + 1, hold.tower.y + 1}, time.Time{}
	if pkt, _, _ := knight.siege(now); struckAt(pkt) != bossID {
		t.Errorf("占領之後應該一起打頭目，實際打 %d", struckAt(pkt))
	}
	lord.crew.war.assign("神盟", campaign{castle: aden, enemy: "敵盟", since: now})
	if lord.storming() || !knight.storming() {
		t.Error("宣戰之後盟主倒下戰爭就結束，只有盟主還是要躲")
	}
}

// 狄亞得在要塞裡，前一層地下洞穴的座標和它接近；守城時在洞穴裡的人要繼續走，不是已經到了塔的旁邊。
func TestGarrisonKeepsComingFromAnotherMap(t *testing.T) {
	const fortress, cave = 8, 308
	now := time.Now()
	b := army(t, "神盟", 50, 4)[1]
	b.observe(warNews(eventWarBegin, fortress))
	hold := b.crew.book.hold(fortress)
	b.crew.war.assign("神盟", campaign{castle: fortress, defend: true, since: now})
	b.mapID, b.at = cave, point{32990, 32911}
	if b.at.distance(hold.tower) >= hold.tower.distance(hold.muster) {
		t.Fatal("這個位置的座標要比集合的地方更靠近塔")
	}
	b.siege(now)
	if b.trip.place != (place{hold.mapID, hold.muster}) || len(b.trip.legs) != 2 {
		t.Errorf("應該經過兩個出口去要塞集合，實際要去 %v，經過 %d 個", b.trip.place, len(b.trip.legs))
	}
}

func TestCrestIsFullSize(t *testing.T) {
	one, two := crestOf("神之騎士團"), crestOf("諸神殿堂")
	if len(one) != 384 || slices.Equal(one, two) {
		t.Errorf("盟徽應該是 384 位元組而且每個血盟不同，實際 %d", len(one))
	}
	if strings.Count(string(one), "\x00") == len(one) {
		t.Error("盟徽不能是空白的")
	}
}

// 攻城結束時城門會關上。還在城裡的人重新上線後不記得自己攻過城，也要自己想辦法出來。
func TestWalledInGetsOut(t *testing.T) {
	now := time.Now()
	b := army(t, "甲盟", siegeLevel-1, 1)[0]
	keep := b.crew.book.hold(3) // 風木城
	b.mapID, b.at = keep.mapID, point{32580, 33400}
	if _, _, ok := b.siege(now); ok || b.walled {
		t.Fatal("在城牆外面走得掉，不用離開")
	}
	b.at, b.nextWall = point{32675, 33398}, time.Time{}
	b.crew.war.raging.Store(true)
	if _, _, ok := b.siege(now); ok || b.walled {
		t.Fatal("攻城中城門本來就關著")
	}
	b.crew.war.raging.Store(false)
	b.give(t, 970, ivoryHomeID, 1, "")
	pkt, _, ok := b.siege(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_USE_ITEM {
		t.Fatal("被關在城牆裡，應該用象牙塔的回家卷軸離開")
	}
	b.at = point{32640, 33203}
	if _, _, ok = b.siege(now); ok || b.walled || b.sieging {
		t.Error("出來了就去做平常的事")
	}

	// 沒有卷軸，也沒有守門人可以找：從裡面把擋在路上的城門打破
	keep = b.crew.book.hold(4) // 奇巖城
	b.bag = slices.DeleteFunc(b.bag, func(it bagItem) bool { return it.info != nil && it.info.ItemID == ivoryHomeID })
	b.at, b.nextWall, b.doors = point{33629, 32696}, time.Time{}, map[int32]*bulwark{}
	for at, w := range b.crew.book.bulwarks {
		if keep.holds(at.mapID, w.at) {
			b.doors[int32(600+len(b.doors))] = w
		}
	}
	var broken []point
	for range 600 {
		now = now.Add(time.Second)
		from := b.at
		pkt, _, ok := b.siege(now)
		if !ok {
			break
		}
		for _, w := range b.doors {
			if !w.open.Load() && w.parts(from, b.at) {
				t.Fatalf("穿過關著的城門 %v", w.at)
			}
		}
		if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_ATTACK {
			continue
		}
		w := b.doors[packet.NewReader(pkt.RawBytes()).ReadD()]
		if w == nil {
			t.Fatal("打的不是城門")
		}
		broken = append(broken, w.at)
		b.crew.war.move(w, true)
	}
	if b.walled || keep.holds(b.mapID, b.at) || len(broken) == 0 || len(broken) > 2 {
		t.Errorf("應該打破一兩道門走到城外 %v，實際打破 %v，人在 %v", keep.muster, broken, b.at)
	}
}

// 開戰的那一刻所有盟主一起挑城，要分散開來，不能看著同一份人數全擠到同一座城。
func TestLordsSpreadOverCastles(t *testing.T) {
	now := time.Now()
	first := army(t, "盟0", 26, siegeLeast)
	shared := first[0].crew
	lords := []*companion{first[0]}
	for i := 1; i < 100; i++ {
		troops := army(t, fmt.Sprintf("盟%d", i), 26, siegeLeast)
		for _, b := range troops {
			b.crew = shared
			shared.members[b.charName] = b
			b.report(now)
		}
		lords = append(lords, troops[0])
	}
	open := []int32{kent, 2, 3, giran, heine, dwarf}
	for _, id := range open {
		lords[0].observe(warNews(eventWarBegin, id))
		shared.war.change(id, func(s *battle) { s.owner, s.ownerAt = fmt.Sprintf("守%d", id), now })
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, lord := range lords {
		wg.Go(func() {
			<-start
			lord.command(now)
		})
	}
	close(start)
	wg.Wait()
	count := map[int32]int{}
	for _, lord := range lords {
		c, ok := shared.war.campaign(lord.clan)
		if !ok {
			t.Fatalf("%s 沒有目標", lord.clan)
		}
		count[c.castle]++
	}
	for _, id := range open {
		if n := count[id]; n < len(lords)/len(open) || n > len(lords)/len(open)+1 {
			t.Fatalf("%d 個血盟應該平均分到 %d 座城，實際 %v", len(lords), len(open), count)
		}
	}
}

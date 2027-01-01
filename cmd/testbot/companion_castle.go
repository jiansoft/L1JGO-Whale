package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 城主：不攻城的時候回自己的城，找侍從長看金庫、調稅率、領錢、存錢、修城門，再去城裡的地監看一看。
// 伺服器沒有照規則回應時會印出來。
// ============================================================

const (
	clanScrollID = 40124 // 血盟傳送卷軸：城主血盟的人用了會回到城裡

	auditEvery = 3 * time.Hour
	auditFirst = 3 * time.Minute  // 上線多久之後才去
	auditFor   = 12 * time.Minute // 最多花多久，超過就算了
	choreWait  = 6 * time.Second  // 一件事等多久沒有回應就當作失敗
	delveFor   = 40 * time.Second // 在地監裡待多久
	keepStroll = 100              // 侍從長在幾格內就直接走過去

	delveGold   = 10000 // 進地監的費用
	depositGold = 1000

	msgTreasury, msgGiven, msgGateFixed = 309, 143, 990

	whyKeep = "走回城裡辦事"
)

// keepStaff 是一座城裡城主會找的人；沒有地監的城 porter 是 0。
type keepStaff struct {
	chamberlain int32 // 侍從長
	porter      int32 // 送人去地監的人
	action      string
	dungeon     int16
}

var keepStaffs = map[int32]keepStaff{
	1: {70553, 50023, "teleport kentcd", 240},
	2: {chamberlain: 70822},
	3: {chamberlain: 70784},
	4: {70623, 81300, "teleport grtel", 248},
	5: {70880, 71080, "teleport heine-Cdungeon", 252},
	6: {chamberlain: 70665},
	7: {chamberlain: 70721},
	8: {chamberlain: 81155},
}

// castleStaff 判斷這是不是城主會找的 NPC。
func castleStaff(npcID int32) bool {
	for castle, k := range keepStaffs {
		if npcID == k.chamberlain || npcID == k.porter || slices.Contains(keepGuards[castle], npcID) {
			return true
		}
	}
	return false
}

// steward 是城主管理城堡的狀態。
type steward struct {
	keep      int32 // 是哪座城的城主；0 代表不是
	nextAudit time.Time
	auditBy   time.Time  // 正在回城辦事，到這時候為止
	chore     int        // 辦到 chores 的第幾件
	askedAt   time.Time  // 這一件是什麼時候說的
	goldAt    int32      // 說的時候身上有多少錢
	replied   bool       // 伺服器回應了
	left      bool       // 用過卷軸了
	delved    bool       // 進過地監了，可能一進去就被怪物趕出來
	delveBy   time.Time  // 在地監裡待到什麼時候
	gate      *bulwark   // 正在請守門人開的城門
	gateAt    time.Time  // 什麼時候請的
	refused   []*bulwark // 請了也不開，或守門人走不到的
}

// chore 是請侍從長辦的一件事；action 是空的代表點他一下。
type chore struct {
	name, action string
}

var chores = []chore{{name: "和侍從長說話"}, {"查金庫", "inex"}, {"調稅率", "tax"}, {"領錢", "withdrawal"}, {"存錢", "cdeposit"}, {"修城門", "castlegate"}}

// auditing 判斷是不是正在回城辦事。
func (b *companion) auditing() bool { return !b.auditBy.IsZero() }

// wantsAudit 判斷城主現在該不該準備回城。
func (b *companion) wantsAudit(now time.Time) bool {
	return keepStaffs[b.keep].chamberlain != 0 && !b.auditing() && !b.nextAudit.IsZero() && now.After(b.nextAudit) && !b.crew.war.raging.Load()
}

// crowned 記下自己是哪座城的城主；castle 是 0 代表不再是了。
func (b *companion) crowned(castle int32, now time.Time) {
	if castle != b.keep {
		b.nextAudit = now.Add(jitter(auditFirst))
	}
	b.keep = castle
}

// audit 讓城主回城辦事；ok 是 false 代表現在不用。
func (b *companion) audit(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if !b.auditing() {
		if !b.wantsAudit(now) || b.mode != modeFree || len(b.attackers(now)) > 0 {
			return nil, 0, false
		}
		scroll, beside := b.find(clanScrollID), b.nearKeep(now)
		// 困在村莊又沒有卷軸的城主沒辦法買，只能自己走回去：不回城就領不到錢，永遠出不來
		onFoot := !beside && (scroll == 0 || b.townScroll() == 0) && b.stranded() &&
			(scroll != 0 || b.plot([]int32{keepStaffs[b.keep].chamberlain}, whyKeep, now))
		if !onFoot && !beside && (scroll == 0 || b.townScroll() == 0) {
			return nil, 0, false
		}
		b.dropPlans()
		b.captain, b.hosting, b.desk = "", false, 0
		b.steward = steward{keep: b.keep, nextAudit: b.returnBy(now), auditBy: now.Add(auditFor)}
		if beside || scroll == 0 {
			return nil, thinkEvery, true
		}
		return useItem(scroll), 3 * time.Second, true
	}
	if b.keep == 0 || b.crew.war.raging.Load() || now.After(b.auditBy) {
		b.steward = steward{keep: b.keep, nextAudit: b.nextAudit}
		return nil, 0, false
	}
	if len(b.attackers(now)) > 0 || b.target != 0 {
		if pkt, wait, ok = b.fight(now); ok {
			return pkt, wait, true
		}
	}
	staff := keepStaffs[b.keep]
	if b.chore == len(chores) && b.delveBy.IsZero() && !b.left {
		if pkt, wait, ok = b.openUp(now); ok {
			return pkt, wait, true
		}
	}
	switch {
	case !b.delveBy.IsZero():
		if b.mapID == staff.dungeon && now.Before(b.delveBy) {
			pkt, wait = b.idle(now)
			return pkt, wait, true
		}
		return b.leaveKeep(now)
	case b.left:
		return b.leaveKeep(now)
	case b.chore < len(chores):
		if pkt, wait, ok = b.towardKeep(staff.chamberlain, now); ok {
			return pkt, wait, true
		}
		return b.consult(staff.chamberlain, now)
	case staff.porter == 0:
		return b.leaveKeep(now)
	case b.mapID == staff.dungeon:
		fmt.Printf("♜ %s 進到城裡的地監（地圖 %d）\n", b.charName, b.mapID)
		b.delveBy = now.Add(delveFor)
		return nil, thinkEvery, true
	case !b.askedAt.IsZero() && now.Sub(b.askedAt) < choreWait:
		return nil, thinkEvery, true
	case !b.askedAt.IsZero(), b.count(adenaID) < delveGold:
		if b.delved {
			fmt.Printf("♜ %s 進過城裡的地監，怪物太兇先離開了\n", b.charName)
		} else if !b.askedAt.IsZero() {
			fmt.Printf("⚠ %s 付了錢卻進不去城裡的地監\n", b.charName)
		}
		return b.leaveKeep(now)
	}
	id, pkt, wait := b.callOn(staff.porter, now)
	if id == 0 {
		if pkt == nil && wait == 0 {
			return b.leaveKeep(now)
		}
		return pkt, wait, true
	}
	b.askedAt = now
	return npcAction(id, staff.action), 2 * time.Second, true
}

// towardKeep 在別的地圖時走去侍從長那裡；ok 是 false 代表已經在同一張地圖，或是走不過去。
func (b *companion) towardKeep(npc int32, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if _, near := b.standNear(npc, now); near {
		b.dropTrip(whyKeep)
		return nil, 0, false
	}
	if b.trip.why != whyKeep && !b.plot([]int32{npc}, whyKeep, now) {
		return nil, 0, false
	}
	b.auditBy = latest(b.auditBy, b.trip.by.Add(auditFor)) // 走路的時間不算在辦事裡
	return b.travel(now)
}

// nearKeep 判斷侍從長是不是就在附近，走過去就好，不用花錢買卷軸：侏儒城和怪物在同一張地圖。
func (b *companion) nearKeep(now time.Time) bool {
	s, ok := b.standNear(keepStaffs[b.keep].chamberlain, now)
	if !ok || b.at.distance(s.at) > keepStroll {
		return false
	}
	if _, ok = b.trek(s.at); !ok {
		_, ok = b.latched(s.at)
	}
	if !ok {
		b.noWay[s.place] = now.Add(noWayFor)
	}
	return ok
}

// callOn 走到 npc 旁邊；到了時 id 是他。三個都是零值代表過不去。
func (b *companion) callOn(npc int32, now time.Time) (id int32, pkt *packet.Writer, wait time.Duration) {
	s, ok := b.standNear(npc, now)
	if !ok {
		return 0, nil, 0
	}
	if id := b.npcNear(s.nameID); id != 0 {
		return id, nil, 0
	}
	if b.gate != nil && b.gate.open.Load() {
		b.unlatch(b.gate, now)
	}
	if _, ok := b.trek(s.at); !ok {
		if gate, shut := b.latched(s.at); shut {
			pkt, wait, _ = b.unlatch(gate, now)
			return 0, pkt, wait
		}
	}
	if pkt, wait, ok := b.walk(b.whereis(s.nameID, s.at), dealRange-1); ok {
		return 0, pkt, wait
	}
	return 0, nil, 0
}

// ---------- 城門 ----------

// doorman 是看管這道門、從這裡走得到的守門人；門的裡面和外面各站一個。
func (b *companion) doorman(gate *bulwark) (s stand, ok bool) {
	for _, s := range b.crew.book.helpers[gate.keeper] {
		if s.mapID == b.mapID && b.at.distance(s.at) <= keepStroll {
			if _, ok := b.trek(s.at); ok {
				return s, true
			}
		}
	}
	return stand{}, false
}

// latched 是往 goal 的路上，第一道請守門人就會開的城門；ok 是 false 代表不是被城門擋住，或沒有人可以開。
func (b *companion) latched(goal point) (gate *bulwark, ok bool) {
	seams, portals := b.crew.book.seams[b.mapID], b.crew.book.portals[b.mapID]
	terrain := b.crew.lands.of(b.crew.maps, b.mapID)
	way := findPath(b.at, goal, 1, func(at point, heading byte) bool { return terrain.open(at, heading) && !portals[at.step(heading)] }, noToll)
	if walked(b.at, way).distance(goal) > 1 {
		return nil, false
	}
	at := b.at
	for _, heading := range way {
		next := at.step(heading)
		for _, w := range seams[at] {
			if !w.open.Load() && w.parts(at, next) {
				_, ok := b.doorman(w)
				return w, ok && !slices.Contains(b.refused, w)
			}
		}
		at = next
	}
	return nil, false
}

// openUp 把附近的城門都打開；ok 是 false 代表沒有要開的了。
// 攻城結束時城門會關上，還在城裡又沒有卷軸的人就出不去了，城主不開門他們只能一直在裡面打轉。
func (b *companion) openUp(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	for gate := b.shutGate(); gate != nil; gate = b.shutGate() {
		if pkt, wait, ok = b.unlatch(gate, now); ok {
			return pkt, wait, true
		}
	}
	return nil, 0, false
}

// shutGate 是自己的城堡裡還關著、守門人就在附近的城門；都開了是 nil。
func (b *companion) shutGate() *bulwark {
	hold := b.crew.book.hold(b.keep)
	if b.gate != nil || hold == nil || b.mapID != hold.mapID {
		return b.gate
	}
	for at, w := range b.crew.book.bulwarks {
		if w.keeper != 0 && !w.open.Load() && !slices.Contains(b.refused, w) && hold.holds(at.mapID, w.at) {
			if _, ok := b.doorman(w); ok {
				return w
			}
		}
	}
	return nil
}

// unlatch 走去請守門人把城門打開；ok 是 false 代表不用再管這道門了。
func (b *companion) unlatch(gate *bulwark, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.gate != gate {
		b.gate, b.gateAt = gate, time.Time{}
	}
	s, found := b.doorman(gate)
	switch {
	case gate.open.Load() && !b.gateAt.IsZero():
		fmt.Printf("♜ %s 請守門人打開城門 (%d,%d)：可以\n", b.charName, gate.at.x, gate.at.y)
		b.gate = nil
		return nil, 0, false
	case gate.open.Load():
		b.gate = nil
		return nil, 0, false
	case !b.gateAt.IsZero() && now.Sub(b.gateAt) < choreWait:
		return nil, thinkEvery, true
	case !b.gateAt.IsZero():
		fmt.Printf("⚠ %s 請守門人打開城門 (%d,%d)，沒有打開\n", b.charName, gate.at.x, gate.at.y)
		fallthrough
	case !found:
		b.gate, b.refused = nil, append(b.refused, gate)
		return nil, 0, false
	}
	if b.at.distance(s.at) < dealRange {
		if id := b.npcNear(s.nameID); id != 0 {
			b.gateAt = now
			return npcAction(id, "openigate"), 2 * time.Second, true
		}
	}
	if pkt, wait, ok = b.walk(s.at, 1); ok {
		return pkt, wait, true
	}
	b.gate, b.refused = nil, append(b.refused, gate)
	return nil, 0, false
}

// consult 請侍從長依序辦每一件事。
func (b *companion) consult(npc int32, now time.Time) (*packet.Writer, time.Duration, bool) {
	c := chores[b.chore]
	if !b.askedAt.IsZero() {
		done := b.replied || c.action == "cdeposit" && b.count(adenaID) < b.goldAt || c.action == "withdrawal" && b.count(adenaID) > b.goldAt
		if !done && now.Sub(b.askedAt) < choreWait {
			return nil, thinkEvery, true
		}
		if !done {
			fmt.Printf("⚠ %s 請侍從長%s，伺服器沒有回應\n", b.charName, c.name)
		} else if gold := b.count(adenaID) - b.goldAt; gold != 0 {
			fmt.Printf("♜ %s %s：身上的錢 %+d\n", b.charName, c.name, gold)
			if c.action == "withdrawal" { // 先存進血盟倉庫，再由大家去領
				b.levy += gold
			}
		} else {
			fmt.Printf("♜ %s %s：可以\n", b.charName, c.name)
		}
		b.chore++
		b.askedAt = time.Time{}
		return nil, jitter(time.Second), true
	}
	id, pkt, wait := b.callOn(npc, now)
	switch {
	case id == 0 && pkt == nil && wait == 0:
		fmt.Printf("⚠ %s 回到城裡（地圖 %d %v）卻走不到侍從長旁邊\n", b.charName, b.mapID, b.at)
		b.chore = len(chores)
		return nil, thinkEvery, true
	case id == 0:
		return pkt, wait, true
	}
	b.askedAt, b.replied, b.goldAt = now, false, b.count(adenaID)
	if c.action == "" {
		return talkTo(id), 2 * time.Second, true
	}
	return npcAction(id, c.action), 2 * time.Second, true
}

// leaveKeep 用卷軸離開城堡或地監，辦事結束；送到哪個村莊都比自己走出去快。
func (b *companion) leaveKeep(now time.Time) (*packet.Writer, time.Duration, bool) {
	scroll := b.townScroll()
	if scroll == 0 || b.left {
		b.steward = steward{keep: b.keep, nextAudit: b.nextAudit}
		return nil, 0, false
	}
	b.left = true
	b.auditBy = now.Add(5 * time.Second) // 等傳送完成
	return useItem(scroll), 3 * time.Second, true
}

// asking 判斷正在等侍從長回應的是不是這件事。
func (b *companion) asking(action string) bool {
	return b.auditing() && b.chore < len(chores) && !b.askedAt.IsZero() && chores[b.chore].action == action
}

// onCastleWindow 回答城堡的視窗：調稅率、領錢與存錢。
func (b *companion) onCastleWindow(opcode byte, r *packet.Reader) {
	if r.ReadD() != b.id {
		return
	}
	reply := func(opcode byte, write func(w *packet.Writer)) {
		w := packet.NewWriterWithOpcode(opcode)
		w.WriteD(b.id)
		write(w)
		b.later(jitter(time.Second), w)
	}
	switch {
	case opcode == packet.S_OPCODE_TAXRATE && b.asking("tax"):
		low, high := r.ReadC(), r.ReadC()
		rate := low + byte(time.Now().Unix()%6) // 稅太重大家都買不起東西
		b.replied = low == 10 && high == 50
		fmt.Printf("♜ %s 把稅率調成 %d%%\n", b.charName, rate)
		reply(packet.C_OPCODE_TAX, func(w *packet.Writer) { w.WriteC(rate) })
	case opcode == packet.S_OPCODE_DRAWAL && b.asking("withdrawal"):
		if money := r.ReadD(); money > 0 { // 攻城開始時金庫會歸零，全部領出來
			reply(packet.C_OPCODE_WITHDRAW, func(w *packet.Writer) { w.WriteD(money) })
		} else {
			b.replied = true // 金庫沒有錢
		}
	case opcode == packet.S_OPCODE_DEPOSIT && b.asking("cdeposit"):
		if b.count(adenaID) >= depositGold {
			reply(packet.C_OPCODE_DEPOSIT, func(w *packet.Writer) { w.WriteD(depositGold) })
		} else {
			b.replied = true
		}
	}
}

// onCastleNotice 處理侍從長與贖罪的神女回答的系統訊息。
func (b *companion) onCastleNotice(code uint16, args []string) {
	switch {
	case code == msgTreasury && b.asking("inex"):
		b.replied = len(args) == 2 && args[0] != "" && args[1] != ""
		fmt.Printf("♜ %s 查金庫：%v\n", b.charName, args)
	case code == msgGateFixed && b.asking("castlegate"):
		b.replied = true
	case code == msgNoReclaim: // 沒有倒下過，或已經找回來了
		b.penance.absolved, b.penance.at = true, time.Time{}
	}
}

// onPage 處理對話視窗；words 是視窗裡會變的字。城主看到的是可以管理城堡的那一頁，名稱最後是 1。
func (b *companion) onPage(npc int32, page string, words []string) {
	if castle := guardPages[page]; castle != 0 {
		b.onWarTime(castle, words, time.Now())
		return
	}
	if b.onLyra(npc, page) {
		return
	}
	if b.asking("") {
		if b.replied = len(page) > 0 && page[len(page)-1] == '1'; !b.replied {
			fmt.Printf("⚠ %s 是城主，侍從長卻給了「%s」這一頁\n", b.charName, page)
		}
	}
}

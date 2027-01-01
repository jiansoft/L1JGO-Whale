package main

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 呼喚盟友：困在大洞穴又沒有水的人，自己跑幾乎都會倒在路上，倒下一次要練好幾十個小時才賺得回來。
// 同血盟有會呼喚盟友的王族時，就在洞裡的村莊等；王族先把魔力留下來，下次到村莊時把他叫到身邊。
// ============================================================

const (
	callClanID  = 116 // 呼喚盟友
	askCallClan = 729 // 盟主正在呼喚你。你要接受他的呼喚嗎?

	hailEvery   = 5 * time.Second
	hailPause   = 4 * time.Second  // 叫了以後站著不動多久，等他答應
	hailAgain   = time.Minute      // 同一個人隔多久再叫一次
	hailFresh   = 10 * time.Minute // 這麼久沒有聽說會叫人的王族在線上，就不等了
	hailAlive   = time.Minute      // 等的人這麼久沒有出聲，就是走了或下線了
	hailPatient = 6 * time.Hour    // 最多等多久
	hailOffer   = time.Minute      // 會叫人的王族隔多久說一次自己在線上
	rescueAgain = 30 * time.Minute // 專程回村莊叫人，隔多久才再跑一趟
)

// hails 是等著被叫出去的人，以及哪些血盟有人會叫；零值就能用。
type hails struct {
	mu      sync.Mutex
	callers map[string]time.Time // 血盟 → 最近一次知道會叫人的王族在線上
	waiting map[string]castaway  // 角色名稱 → 等著的人
}

// castaway 是一個等著被叫出去的人。
type castaway struct {
	clan   string
	since  time.Time
	seen   time.Time // 上次說自己還在等
	called time.Time // 上次有人叫他
}

// attend 記下 clan 有會叫人的王族在線上。
func (h *hails) attend(clan string, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.callers == nil {
		h.callers = map[string]time.Time{}
	}
	h.callers[clan] = now
}

// manned 判斷 clan 最近有沒有會叫人的王族在線上。
func (h *hails) manned(clan string, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	seen, ok := h.callers[clan]
	return ok && now.Sub(seen) <= hailFresh
}

// wait 說 name 還困著，回傳值不值得等：血盟裡有人會叫，也還沒有等太久。
func (h *hails) wait(name, clan string, now time.Time) bool {
	if !h.manned(clan, now) {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.waiting == nil {
		h.waiting = map[string]castaway{}
	}
	me := h.waiting[name]
	if now.Sub(me.seen) > hailAlive {
		me.since = now
	}
	me.clan, me.seen = clan, now
	h.waiting[name] = me
	return now.Sub(me.since) < hailPatient
}

// next 是 clan 裡輪到要叫的人，等最久的先叫，剛叫過的先不叫；沒有時是空的。
func (h *hails) next(clan string, now time.Time) (name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for who, c := range h.waiting {
		if c.clan == clan && now.Sub(c.seen) <= hailAlive && now.Sub(c.called) >= hailAgain && (name == "" || c.since.Before(h.waiting[name].since)) {
			name = who
		}
	}
	if name != "" {
		c := h.waiting[name]
		c.called = now
		h.waiting[name] = c
	}
	return name
}

// wanted 判斷 clan 裡有沒有人等著被叫。
func (h *hails) wanted(clan string, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.waiting {
		if c.clan == clan && now.Sub(c.seen) <= hailAlive {
			return true
		}
	}
	return false
}

// ---------- 等的人 ----------

// awaitCall 判斷要不要原地等同血盟的王族叫自己出去。
func (b *companion) awaitCall(now time.Time) bool {
	if b.callsClan() != nil { // 血盟裡會叫人的就是自己，沒有人可以等
		return false
	}
	if !b.crew.hails.wait(b.charName, b.clan, now) {
		return false
	}
	if now.Sub(b.stayed) > hailAlive {
		fmt.Printf("⛏ %s 自己出不去，等「%s」的王族叫他出去\n", b.charName, b.clan)
	}
	b.stayed = now
	return true
}

// ---------- 叫人的王族 ----------

// callsClan 是自己會的呼喚盟友，不會時是 nil。
func (b *companion) callsClan() *data.SkillInfo {
	if b.class != classRoyal || b.clan == "" || b.crew.book == nil {
		return nil
	}
	if s := b.crew.book.skills.Get(callClanID); b.knows(s) {
		return s
	}
	return nil
}

// hoarding 判斷王族要不要先把魔力留著：平常一有魔力就拿去放衝擊士氣，永遠湊不到叫人的三十點。
func (b *companion) hoarding(now time.Time) bool {
	return b.callsClan() != nil && b.crew.hails.wanted(b.clan, now)
}

// volunteer 讓大家知道自己在線上、會叫人。只在村莊裡才說的話，帶隊出門十分鐘以後，困住的人以為沒有人會叫，就自己衝出去倒下。
func (b *companion) volunteer(now time.Time) {
	if now.Before(b.nextOffer) {
		return
	}
	b.nextOffer = now.Add(jitter(hailOffer))
	if b.callsClan() != nil {
		b.crew.hails.attend(b.clan, now)
	}
}

// rescue 讓在野外的王族專程回村莊叫人：水很多的時候幾個小時才回去一次，困住的人等不了那麼久。ok 是 false 代表不用，或還不能回去。
func (b *companion) rescue(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if now.Before(b.rescueAt) || !b.hoarding(now) || !b.squadding() || b.sieging || b.mapID != rally.mapID || b.mp < int32(b.callsClan().MpConsume) || len(b.attackers(now)) > 0 {
		return nil, 0, false
	}
	if b.receives(now) {
		return b.hail(now)
	}
	if pkt = b.vanishFrom(now); pkt == nil {
		return nil, 0, false
	}
	b.rescueAt = now.Add(rescueAgain)
	fmt.Printf("⛏ %s 回村莊呼喚盟友\n", b.charName)
	return pkt, 2 * time.Second, true
}

// hail 讓王族把困住的盟友叫到身邊；ok 是 false 代表沒有人在等，或這裡不能叫。
func (b *companion) hail(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	s := b.callsClan()
	if s == nil || now.Before(b.nextHail) {
		return nil, 0, false
	}
	b.nextHail = now.Add(jitter(hailEvery))
	b.crew.hails.attend(b.clan, now)
	if int32(s.MpConsume) > b.mp || !b.receives(now) {
		return nil, 0, false
	}
	heading, found := b.roomAhead()
	if !found {
		return nil, 0, false
	}
	name := b.crew.hails.next(b.clan, now)
	if name == "" {
		return nil, 0, false
	}
	fmt.Printf("⛏ %s 在%s呼喚 %s\n", b.charName, b.whereAmI(), name)
	b.later(time.Second, callClan(name)) // 先轉向空著的那一格
	return b.turnTo(heading), hailPause, true
}

// receives 判斷這裡能不能叫人過來：他沒有水，要在大陸的村莊裡；平常在城堡範圍裡伺服器不讓人過來。
func (b *companion) receives(now time.Time) bool {
	return b.mapID == rally.mapID && b.crew.maps != nil && b.crew.maps.IsSafetyZone(b.mapID, b.at.x, b.at.y) && len(b.attackers(now)) == 0 &&
		!slices.ContainsFunc(b.crew.book.holds, func(h *stronghold) bool { return h.holds(b.mapID, b.at) })
}

// roomAhead 從現在面對的方向開始，找一個面前空著的方向：被叫來的人會站在那一格。
func (b *companion) roomAhead() (heading byte, ok bool) {
	land, taken := b.crew.lands.of(b.crew.maps, b.mapID), b.occupied()
	for turn := range byte(8) {
		if h := (b.heading + turn) % 8; land.open(b.at, h) && !taken[b.at.step(h)] {
			return h, true
		}
	}
	return 0, false
}

// callClan 是對 name 放呼喚盟友；這個魔法的封包帶的是名字。
func callClan(name string) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_USE_SPELL)
	w.WriteC(byte((callClanID - 1) / 8))
	w.WriteC(byte((callClanID - 1) % 8))
	w.WriteS(name)
	return w
}

package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"github.com/l1jgo/server/internal/worldcalc"
)

// ============================================================
// 分紅：狄亞得要塞的稅金來自每個人的買賣，所以分給其他沒有城堡的血盟，等級低的先送。
//
// 城主把領到的稅金存進自己的血盟倉庫；護衛一個人負責一個血盟，領一份出來，走到那個盟主面前用交易拿給他。
// 盟主有空回村時存進自己的血盟倉庫，缺錢的盟員再去領。其他城的城主把稅金存進自己的血盟倉庫，給自己的盟員用。最低階級的盟員不能用倉庫，盟主要先幫他們升階。
// ============================================================

const (
	sharedKeep  = 8  // 稅金要分出去的城：狄亞得要塞
	vaultKeeper = -1 // 在 handbook.helpers 裡代表任何一個倉庫管理員
	vaultFee    = 30 // 領一次的手續費
	vaultHold   = 10 * time.Second
	vaultRest   = 5 * time.Minute

	gatherFor  = time.Minute      // 最後一個人登入之後，再等多久才算大家都上線了
	roundCheck = 30 * time.Second // 城主多久看一次要不要分新的一輪

	leastShare   = 300 // 一份少於這麼多就先不分
	mostCouriers = 40  // 同時最多幾個人去送，其他的繼續保護隊伍
	courierFor   = 12 * time.Minute
	courierNear  = 10 // 盟主在幾格內時走過去交易
	greetNear    = 3  // 盟主看到送錢的人在幾格內就停下來

	doleBelow = 1500 // 錢比這個少的盟員才去領
	doleMost  = 1500
	doleLeast = 100
	dolePart  = 5 // 一次最多領倉庫的幾分之一
	doleRest  = 2 * time.Hour

	guardianLevel = 40 // 幾級以上可以當守護騎士

	eventRank = 27

	vaultList, vaultPut, vaultTake = 5, 4, 5 // 倉庫清單的種類，與存入、領出的編號

	whyVault  = "去血盟倉庫"
	whyParcel = "去送分紅"
)

// parcel 是一個護衛要送去給某個盟主的錢。
type parcel struct {
	to, clan string
	gold     int32 // 已經領到手上的；0 代表還沒有領
	by       time.Time
}

// fund 是分紅的帳本，大家共用。
type fund struct {
	mu sync.Mutex
	ledger
	path  string            // 帳存在哪裡；空的代表不存檔
	users map[string]visit  // 血盟 → 正在用倉庫的人；伺服器一次只讓一個人用
	jobs  map[string]parcel // 護衛 → 正在送的
}

// teller 是一個機器人和血盟倉庫有關的狀態。
type teller struct {
	standing    int16 // 在血盟裡的階級
	nextPromote time.Time

	levy      int32 // 身上要存進血盟倉庫的錢
	carried   int32 // 帳上記著自己帶了多少
	recalled  bool  // 上線後查過帳了
	incoming  int32 // 正在交易、別人要拿給自己的分紅
	draw      int32 // 正要從倉庫領多少；0 代表要存
	openedAt  time.Time
	goldWas   int32
	ordered   bool // 已經說了要存或領多少
	nextVault time.Time

	parcel     parcel
	nextParcel time.Time
	nextDole   time.Time
	nextRound  time.Time
}

// ---------- 帳本 ----------

// hold 讓 name 使用血盟倉庫；別人正在用時回傳 false。
func (f *fund) hold(clan, name string, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u := f.users[clan]; u.by != name && now.Before(u.until) {
		return false
	}
	if f.users == nil {
		f.users = map[string]visit{}
	}
	f.users[clan] = visit{name, now.Add(vaultHold)}
	return true
}

func (f *fund) release(clan, name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.users[clan].by == name {
		delete(f.users, clan)
	}
}

// see 記下血盟倉庫裡現在有多少金幣。
func (f *fund) see(clan string, gold int32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Pots == nil {
		f.Pots = map[string]int32{}
	}
	if f.Pots[clan] != gold {
		f.Pots[clan] = gold
		f.keep()
	}
}

func (f *fund) pot(clan string) int32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Pots[clan]
}

// begin 把 clan 倉庫裡的錢平均分給 levels 裡的血盟，開始新的一輪；上一輪還沒送完時先送完。
func (f *fund) begin(clan string, levels map[string]int32, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	clans := len(levels)
	if clans == 0 || f.Pots[clan]/int32(clans) < leastShare {
		return
	}
	if f.Clan == clan && len(f.Paid) < f.Clans && now.Sub(f.Begun) < roundMost {
		return
	}
	f.Clan, f.Clans, f.Levels, f.Left, f.Begun = clan, clans, levels, f.Pots[clan], now
	f.Share, f.Paid = f.Left/int32(clans), map[string]time.Time{}
	f.keep()
	fmt.Printf("♜ 稅金 %d 分給 %d 個血盟，每個 %d\n", f.Left, clans, f.Share)
}

// assign 幫 name 挑一個還沒有人去送的盟主：血盟等級低的先，一樣時同一張地圖上最近的先。carried 是手上已經領好的錢。
func (f *fund) assign(name string, me post, lords map[string]post, avoid map[string]time.Time, carried int32, now time.Time) (parcel, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if me.clan != f.Clan || f.Share == 0 || carried == 0 && (f.Left < f.Share || len(f.jobs) >= mostCouriers) {
		return parcel{}, false
	}
	busy := map[string]bool{f.Clan: true}
	for _, j := range f.jobs {
		busy[j.clan] = true
	}
	far := func(p post) int32 {
		switch {
		case p.mapID == me.mapID:
			return me.at.distance(p.at)
		case p.camp == me.camp:
			return 1 << 19
		}
		return 1 << 20
	}
	best := ""
	for who, p := range lords {
		if _, due := f.Levels[p.clan]; busy[p.clan] || !due && len(f.Levels) > 0 || !f.Paid[p.clan].IsZero() || p.hp <= 0 || now.Before(avoid[who]) {
			continue
		}
		if best == "" || cmp.Or(cmp.Compare(f.Levels[p.clan], f.Levels[lords[best].clan]), cmp.Compare(far(p), far(lords[best])), cmp.Compare(who, best)) < 0 {
			best = who
		}
	}
	if best == "" {
		return parcel{}, false
	}
	j := parcel{to: best, clan: lords[best].clan, gold: carried, by: now.Add(courierFor)}
	if f.jobs == nil {
		f.jobs = map[string]parcel{}
	}
	f.jobs[name] = j
	if carried == 0 {
		f.Left -= f.Share
	}
	return j, true
}

// refund 把送不出去、存回倉庫的錢算進這一輪還沒領的。
func (f *fund) refund(clan string, gold int32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if clan == f.Clan {
		f.Left += gold
		f.keep()
	}
}

// drew 記下 name 已經把要送的錢領出來了。
func (f *fund) drew(name string, gold int32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if j, ok := f.jobs[name]; ok {
		j.gold = gold
		f.jobs[name] = j
		f.keep()
	}
}

// drop 取消 name 的這一趟；還沒領的錢留給別人送。
func (f *fund) drop(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if j, ok := f.jobs[name]; ok {
		if j.gold == 0 {
			f.Left += f.Share
		}
		delete(f.jobs, name)
	}
}

// settle 記下 name 已經把錢交給盟主了。
func (f *fund) settle(name string, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if j, ok := f.jobs[name]; ok {
		f.Paid[j.clan] = now
		f.Given += int64(j.gold)
		delete(f.jobs, name)
		f.keep()
	}
}

// bound 是 name 正要拿給 lord 多少錢；不是要給他時是 0。
func (f *fund) bound(name, lord string) int32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if j := f.jobs[name]; j.to == lord {
		return j.gold
	}
	return 0
}

// report 是這一輪送了幾個血盟；還沒有分過時是空的。
func (f *fund) report() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Share == 0 && f.Doled == 0 {
		return ""
	}
	return fmt.Sprintf("◎ 分紅 這一輪送了 %d／%d 個血盟，每個 %d，%d 個人正在送；一共送出 %d，盟員領走 %d",
		len(f.Paid), f.Clans, f.Share, len(f.jobs), f.Given, f.Doled)
}

// lords 是現在在線上的每個盟主。
func (c *crew) lords(now time.Time) map[string]post {
	found := map[string]post{}
	c.eachMember(now, func(who string, p post) {
		if p.rank == world.ClanRankPrince {
			found[who] = p
		}
	})
	return found
}

// needy 是盟主在線上、沒有城堡的血盟，以及線上盟員的平均等級。
func (c *crew) needy(now time.Time) map[string]int32 {
	total, people, led := map[string]int32{}, map[string]int32{}, map[string]bool{}
	c.eachMember(now, func(_ string, p post) {
		total[p.clan] += int32(p.level)
		people[p.clan]++
		led[p.clan] = led[p.clan] || p.rank == world.ClanRankPrince
	})
	for clan, n := range people {
		if total[clan] /= n; !led[clan] || c.war.realm(clan).castle != 0 {
			delete(total, clan)
		}
	}
	return total
}

// eachMember 看過每一個在線上、有血盟的人。
func (c *crew) eachMember(now time.Time, f func(who string, p post)) {
	look := func(who string, p post) {
		if p.clan != "" && now.Sub(p.when) < squadFresh {
			f(who, p)
		}
	}
	if bd := c.glimpse(); bd != nil {
		for who, p := range bd.everyone() {
			look(who, p)
		}
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for who, p := range c.present() {
		look(who, p)
	}
}

// ---------- 階級 ----------

// onRank 記下自己的新階級。
func (b *companion) onRank(rank int16, name string) {
	if name == b.charName {
		b.standing = rank
	}
}

// promote 讓盟主把最低階級的盟員升上來，他們才能用血盟倉庫；沒有要升的人時是 nil。
func (b *companion) promote(now time.Time) *packet.Writer {
	if b.standing != world.ClanRankPrince || b.clan == "" || now.Before(b.nextPromote) {
		return nil
	}
	b.nextPromote = now.Add(jitter(20 * time.Second))
	if b.warden { // 人多，也等著要送錢
		b.nextPromote = now.Add(jitter(3 * time.Second))
	}
	var low []string
	rank := map[string]int16{}
	b.crew.eachMember(now, func(who string, p post) {
		if p.clan != b.clan || p.rank != world.ClanRankPublic {
			return
		}
		low, rank[who] = append(low, who), world.ClanRankProbation
		if p.level >= guardianLevel {
			rank[who] = world.ClanRankGuardian
		}
	})
	if len(low) == 0 {
		b.nextPromote = now.Add(jitter(5 * time.Minute))
		return nil
	}
	who := pick(low)
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_RANK_CONTROL)
	w.WriteC(1)
	w.WriteC(byte(rank[who]))
	w.WriteS(who)
	return w
}

// ---------- 分配 ----------

// apportion 讓狄亞得的城主決定稅金分給幾個血盟。要等大家都上線才數得出有幾個盟主，不然會全部分給先上線的那幾個。
func (b *companion) apportion(now time.Time) {
	if b.keep != sharedKeep || b.levy > 0 || !b.crew.allHere.Load() || now.Before(b.nextRound) {
		return
	}
	b.nextRound = now.Add(roundCheck)
	b.crew.listen(now)
	levels := b.crew.needy(now)
	delete(levels, b.clan)
	b.crew.fund.begin(b.clan, levels, now)
}

// ---------- 血盟倉庫 ----------

// mayBank 判斷自己的階級能不能用血盟倉庫。
func (b *companion) mayBank() bool { return b.clan != "" && b.standing > world.ClanRankPublic }

// vaultNear 判斷 at 附近有沒有倉庫。
func (h *handbook) vaultNear(at place, reach int32) bool {
	return slices.ContainsFunc(h.helpers[vaultKeeper], func(s stand) bool { return at.within(s.mapID, s.at, reach) })
}

// vaultTown 是去用倉庫的村莊：已經在旁邊就這裡，不然是最近的村莊、自己的基地；都沒有倉庫時是銀騎士村。
func (b *companion) vaultTown() place {
	here := place{b.mapID, b.at}
	if b.crew.book.vaultNear(here, townNear) {
		return here
	}
	for _, town := range []place{b.nearestTown(), b.base()} {
		if b.crew.book.vaultNear(town, 2*townNear) {
			return town
		}
	}
	return rally
}

// nearestTown 是回家的卷軸現在會送到的村莊；落點每次不太一樣。
func (b *companion) nearestTown() place {
	to := worldcalc.HomeScrollLocation(int(b.mapID), int(b.at.x), int(b.at.y))
	return place{int16(to.Map), point{int32(to.X), int32(to.Y)}}
}

// vaultScroll 用回家的卷軸去 town；不遠、不能離開這張地圖、送不到那裡或沒有卷軸時是 nil。
func (b *companion) vaultScroll(town place, now time.Time) *packet.Writer {
	scroll := b.townScroll()
	if scroll == 0 || now.Before(b.nextHome) || town.within(b.mapID, b.at, scrollFrom) || !b.mayEscape() || !b.nearestTown().within(town.mapID, town.at, townNear) {
		return nil
	}
	b.nextHome, b.trip = now.Add(shopStop), journey{}
	return useItem(scroll)
}

// visitVault 去村裡把 levy 存進血盟倉庫，或領 draw 出來；ok 是 false 代表已經辦好，或現在辦不到。
func (b *companion) visitVault(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if town := b.vaultTown(); !town.within(b.mapID, b.at, townNear) {
		if pkt = b.vaultScroll(town, now); pkt != nil {
			return pkt, 2 * time.Second, true
		}
		if pkt, wait, ok = b.headFor(town, whyVault, now); !ok {
			b.nextVault = now.Add(time.Minute)
		}
		return pkt, wait, ok
	}
	if b.trip.why == whyVault {
		b.trip = journey{}
	}
	if moved := b.count(adenaID) - b.goldWas; b.ordered && (b.draw > 0 && moved > 0 || b.draw == 0 && moved < 0) {
		b.closeVault(now, true)
		return nil, 0, false
	}
	id, pkt, wait := b.callOn(vaultKeeper, now)
	switch {
	case id == 0 && pkt == nil && wait == 0:
		if s, found := b.standNear(vaultKeeper, now); found { // 走不到或不在那裡，下次找別的
			b.noWay[s.place] = now.Add(noWayFor)
		}
		b.closeVault(now, false)
		return nil, 0, false
	case id == 0:
		return pkt, wait, true
	case !b.crew.fund.hold(b.clan, b.charName, now): // 排隊
		return nil, thinkEvery, true
	case b.openedAt.IsZero():
		b.openedAt = now
		return npcAction(id, "retrieve-pledge"), thinkEvery, true
	case now.Sub(b.openedAt) < choreWait:
		return nil, thinkEvery, true
	}
	b.closeVault(now, false)
	return nil, 0, false
}

// closeVault 結束這次使用倉庫；done 是 false 代表沒有辦成，晚一點再來。
func (b *companion) closeVault(now time.Time, done bool) {
	moved := b.count(adenaID) - b.goldWas
	if b.openedAt.IsZero() {
		moved = 0
	}
	f := &b.crew.fund
	switch {
	case !done:
		b.nextVault = now.Add(vaultRest)
	case b.draw > 0 && b.parcel.to != "":
		b.parcel.gold = b.draw
		f.drew(b.charName, b.draw)
	case b.draw > 0:
		f.mu.Lock()
		f.Doled += int64(b.draw)
		f.mu.Unlock()
		if b.endowed() {
			fmt.Printf("♜ %s 從血盟倉庫領了 %d（水 %d 瓶，想買 %s）\n", b.charName, b.draw, b.potions(), b.wishName())
		}
	default:
		b.levy = max(b.levy+moved, 0)
		f.refund(b.clan, -moved)
		if b.keep != 0 {
			fmt.Printf("♜ %s 把稅金 %d 存進血盟倉庫\n", b.charName, -moved)
		}
	}
	f.release(b.clan, b.charName)
	b.draw, b.openedAt, b.ordered = 0, time.Time{}, false
}

// onVault 處理倉庫清單：說要存多少或領多少；沒有要辦的時候按取消，別人才能用。
func (b *companion) onVault(r *packet.Reader) {
	npc, n := r.ReadD(), int(r.ReadH())
	if r.ReadC() != vaultList || b.openedAt.IsZero() || b.ordered {
		return
	}
	gold, pot, adena := int32(0), int32(0), b.crew.book.items.Get(adenaID).Name
	for range n {
		id := r.ReadD()
		_, _, _ = r.ReadC(), r.ReadH(), r.ReadC()
		count := r.ReadD()
		_ = r.ReadC()
		if name := r.ReadS(); name == adena || strings.HasPrefix(name, adena+" (") {
			gold, pot = id, count
		}
	}
	b.goldWas = b.count(adenaID)
	var w *packet.Writer
	switch {
	case b.draw == 0 && b.levy > 0:
		if b.levy = min(b.levy, b.goldWas); b.levy > 0 {
			w, b.ordered = dealPacket(npc, vaultPut, b.find(adenaID), b.levy), true
			pot += b.levy
		}
	case b.draw > 0 && pot >= b.draw && b.goldWas >= vaultFee:
		w, b.ordered = dealPacket(npc, vaultTake, gold, b.draw), true
		pot -= b.draw
	}
	if !b.ordered {
		w = packet.NewWriterWithOpcode(packet.C_OPCODE_BUY_SELL)
		w.WriteD(npc)
		w.WriteC(vaultTake)
		w.WriteH(0)
	}
	b.crew.fund.see(b.clan, pot)
	b.later(jitter(time.Second), w)
}

// bank 把要存的錢放進血盟倉庫。城主與護衛會特地去，其他盟主等自己回村的時候再存；ok 是 false 代表不用。
func (b *companion) bank(now time.Time) (*packet.Writer, time.Duration, bool) {
	b.apportion(now)
	if b.openedAt.IsZero() && b.levy > 0 {
		b.draw = 0
	}
	if b.levy = min(b.levy, b.count(adenaID)); b.levy == 0 || !b.mayBank() || now.Before(b.nextVault) || b.crew.war.raging.Load() {
		return nil, 0, false
	}
	if !b.warden && b.keep == 0 && !b.atBase(townNear) {
		return nil, 0, false
	}
	return b.visitVault(now)
}

// dole 讓缺錢的盟員在村裡時去血盟倉庫領一點；有城堡的血盟照每個人的需要領。ok 是 false 代表不用。
func (b *companion) dole(now time.Time) (*packet.Writer, time.Duration, bool) {
	rich := b.endowed()
	if b.mentor && !rich || !b.mayBank() || b.levy > 0 || !b.squadding() || now.Before(b.nextVault) {
		return nil, 0, false
	}
	if !b.atBase(townNear) {
		b.draw, b.openedAt, b.ordered = 0, time.Time{}, false
		return nil, 0, false
	}
	if b.draw == 0 {
		gold := b.count(adenaID)
		if gold >= doleBelow && !rich || gold < vaultFee || now.Before(b.nextDole) {
			return nil, 0, false
		}
		pot, rest := b.crew.fund.pot(b.clan), doleRest
		most := min(pot/dolePart, doleMost)
		if rich {
			most, rest = min(pot/keepPart, b.shortfall()), keepRest
		}
		if most < doleLeast {
			return nil, 0, false
		}
		b.draw, b.nextDole = most, now.Add(rest)
	}
	return b.visitVault(now)
}

// ---------- 送錢 ----------

// courier 讓護衛把一份稅金送去給其他血盟的盟主；ok 是 false 代表沒有要送。
func (b *companion) courier(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if !b.warden || !b.mayBank() || b.standing == world.ClanRankPrince || b.levy > 0 || b.crew.war.raging.Load() {
		return nil, 0, false
	}
	f, j := &b.crew.fund, &b.parcel
	if j.to == "" && !b.takeJob(now) {
		return nil, 0, false
	}
	p, known := b.crew.post(j.to)
	if !known || now.After(j.by) || b.crew.member(j.to) == nil {
		b.fail(now)
		return nil, 0, false
	}
	if j.gold == 0 {
		if b.draw == 0 {
			f.mu.Lock()
			b.draw = f.Share
			f.mu.Unlock()
		}
		if pkt, wait, ok = b.visitVault(now); !ok && j.gold == 0 {
			b.fail(now)
		}
		return pkt, wait, ok
	}
	if p.mapID == b.mapID && b.at.distance(p.at) <= courierNear {
		if b.trip.why == whyParcel {
			b.trip = journey{}
		}
		if b.call.to != j.to {
			b.call = call{to: j.to, gold: j.gold, by: now.Add(callFor)}
		}
		if pkt, wait, ok = b.visitRoyal(now); !ok { // 他正在打怪，在旁邊等一下
			return nil, thinkEvery, true
		}
		return pkt, wait, true
	}
	if pkt, wait, ok = b.goNear(place{p.mapID, p.at}, whyParcel, now); !ok {
		b.fail(now)
	}
	return pkt, wait, ok
}

// takeJob 接下一趟要送的；去不了的盟主留給別人。
func (b *companion) takeJob(now time.Time) bool {
	if now.Before(b.nextParcel) || now.Before(b.nextVault) {
		return false
	}
	b.nextParcel = now.Add(jitter(20 * time.Second))
	me, _ := b.crew.post(b.charName)
	lords := b.crew.lords(now)
	j, ok := b.crew.fund.assign(b.charName, me, lords, b.avoid, b.parcel.gold, now)
	if !ok {
		if b.parcel.gold > 0 { // 沒有人要送了，還回去
			b.levy, b.parcel = b.parcel.gold, parcel{}
		}
		return false
	}
	b.parcel = j
	p := lords[j.to]
	if trip, found := b.tripTo(place{p.mapID, p.at}, wardNear, whyParcel, now); p.mapID != b.mapID && (!found || b.tooFar(trip, now)) {
		b.fail(now)
		return false
	}
	return true
}

// fail 放棄這一趟；已經領出來的錢改送給別人。
func (b *companion) fail(now time.Time) {
	if !b.openedAt.IsZero() {
		b.closeVault(now, false)
	}
	b.cantReach(b.parcel.to, now)
	b.crew.fund.drop(b.charName)
	b.hangUp()
	b.parcel, b.draw = parcel{gold: b.parcel.gold}, 0
	if b.trip.why == whyParcel || b.trip.why == whyVault {
		b.trip = journey{}
	}
}

// cantReach 記下去不了的人，一陣子以後再考慮。
func (b *companion) cantReach(name string, now time.Time) {
	if b.avoid == nil {
		b.avoid = map[string]time.Time{}
	}
	b.avoid[name] = now.Add(wardRetry)
}

// handed 在送錢的交易結束時收尾。
func (b *companion) handed(done bool) {
	if !done || b.parcel.to == "" || b.call.to != b.parcel.to {
		return
	}
	fmt.Printf("✉ %s 把 %d 送給「%s」的盟主 %s\n", b.charName, b.parcel.gold, b.parcel.clan, b.parcel.to)
	b.crew.fund.settle(b.charName, time.Now())
	b.parcel = parcel{}
}

// takeGift 讓盟主在有人送錢來時停下來面對他；ok 是 false 代表沒有人來。
func (b *companion) takeGift(now time.Time) (*packet.Writer, time.Duration, bool) {
	if b.standing != world.ClanRankPrince || len(b.attackers(now)) > 0 {
		return nil, 0, false
	}
	guest := b.crew.guest(b.charName, now)
	if guest == "" || b.crew.fund.bound(guest, b.charName) == 0 {
		return nil, 0, false
	}
	a, seen := b.player(guest)
	if !seen || b.at.distance(a.at) > greetNear {
		return nil, 0, false
	}
	if h := b.at.headingTo(a.at); b.at.distance(a.at) == 1 && h != b.heading {
		return b.turnTo(h), thinkEvery, true
	}
	return nil, thinkEvery, true
}

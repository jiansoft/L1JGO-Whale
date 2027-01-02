package main

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ============================================================
// 血盟倉庫：城主把領到的稅金存進自己的血盟倉庫，給自己的盟員買守城的水和裝備，不分給別的血盟。
// 別的血盟由有錢的盟員存一些進去，缺錢的盟員去領（companion_kinship.go）。最低階級的盟員不能用倉庫，盟主要先幫他們升階。
// ============================================================

const (
	vaultKeeper = -1 // 在 handbook.helpers 裡代表任何一個倉庫管理員
	vaultFee    = 30 // 領一次的手續費
	vaultHold   = 10 * time.Second
	vaultRest   = 5 * time.Minute

	doleBelow = 1500 // 錢比這個少的盟員就去領
	doleMost  = 2500 // 夠買一次魔法袋
	doleLeast = 100
	dolePart  = 5 // 一次最多領倉庫的幾分之一
	doleRest  = 2 * time.Hour
	doleSoon  = 30 * time.Minute // 一個人練功的沒有隊友分水給他，這麼久就能再領

	guardianLevel = 40 // 幾級以上可以當守護騎士

	eventRank = 27

	vaultList, vaultPut, vaultTake = 5, 4, 5 // 倉庫清單的種類，與存入、領出的編號

	whyVault = "去血盟倉庫"
)

// fund 是血盟倉庫的帳本，大家共用。
type fund struct {
	mu sync.Mutex
	ledger
	path   string                     // 帳存在哪裡；空的代表不存檔
	users  map[string]visit           // 血盟 → 正在用倉庫的人；伺服器一次只讓一個人用
	goods  map[string]map[int32]int32 // 血盟 → 倉庫裡每種道具有幾個，上次有人打開時看到的
	agents map[string]visit           // 血盟 → 正在替大家找工匠的人
}

// teller 是一個機器人和血盟倉庫有關的狀態。
type teller struct {
	nextPromote time.Time

	levy      int32 // 身上要存進血盟倉庫的錢
	carried   int32 // 帳上記著自己帶了多少
	standing  int16 // 在血盟裡的階級
	recalled  bool  // 上線後查過帳了
	draw      int32 // 正要從倉庫領多少；0 代表要存
	advance   bool  // 領的是離開歐姆地監的旅費，見 ransom
	openedAt  time.Time
	goldWas   int32
	ordered   bool // 已經說了要存或領多少
	nextVault time.Time

	nextDole    time.Time
	nextTribute time.Time
	grant       int32 // 回到村裡以後可以向血盟倉庫領多少錢來買水

	parcel    *parcel // 這次要放或領的是材料，不是錢
	nextStash time.Time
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

// report 是盟員一共從血盟倉庫領走多少錢、放了多少材料、換了幾份東西；都還沒有時是空的。
func (f *fund) report() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Doled+f.Stored+f.Traded+f.Given+f.Left+f.Claimed == 0 {
		return ""
	}
	return fmt.Sprintf("◎ 血盟倉庫 盟員一共領走 %d 元，放進 %d 個材料，換了 %d 份東西，存進 %d 元，留給盟友 %d 件，領走 %d 件", f.Doled, f.Stored, f.Traded, f.Given, f.Left, f.Claimed)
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
	to := b.getback()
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
	if b.ordered && b.served() {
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

// served 判斷說要放或領的東西是不是已經辦好了。
func (b *companion) served() bool {
	if b.parcel != nil {
		return b.delivered()
	}
	moved := b.count(adenaID) - b.goldWas
	return b.draw > 0 && moved > 0 || b.draw == 0 && moved < 0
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
		if b.nextVault = now.Add(vaultRest); b.draw > 0 { // 沒領到，等一下再來
			b.nextDole = b.nextVault
		}
	case b.parcel != nil:
		if len(b.parcel.take) == 0 {
			b.stow(now)
		}
	case b.draw > 0:
		f.mu.Lock()
		f.Doled += int64(b.draw)
		f.mu.Unlock()
		if b.endowed() {
			fmt.Printf("♜ %s 從血盟倉庫領了 %d（水 %d 瓶，想買 %s）\n", b.charName, b.draw, b.potions(), b.wishName())
		}
	default:
		b.levy = max(b.levy+moved, 0)
		if b.keep != 0 {
			fmt.Printf("♜ %s 把稅金 %d 存進血盟倉庫\n", b.charName, -moved)
		} else {
			f.give(int64(-moved))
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
	goods, ids := map[int32]int32{}, map[int32]int32{}
	for range n {
		id, _, gfx, bless := r.ReadD(), r.ReadC(), r.ReadH(), r.ReadC()
		count := r.ReadD()
		_ = r.ReadC()
		name := r.ReadS()
		if name == adena || strings.HasPrefix(name, adena+" (") {
			gold, pot = id, count
		} else if info := b.crew.book.identify(name, gfx, bless); info != nil {
			goods[info.ItemID] += max(count, 1)
			ids[info.ItemID] = id
		}
	}
	b.goldWas = b.count(adenaID)
	var w *packet.Writer
	switch {
	case b.parcel != nil:
		w = b.consign(npc, n, goods, ids)
		b.ordered = w != nil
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
	b.crew.fund.stock(b.clan, goods)
	b.later(jitter(time.Second), w)
}

// bank 把要存的錢放進血盟倉庫。城主會特地去存稅金，有錢的盟員在村裡時順便存一些；ok 是 false 代表不用。
func (b *companion) bank(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.levy == 0 && b.parcel == nil && b.openedAt.IsZero() {
		b.levy = b.tribute(now)
	}
	if b.openedAt.IsZero() && b.levy > 0 {
		b.draw = 0
	}
	if b.openedAt.IsZero() { // 倉庫已經打開的，要讓它辦完、換別人用
		b.levy = min(b.levy, max(b.count(adenaID)-b.fareHome(), 0))
	}
	if b.levy == 0 || b.parcel != nil || !b.mayBank() || now.Before(b.nextVault) || b.crew.war.raging.Load() {
		return nil, 0, false
	}
	if b.keep == 0 && !b.atBase(townNear) {
		b.levy, b.openedAt, b.ordered = 0, time.Time{}, false
		return nil, 0, false
	}
	if pkt, wait, ok = b.visitVault(now); !ok && b.keep == 0 {
		b.levy = 0 // 沒存成的下次再說，不要擋住別的事
	}
	return pkt, wait, ok
}

// doleHere 判斷現在能不能去血盟倉庫領錢：編隊的人回到基地時；練到指定的等級、自己到處練功的人沒有基地，路過有倉庫的村莊時。
// 以前後面這種人領不到，龍騎士錢用完以後買不起水，打兩隻就要休息，賺到的經驗只有別人的四分之一。
func (b *companion) doleHere() bool {
	if b.squadding() {
		return b.atBase(townNear)
	}
	return b.orphaned() && b.onOwn() && b.crew.book != nil && b.crew.book.vaultNear(place{b.mapID, b.at}, townNear)
}

// dole 讓缺錢的盟員在村裡時去血盟倉庫領一點，見 allowance；ok 是 false 代表不用。
func (b *companion) dole(now time.Time) (*packet.Writer, time.Duration, bool) {
	if !b.mayBank() || b.levy > 0 || b.parcel != nil || now.Before(b.nextVault) {
		return nil, 0, false
	}
	if !b.doleHere() {
		b.draw, b.openedAt, b.ordered = 0, time.Time{}, false
		return nil, 0, false
	}
	if b.draw == 0 {
		if b.count(adenaID) < vaultFee || now.Before(b.nextDole) {
			return nil, 0, false
		}
		gold, rest := b.allowance()
		if gold < doleLeast {
			return nil, 0, false
		}
		b.draw, b.nextDole = gold, now.Add(rest)
	}
	return b.visitVault(now)
}

// cantReach 記下去不了的人，一陣子以後再考慮。
func (b *companion) cantReach(name string, now time.Time) {
	if b.avoid == nil {
		b.avoid = map[string]time.Time{}
	}
	b.avoid[name] = now.Add(wardRetry)
}

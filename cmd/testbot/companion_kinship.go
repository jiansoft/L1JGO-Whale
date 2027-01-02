package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 血盟互助：盟員不用同一隊、不用站在一起，也能互相幫忙。
// 有錢的把多的存進血盟倉庫，沒錢買水、或只差一點就買得起好裝備的去領；
// 打到自己用不到的裝備與技能書，先問全盟有沒有人要，有人要就留著，
// 回到村裡放進血盟倉庫，等他回村時領走。
// ============================================================

const (
	richKeep     = 8000 // 自己留這麼多錢，多的存進血盟倉庫
	tributeLeast = 2000 // 多出這麼多才值得跑一趟
	tributeEvery = 20 * time.Minute
	potEnough    = 50_000 // 倉庫裡有這麼多錢就夠大家用了

	kinLook  = 25 * time.Second // 用不到的東西先留這麼久，看有沒有盟友要
	asksMost = 4                // 同時跟盟友要幾樣東西
)

// clansmen 是 clan 在線上的每一個人；不要修改內容。
func (c *crew) clansmen(clan string) []*poster {
	if clan == "" {
		return nil
	}
	if bd := c.glimpse(); bd != nil {
		return bd.clans[clan]
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var all []*poster
	for name, p := range c.present() {
		if p.clan == clan {
			all = append(all, &poster{name, p})
		}
	}
	return all
}

// ---------- 裝備與技能書 ----------

// sheds 判斷這一件是不是自己用不到的裝備或技能書。
func (b *companion) sheds(it bagItem) bool {
	if it.info == nil || it.equipped || it.gift || b.banned(it) {
		return false
	}
	if it.info.Category == data.CategoryEtcItem {
		return it.info.ItemType == "spellbook" && !b.wantsBook(it)
	}
	return b.gain(it.info, it.enchant) <= 0 && !b.staked(it)
}

// spares 是背包裡自己用不到的裝備與技能書。
func (b *companion) spares() []int32 {
	var ids []int32
	for _, it := range b.bag {
		if b.sheds(it) {
			ids = append(ids, it.info.ItemID)
		}
	}
	return ids
}

// askers 是有幾個盟友想要這一件自己用不到的東西；背太重時就不留了。
func (b *companion) askers(it bagItem) (people int32) {
	if b.crew.book == nil || !b.squadding() || b.load >= loadNoRegen-loadSlack || it.info == nil || !it.info.Tradeable || !b.sheds(it) {
		return 0
	}
	for _, p := range b.crew.clansmen(b.clan) {
		if p.name != b.charName && slices.Contains(p.asks, it.info.ItemID) {
			people++
		}
	}
	return people
}

// bespoken 判斷這一件是不是要留給盟友，回村裡時放進血盟倉庫；裡面已經夠了就不用。
func (b *companion) bespoken(it bagItem) bool {
	people := b.askers(it)
	return people > 0 && people > b.crew.fund.stocked(b.clan, it.info.ItemID)
}

// offering 判斷是不是還在等盟友說要不要這一件；剛撿到的先留一下，再決定要不要丟。
func (b *companion) offering(it bagItem, now time.Time) bool {
	if b.clan == "" || b.load >= loadNoRegen || it.info == nil || !it.info.Tradeable || !b.sheds(it) {
		return false
	}
	since, shown := b.shown[it.id]
	if !shown {
		if b.shown == nil || len(b.shown) > 100 { // 早就丟掉的不用再記著
			b.shown = map[int32]time.Time{}
		}
		since, b.shown[it.id] = now, now
	}
	return now.Sub(since) < kinLook
}

// covet 找出盟友用不到、自己拿到以後進步最多的東西，每個部位最多一樣，進步多的在前面。
// 隊友與旁邊的人有的，好一點點也要；要經過血盟倉庫的，或要請人做的，得好很多才值得。
func (b *companion) covet(now time.Time) []int32 {
	if b.crew.book == nil || b.mentor || !b.squadding() {
		return nil
	}
	if now.Before(b.nextCovet) {
		return b.coveted
	}
	b.nextCovet = now.Add(covetEvery)
	ready, made := wishes{}, wishes{}
	for _, p := range b.squad(squadStray) {
		b.consider(ready, p.spares, 1)
	}
	for _, p := range b.kin(kinNear) {
		b.consider(ready, p.spares, 1)
	}
	for _, p := range b.crew.clansmen(b.clan) {
		if p.name != b.charName {
			b.consider(ready, p.spares, worthTravel)
		}
	}
	b.consider(ready, slices.Collect(maps.Keys(b.crew.fund.shelf(b.clan))), worthTravel)
	if b.clan != "" { // 沒有現成的那幾個部位，等材料湊夠時請盟友做
		b.consider(made, b.crew.book.crafts, worthTravel)
		maps.DeleteFunc(made, func(part int32, _ fancy) bool { return ready[part].merit > 0 })
	}
	wants := append(ready.ranked(), made.ranked()...)
	b.coveted = slices.Clone(wants[:min(len(wants), asksMost)]) // 已經公佈出去的不能改，每次都用新的
	return b.coveted
}

// fancy 是想要的一樣東西，拿到以後強千分之幾。
type fancy struct {
	id    int32
	merit int
}

// wishes 是每個部位最想要的一樣；技能書各算各的。
type wishes map[int32]fancy

// consider 從 ids 裡挑出每個部位進步最多的加進 w，進步不到 least 的不要。
func (b *companion) consider(w wishes, ids []int32, least int) {
	for _, id := range ids {
		info := b.crew.book.items.Get(id)
		if info == nil || !info.Tradeable {
			continue
		}
		part := int32(slotOf(info))
		if info.Category == data.CategoryEtcItem {
			part = -id
		}
		old, merit := w[part], b.merit(info)
		if merit >= least && (merit > old.merit || merit == old.merit && id < old.id) {
			w[part] = fancy{id, merit}
		}
	}
}

// ranked 是想要的東西，進步多的在前面。
func (w wishes) ranked() []int32 {
	list := slices.SortedFunc(maps.Values(w), func(x, y fancy) int { return cmp.Or(cmp.Compare(y.merit, x.merit), cmp.Compare(x.id, y.id)) })
	ids := make([]int32, 0, len(list))
	for _, f := range list {
		ids = append(ids, f.id)
	}
	return ids
}

// claim 在村裡時去血盟倉庫領盟友留下、自己用得到的東西；ok 是 false 代表不用。
func (b *companion) claim(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.pact != nil || b.parcel != nil && len(b.parcel.take) == 0 {
		return nil, 0, false
	}
	if b.parcel == nil {
		if now.Before(b.nextVault) || !b.squadding() || !b.mayBank() || b.levy > 0 || b.draw > 0 || b.crew.war.raging.Load() ||
			!b.crew.book.vaultNear(place{b.mapID, b.at}, townNear) {
			return nil, 0, false
		}
		var take []lot
		for _, id := range b.covet(now) {
			if b.crew.fund.stocked(b.clan, id) > 0 {
				take = append(take, lot{id, 1})
			}
		}
		if len(take) == 0 || b.count(adenaID) < vaultFee*int32(len(take)) {
			return nil, 0, false
		}
		b.parcel = &parcel{take: take}
	}
	if pkt, wait, ok = b.visitVault(now); ok {
		return pkt, wait, true
	}
	got := int64(0)
	for _, l := range b.parcel.take {
		if info := b.crew.book.items.Get(l.item); b.owns(info) {
			got++
			fmt.Printf("◆ %s「%s」從血盟倉庫領走盟友留下的%s\n", now.Format(time.TimeOnly), b.charName, info.Name)
		}
	}
	b.crew.fund.hand(0, got)
	b.parcel, b.nextCovet = nil, time.Time{}
	return nil, 0, false
}

// ---------- 錢 ----------

// tribute 是現在要存多少錢進血盟倉庫給缺錢的盟友；快存夠錢買想要的東西時先留著。
func (b *companion) tribute(now time.Time) int32 {
	if b.elite() || b.endowed() || !b.squadding() || !b.mayBank() || now.Before(b.nextTribute) || !b.atBase(townNear) {
		return 0
	}
	b.nextTribute = now.Add(jitter(tributeEvery))
	gold, keep := int64(b.count(adenaID)), int64(richKeep)
	if cost := withTax(b.desire.price) + pocketMoney; b.desire.item != 0 && gold*2 >= cost {
		keep = max(keep, cost)
	}
	if spare := min(gold-keep, int64(potEnough-b.crew.fund.pot(b.clan))); spare >= tributeLeast {
		return int32(spare)
	}
	return 0
}

// allowance 是現在可以向血盟倉庫領多少錢，以及領過之後隔多久才能再領。
// 有城堡的血盟照每個人的需要；其他血盟先給沒錢買水的，再幫只差一點就買得起的人補上。
func (b *companion) allowance() (gold int32, rest time.Duration) {
	pot, part := b.crew.fund.pot(b.clan), int32(dolePart)
	switch lack := b.lacks(); {
	case b.endowed():
		return min(pot/keepPart, b.shortfall()), keepRest
	case b.elite():
		return 0, doleRest
	case b.count(adenaID) < doleBelow && !b.squadding():
		return min(pot/part, doleMost), doleSoon
	case b.count(adenaID) < doleBelow:
		return min(pot/part, doleMost), doleRest
	case lack <= pot/part:
		return lack, doleRest
	}
	return 0, doleRest
}

// lacks 是還差多少錢才買得起想要的東西，不用補時是 0。強化普通裝備的卷軸太貴，不向血盟要；象牙塔武器的很便宜。
func (b *companion) lacks() int32 {
	cost := int64(0)
	if n := b.scrollsShort(ivoryWeaponScrollID); n > 0 {
		cost = temperKeep + int64(min(n, temperMost))*ivoryScrolls[ivoryWeaponScrollID].price
	} else if b.desire.item != 0 && !enchants(b.desire.item) {
		cost = withTax(b.desire.price)
	}
	if cost == 0 {
		return 0
	}
	return int32(max(cost-b.savings(), 0))
}

// relief 是回到村裡以後，可以從血盟倉庫領多少錢來買水。
func (b *companion) relief(now time.Time) int32 {
	gold := b.count(adenaID)
	if gold >= doleBelow || gold < vaultFee || now.Before(b.nextDole) || !b.mayBank() || b.crew.book == nil {
		return 0
	}
	gold, _ = b.allowance()
	return max(gold-vaultFee, 0)
}

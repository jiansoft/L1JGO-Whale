package main

import (
	"cmp"
	"fmt"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 困在歐姆地監的村莊：在狄亞得要塞倒下會回到那裡，回家的卷軸也只送得到那裡，沒有賣水，離開至少要四百元。
// 沒有錢的人以前養好血就走出村莊，被圍毆倒下又回到村裡，經驗一直掉。所以先把用不到的消耗品賣給村裡的雜貨商，
// 湊到傳送費就離開，花光也划算；沒有東西可以賣的向血盟倉庫領旅費，倉庫也沒有錢就等同血盟的王族叫他出去。
// ============================================================

const (
	whyRansom = "離開歐姆地監"
	oumPurse  = 10_000 // 從那裡出來要留多少錢：照平常的方式搭傳送，再買水
)

// fareHome 是把稅金存進倉庫時自己要留多少。從狄亞得城出來會到歐姆地監的村莊，那裡就有倉庫；全部存進去就付不起傳送費了。
func (b *companion) fareHome() int32 {
	if b.mapID == oumMap {
		return oumPurse
	}
	return 0
}

// penned 判斷是不是困在歐姆地監的村莊：水快喝完了，錢又不夠照平常的方式搭傳送。
func (b *companion) penned() bool {
	return b.mapID == oumMap && b.squadding() && !b.sieging && b.stranded() && b.potions() <= potionsLow &&
		b.crew.book != nil && b.crew.maps != nil && b.crew.maps.IsSafetyZone(b.mapID, b.at.x, b.at.y)
}

// redeemable 判斷困住時能不能賣掉換傳送費：卷軸、藥水這些消耗品，補血的留著。
func (b *companion) redeemable(it bagItem) bool {
	return it.info != nil && !it.equipped && !it.gift && it.heals == 0 && it.info.Category == data.CategoryEtcItem && it.info.ItemID != adenaID
}

// ransom 讓困在歐姆地監的人湊錢離開；ok 是 false 代表沒有困住，或現在沒有辦法。
func (b *companion) ransom(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.advance { // 正在倉庫領旅費
		if pkt, wait, ok = b.visitVault(now); ok {
			return pkt, wait, true
		}
		b.advance, b.draw = false, 0
	}
	if !b.penned() || len(b.attackers(now)) > 0 {
		return nil, 0, false
	}
	if b.trip.why != whyRansom {
		if b.store.shop == nil && b.trip.why != "" { // 正要走出村莊去別的地方，先放下
			b.dropPlans()
		}
		if pkt, wait, ok = b.shopping(now, shopRange); ok {
			return pkt, wait, true
		}
		way, found := b.wayOutOfOum()
		if !found {
			if gold := min(b.crew.fund.pot(b.clan), oumPurse); gold >= oumFare && b.mayBank() && b.count(adenaID) >= vaultFee && b.parcel == nil && !now.Before(b.nextVault) {
				b.levy, b.draw, b.advance = 0, gold, true // 錢都不在身上了，沒有稅金要存
				return b.visitVault(now)
			}
			if b.awaitCall(now) {
				pkt, wait = b.idle(now)
				return pkt, wait, true
			}
			return nil, 0, false
		}
		if !b.sheltered(way) && b.recuperate(now) { // 送到村外的，先把血養好
			pkt, wait = b.idle(now)
			return pkt, wait, true
		}
		trip, found := b.tripTo(place{way.toMap, way.to}, townNear, whyRansom, now)
		if !found || len(trip.legs) == 0 {
			return nil, 0, false
		}
		b.dropPlans()
		b.steward = steward{keep: b.keep, nextAudit: b.nextAudit} // 城主先出去買水，再回城辦事
		trip.apart = true
		b.trip = trip
		fmt.Printf("⛏ %s 湊到 %d 元，搭傳送離開歐姆地監\n", b.charName, b.count(adenaID))
	}
	return b.travel(now)
}

// sheltered 判斷這道門是不是送到村莊裡；有的選項送到村外的野外。
func (b *companion) sheltered(g gate) bool {
	return b.crew.maps.IsSafetyZone(g.toMap, g.to.x, g.to.y)
}

// wayOutOfOum 是村裡的傳送師送人去大陸的選項裡，身上的錢付得起的一個：送到村莊裡的優先，再來是便宜的。
func (b *companion) wayOutOfOum() (best gate, found bool) {
	for _, i := range b.crew.book.gatesOn[oumMap] {
		g := b.crew.book.gates[i]
		if g.stepped() || g.toMap != rally.mapID || g.price > b.count(adenaID) {
			continue
		}
		if !found || cmp.Or(compareBool(b.sheltered(best), b.sheltered(g)), cmp.Compare(g.price, best.price)) < 0 {
			best, found = g, true
		}
	}
	return best, found
}

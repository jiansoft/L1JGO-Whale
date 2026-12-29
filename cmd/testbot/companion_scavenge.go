package main

import (
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 撿地上的東西
//
// 看到附近地上有東西就去撿：比身上的好就換上，自己用不到的給想要的盟友，都沒有人要的賣給商店，
// 商店不收的丟進垃圾桶。換裝備見 wear，賣東西見 sellSpare，丟東西見 unburden。
// ============================================================

const (
	scavengeNear  = 8               // 幾格內的才去撿
	scavengeEvery = time.Second     // 附近沒有要撿的，隔多久再看一次
	litterFor     = 5 * time.Minute // 地上的道具最多放多久

	kinNear  = 15               // 盟友在幾格內，才走過去給他
	kinChase = 20 * time.Second // 最多跟著他走多久
	kinAgain = time.Minute      // 沒追上，隔多久再試
)

// leftover 是地上的一樣東西。
type leftover struct {
	at    point
	name  string
	info  *data.ItemInfo // 認不出來時是 nil
	count int32
}

// carried 把它當成已經在背包裡，才能用同樣的規則估價。
func (l leftover) carried() bagItem {
	return bagItem{info: l.info, name: l.name, count: max(l.count, 1), enchant: enchantOf(l.name, l.info), heals: potionPower(l.name)}
}

// labelled 由地上的名稱找出是哪一種道具，找不到時是 nil；地上的東西沒有背包圖示可以比對。
func (c *crew) labelled(name string) *data.ItemInfo {
	h := c.book
	if h == nil || h.items == nil {
		return nil
	}
	if known, ok := c.labels.Load(name); ok {
		return known.(*data.ItemInfo)
	}
	plain, _, _ := strings.Cut(name, " (")
	plain, _, _ = strings.Cut(plain, " [")
	info := h.plainly(plain)
	if info == nil { // 有些名稱本身就以「+9」開頭，要先整個比對
		_, plain = splitEnchant(plain)
		info = h.plainly(plain)
	}
	c.labels.Store(name, info)
	return info
}

// plainly 找出名稱完全一樣的道具；祝福、詛咒與普通的同名時，當成普通的。
func (h *handbook) plainly(name string) *data.ItemInfo {
	var found *data.ItemInfo
	for _, info := range h.items.FindByName(name) {
		if info.Name == name && (found == nil || info.Bless == 1 && found.Bless != 1) {
			found = info
		}
	}
	return found
}

// spot 記下地上有一樣東西。
func (b *companion) spot(id int32, l leftover) {
	l.info = b.crew.labelled(l.name)
	b.litter[id] = l
}

// scavenge 去撿附近地上的東西；隊友留給別人的不拿。ok 是 false 代表沒有。
func (b *companion) scavenge(now time.Time) (*packet.Writer, time.Duration, bool) {
	if len(b.litter) == 0 || now.Before(b.nextScavenge) || !b.idles(now) {
		return nil, 0, false
	}
	best, gap := int32(0), int32(scavengeNear+1)
	for id, l := range b.litter {
		d := b.at.distance(l.at)
		if d > gap || d == gap && id > best || !now.After(b.skip[id]) || !b.bears(l) {
			continue
		}
		if b.crew.mayPick(id, b.charName, now) && !b.crew.earmarked(place{b.mapID, l.at}, b.charName, now) {
			best, gap = id, d
		}
	}
	if best == 0 || gap > scavengeNear {
		b.nextScavenge = now.Add(scavengeEvery)
		return nil, 0, false
	}
	if best != b.fetching && !b.crew.direct(b.mapID, b.at, b.litter[best].at) { // 隔著牆，要繞很遠
		b.skip[best] = now.Add(litterFor)
		return nil, 0, false
	}
	b.fetching = best
	return b.pickUp(best, now)
}

// idles 判斷現在有沒有空去撿東西：沒有在打怪、趕路或攻城。
func (b *companion) idles(now time.Time) bool {
	if b.crew.book == nil || b.sieging || b.mode == modeStay || b.target != 0 || b.rushing() || b.store.shop != nil {
		return false
	}
	switch b.trip.why {
	case whyOrder, whyOwner:
		return false
	}
	if p, follows := b.captainPost(now); follows && (p.rushing || p.homing || p.mapID != b.mapID || b.at.distance(p.at) > squadSoon) { // 跟隊伍走遠了，先追上去
		return false
	}
	return len(b.attackers(now)) == 0 && b.hp*100 >= b.maxHP*forageHale
}

// bears 判斷地上這樣東西背不背得動，撿了還能自然回血；認不出來的撿起來再看。
func (b *companion) bears(l leftover) bool {
	return l.info == nil || !forbidden(l.info) && int32(b.load)+b.loadOf(int32(weightOf(l.carried()))) < loadNoRegen
}

// keepFor 讓地上的一樣東西只有 name 可以撿。
func (c *crew) keepFor(id int32, name string, until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pickups == nil {
		c.pickups = map[int32]pickup{}
	}
	if len(c.pickups) >= mostPickups {
		now := time.Now()
		maps.DeleteFunc(c.pickups, func(_ int32, p pickup) bool { return now.After(p.until) })
	}
	c.pickups[id] = pickup{name, until}
}

// earmarked 判斷放在 at 的東西是不是隊友留給 name 以外的人的。
func (c *crew) earmarked(at place, name string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for who, a := range c.alms {
		if who != name && now.Before(a.until) && at.within(a.mapID, a.at, 1) {
			return true
		}
	}
	return false
}

// ---------- 給盟友 ----------

// kin 依序是 reach 格內的盟友，不管是不是同一隊；高手不缺裝備，不算。
func (b *companion) kin(reach int32) iter.Seq2[string, *post] {
	return func(yield func(string, *post) bool) {
		if b.clan == "" {
			return
		}
		for name, p := range b.nearby(reach) {
			if p.clan == b.clan && !p.mentor && !yield(name, p) {
				return
			}
		}
	}
}

// heirloom 是自己用不到、這個人用得到的一疊東西：他穿了比較好的裝備、他才喝得了的藥水，或他快學得會的技能書。沒有時是 false。
func (b *companion) heirloom(p *post) (bagItem, bool) {
	for _, it := range b.bag {
		if it.info == nil || it.equipped || it.gift || b.banned(it) {
			continue
		}
		if slices.Contains(p.asks, it.info.ItemID) && b.sheds(it) {
			it.count = 1
			return it, true
		}
		if p.stock[it.kind()] == 0 && it.info.Tradeable && b.serves(it, p.class, p.level, p.spells) && !b.serves(it, b.class, b.level, b.spells) {
			it.count = max(it.count, 1)
			return it, true
		}
	}
	return bagItem{}, false
}

// passDown 把水、錢或自己用不到的東西拿去放在附近盟友的腳邊；ok 是 false 代表沒有要給的。
func (b *companion) passDown(now time.Time) (*packet.Writer, time.Duration, bool) {
	if b.clan == "" || !b.squadding() || now.Before(b.nextKin) || !b.idles(now) {
		return nil, 0, false
	}
	wish := map[string]*post{}
	for name, p := range b.kin(kinNear) {
		if p.hp <= 0 || p.hunted {
			continue
		}
		if id, _ := b.present(name, *p); id != 0 {
			wish[name] = p
		}
	}
	if len(wish) == 0 {
		b.nextKin, b.kinBy = now.Add(almsEvery), time.Time{}
		return nil, 0, false
	}
	if b.kinBy.IsZero() {
		b.kinBy = now.Add(kinChase)
	}
	for _, name := range slices.Sorted(maps.Keys(wish)) {
		p := wish[name]
		if b.at.distance(p.at) > almsReach {
			if pkt, wait, ok := b.walk(p.at, almsReach-1); ok && now.Before(b.kinBy) {
				return pkt, wait, true
			}
			continue
		}
		if id, count := b.present(name, *p); b.crew.leaveFor(name, place{b.mapID, b.at}, now) {
			b.nextKin, b.kinBy = now.Add(almsEvery), time.Time{}
			fmt.Printf("◆ %s「%s」把%s×%d送給盟友「%s」\n", now.Format(time.TimeOnly), b.charName, b.itemName(id), count, name)
			return b.putDown(id, count), thinkEvery, true
		}
	}
	b.nextKin, b.kinBy = now.Add(kinAgain), time.Time{}
	return nil, 0, false
}

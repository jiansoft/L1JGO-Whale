package main

import (
	"cmp"
	"iter"
	"maps"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 分享：隊伍一起行動，水和錢也合起來用。水多的分給快喝完的，有錢的分給買不起水的，
// 就不用為了一個人整隊跑回村裡，也不會有人一直坐著回血。
// ============================================================

const (
	richAbove  = 1200 // 錢比這個多，才分給沒水又沒錢的隊友
	poorBelow  = 300  // 錢比這個少就買不了幾瓶水
	wealthy    = 4000 // 錢比這個多時，隊友水還沒喝完也先分給他
	almsGold   = 3000 // 一次最多給一個人多少
	leastWater = 4    // 一次至少分幾瓶水，太少不值得停下來
	almsReach  = 3    // 走到幾格內才放下
	almsEvery  = 3 * time.Second
	almsExpire = 40 * time.Second
	almsTaken  = 3 * time.Second // 放下這麼久還看不到東西，就是撿走了
	almsLeast  = 100             // 湊錢時至少給多少，太少不值得跑一趟
)

// alms 是放在地上、留給某個隊友的東西。
type alms struct {
	place
	since, until time.Time
}

// donate 把錢、水或他才用得到的東西放在旁邊的隊友腳邊；沒有要給的人時是 nil。
func (b *companion) donate(now time.Time) *packet.Writer {
	if b.mentor || now.Before(b.nextAlms) || !b.squadding() || b.crew.book == nil || len(b.attackers(now)) > 0 {
		return nil
	}
	b.nextAlms = now.Add(almsEvery)
	near := b.squad(almsReach)
	for _, name := range slices.SortedFunc(maps.Keys(near), func(p, q string) int { // 隊長擋在前面，先給他，再給最缺水的
		return cmp.Or(compareBool(q == b.captain, p == b.captain), cmp.Compare(near[p].water, near[q].water), cmp.Compare(p, q))
	}) {
		p := near[name]
		if p.hunted || p.hp <= 0 || p.mentor {
			continue
		}
		id, count := b.present(name, p)
		if id == 0 || !b.crew.leaveFor(name, place{b.mapID, b.at}, now) {
			continue
		}
		return b.putDown(id, count)
	}
	return nil
}

// putDown 把東西放在腳邊。
func (b *companion) putDown(id, count int32) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_DROP)
	w.WriteH(uint16(b.at.x))
	w.WriteH(uint16(b.at.y))
	w.WriteD(id)
	w.WriteD(count)
	return w
}

// present 是要給這個隊友的一疊東西和數量；沒有要給時 id 是 0。
func (b *companion) present(name string, p post) (id, count int32) {
	gold := b.count(adenaID)
	if gold >= potionBagGold && b.saving() {
		gold -= potionBagGold
	}
	if b.founding() { // 創盟的錢不分出去
		gold = 0
	}
	if p.water <= fewWater {
		water, least := (b.potions()-p.water)/2, int32(leastWater)
		switch {
		case name == b.captain:
			least /= 2
		case b.captain == "": // 自己是隊長，多留一點
			water /= 2
		}
		if water = min(water, b.count(healPotionID), p.room); water >= least { // 魔法袋裡的水不能給人
			return b.find(healPotionID), water
		}
		if gold >= richAbove && p.stock[adenaID] < poorBelow {
			return b.find(adenaID), min(almsGold, gold/3)
		}
	}
	if short := min(p.room, stockFull)*bottleGold - p.stock[adenaID]; gold >= wealthy && short >= poorBelow && p.water < 2*stockLow {
		return b.find(adenaID), min(short, almsGold, gold/3) // 在野外就先給：大家都有錢買水，隊長才會判斷回村划算
	}
	spare := b.hastes() - keepHaste
	for _, it := range b.bag {
		if it.info == nil || it.equipped || it.gift {
			continue
		}
		if it.info.ItemID == p.asks && b.gain(it.info, it.enchant) <= 0 {
			return it.id, 1 // 自己用不到，他穿了比較好
		}
		if e := tonic(it); e != nil && e.Type == "haste" && it.info.Tradeable && spare > 0 && p.hastes == 0 {
			return it.id, min(it.count, spare, keepHaste) // 隊伍要一起走，最好每個人都有得喝
		}
		if p.stock[it.kind()] == 0 && it.info.Tradeable && b.serves(it, p.class, p.level, p.spells) && !b.serves(it, b.class, b.level, b.spells) {
			return it.id, max(it.count, 1)
		}
	}
	return 0, 0
}

// ---------- 湊錢買魔法袋 ----------

// pocket 是湊錢給別人時自己要留多少：之後輪得到自己買魔法袋的，夠買幾瓶應急的水就好，不然要留夠買一趟。
func (b *companion) pocket() int32 {
	keep := int32(potionsFull)
	if b.saving() {
		keep = savingWater
	}
	return max(keep-b.potions(), 0) * bottleGold
}

// spare 是這個人有 gold 元時，拿得出多少來湊魔法袋；自己已經夠買的，先留著自己那一份。
func (p post) spare(gold int32) int32 {
	if p.saving && gold >= potionBagGold {
		gold -= potionBagGold
	}
	return max(gold-p.pocket, 0)
}

// sooner 判斷 p 是不是比 q 先買：擋在前面的受傷最多，再來是錢最多的；一樣多時照名字排，大家的答案才會一致。
func sooner(p post, name string, q post, other string) bool {
	return cmp.Or(compareBool(leads(p.class), leads(q.class)), cmp.Compare(p.stock[adenaID], q.stock[adenaID]), cmp.Compare(other, name)) > 0
}

// nextBuyer 是在第 home 個基地裡，輪到誰買魔法袋、還差多少錢；大家的錢湊不到一份時是空的。
func (c *crew) nextBuyer(home int, now time.Time) (name string, buyer post, lack int32) {
	bd := c.glimpse()
	if bd == nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		return nextBuyer(c.present(), home, now)
	}
	bd.mu.Lock() // 同一個基地的人答案都一樣，算一次就好
	defer bd.mu.Unlock()
	p, known := bd.buyers[home]
	if !known {
		p.name, p.buyer, p.lack = nextBuyer(bd.everyone(), home, now)
		bd.buyers[home] = p
	}
	return p.name, p.buyer, p.lack
}

func nextBuyer(everyone iter.Seq2[string, post], home int, now time.Time) (name string, buyer post, lack int32) {
	total := int32(0)
	for who, p := range everyone {
		if p.hp <= 0 || p.mentor || !p.squad || p.camp != home || !camps[home].within(p.mapID, p.at, townNear) || now.Sub(p.when) > squadFresh {
			continue
		}
		total += p.spare(p.stock[adenaID])
		if p.saving && p.stock[adenaID] < potionBagGold && (name == "" || sooner(p, who, buyer, name)) {
			name, buyer = who, p
		}
	}
	gold := buyer.stock[adenaID]
	if name == "" || total-buyer.spare(gold)+gold < potionBagGold {
		return "", post{}, 0
	}
	return name, buyer, potionBagGold - gold
}

// sponsor 在集合的村莊裡，把多的錢拿去放在輪到的人旁邊；ok 是 false 代表不用。
func (b *companion) sponsor(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.mentor || !b.squadding() || b.founding() || b.crew.book == nil || !b.atBase(townNear) || len(b.attackers(now)) > 0 {
		return nil, 0, false
	}
	name, buyer, lack := b.crew.nextBuyer(b.camp, now)
	me := post{saving: b.saving(), pocket: b.pocket()}
	gold := min(me.spare(b.count(adenaID)), lack)
	if name == b.charName || gold < min(almsLeast, max(lack, 1)) {
		return nil, 0, false
	}
	if b.at.distance(buyer.at) > almsReach {
		return b.walk(buyer.at, almsReach-1)
	}
	if now.Before(b.nextChip) || !b.crew.leaveFor(name, place{b.mapID, b.at}, now) {
		return nil, 0, false
	}
	b.nextChip = now.Add(almsEvery)
	return b.putDown(b.find(adenaID), gold), thinkEvery, true
}

// pooling 判斷自己和旁邊的隊員賣掉東西以後，湊不湊得出一份魔法袋。
func (b *companion) pooling(band map[string]post) bool {
	me := post{saving: b.saving(), pocket: b.pocket()}
	total, saving := me.spare(b.purse()), me.saving
	rich := me.saving && b.purse() >= potionBagGold
	if b.mentor { // 不出錢
		total, saving, rich = 0, false, false
	}
	for _, p := range band {
		if p.mapID != b.mapID || b.at.distance(p.at) > squadStray {
			continue
		}
		total += p.spare(p.purse)
		saving = saving || p.saving
		rich = rich || p.saving && p.purse >= potionBagGold
	}
	return rich || saving && total >= potionBagGold
}

// leaveFor 記下有東西留給 name；之前留的還沒撿走時回傳 false。
func (c *crew) leaveFor(name string, at place, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if now.Before(c.alms[name].until) {
		return false
	}
	if c.alms == nil {
		c.alms = map[string]alms{}
	}
	c.alms[name] = alms{at, now, now.Add(almsExpire)}
	return true
}

// received 記下留給 name 的東西已經撿走，別人可以再給他。
func (c *crew) received(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.alms, name)
}

// collect 去撿隊友留給自己的東西；ok 是 false 代表沒有。
func (b *companion) collect(now time.Time) (*packet.Writer, time.Duration, bool) {
	if bd := b.crew.glimpse(); bd != nil && bd.alms[b.charName].until.IsZero() {
		return nil, 0, false
	}
	b.crew.mu.Lock()
	mine := b.crew.alms[b.charName]
	b.crew.mu.Unlock()
	if !now.Before(mine.until) || mine.mapID != b.mapID || b.at.distance(mine.at) > hearRange {
		return nil, 0, false
	}
	for id, at := range b.litter {
		if at.distance(mine.at) <= 1 && now.After(b.skip[id]) && b.crew.mayPick(id, b.charName, now) {
			return b.pickUp(id, now)
		}
	}
	if now.Sub(mine.since) > almsTaken {
		b.crew.received(b.charName)
	}
	return nil, 0, false
}

package main

import (
	"strings"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/itemcalc"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 藥水與技能書：撿到的哪些自己用、哪些留給隊友、多的賣掉
// ============================================================

const (
	longHasteID = 40018 // 強化自我加速藥水：一瓶半小時，賣得到 750 元
	keepHaste   = 2     // 長效的加速藥水自己留幾瓶，多的缺錢時賣掉換水
	blueStatus  = 1002  // 藍色藥水的狀態
	lowMana     = 60    // 魔力低於幾 % 才喝藍色藥水
	bravesMost  = 10    // 加速類、勇敢類的藥水最多各帶幾瓶
	bookSoon    = 4     // 再幾級就學得會的書，值得先給他
)

// tonic 是喝下去的效果；不是藥水時是 nil。
func tonic(it bagItem) *itemcalc.PotionEffect {
	if it.info == nil {
		return nil
	}
	return itemcalc.PotionFor(int(it.info.ItemID))
}

// braves 判斷這種勇敢類的藥水對某個職業有沒有效；職業不對時喝了會白白浪費掉。
func braves(e *itemcalc.PotionEffect, class int) bool {
	dragon := class == classDragonKnight || class == classIllusionist
	switch e.ClassRestrict {
	case "knight":
		return class == classKnight
	case "elf":
		return class == classElf
	case "crown":
		return class == classRoyal
	case "DKIL":
		return dragon
	case "notDKIL":
		return !dragon
	}
	return true
}

// boost 喝加速與勇敢類的藥水：自己練功時一直保持著，陪主人時遇到硬仗才喝。
func (b *companion) boost(now time.Time) *packet.Writer {
	if now.Before(b.nextBoost) || b.crew.book == nil {
		return nil
	}
	if b.trip.why == whyLeave { // 跑出大洞穴要快，還沒遇到怪就先喝，加速和勇敢一起喝
		b.nextBoost = now.Add(2 * time.Second)
	} else {
		enemy, ok := b.actors[b.target]
		if !ok {
			return nil
		}
		training := b.growing() && b.grown() // 13 級以前新手導師會免費加速
		if seconds, hurt := b.outcome(enemy); !training && (seconds < 8 || (hurt+b.pressure(now))*seconds < float64(b.maxHP)*0.3) {
			return nil
		}
		b.nextBoost = now.Add(20 * time.Second)
	}
	best, shortest := int32(0), 0
	for _, it := range b.bag {
		e := tonic(it)
		if e == nil || !(e.Type == "haste" && b.haste == 0 || e.Type == "brave" && b.brave == 0 && braves(e, b.class)) {
			continue
		}
		if best == 0 || e.Duration < shortest { // 先喝時間短的，長效的還能賣錢
			best, shortest = it.id, e.Duration
		}
	}
	if best == 0 {
		return nil
	}
	return useItem(best)
}

// drawsMana 是魔力永遠不夠用的職業：法師與幻術師靠魔法打怪，王族要替全隊放光環，妖精要放三重矢。
func drawsMana(class int) bool {
	return class == classWizard || class == classIllusionist || class == classRoyal || class == classElf
}

// replenish 魔力不夠時喝藍色藥水，法師每次回魔會從三點變成十點，其他職業也有兩三倍。
func (b *companion) replenish(now time.Time) *packet.Writer {
	key := cast{blueStatus, b.id}
	if !b.squadding() || !drawsMana(b.class) || b.mp*100 >= b.maxMP*lowMana || now.Before(b.buffed[key]) {
		return nil
	}
	for _, it := range b.bag {
		if e := tonic(it); e != nil && e.Type == "blue_potion" {
			b.buffed[key] = now.Add(time.Duration(e.Duration) * time.Second)
			return useItem(it.id)
		}
	}
	return nil
}

// lesson 是技能書教的魔法，以及這個職業幾級才學得會；學不會或用不到時是 nil。
func (c *handbook) lesson(it bagItem, class int) (*data.SkillInfo, int) {
	if it.info == nil || it.info.ItemType != "spellbook" || c.reqs == nil {
		return nil, 0
	}
	_, name, _ := strings.Cut(it.info.Name, "(")
	s := c.skills.GetByName(strings.TrimSuffix(name, ")"))
	need := c.reqs.GetLevelReq(int16(class), it.info.ItemID)
	if s == nil || need == 0 || !useful(s) {
		return nil, 0
	}
	return s, max(need, it.info.MinLevel) // 有些書本身另外規定了等級
}

// readUp 讀背包裡已經學得會的技能書。
func (b *companion) readUp(now time.Time) *packet.Writer {
	for _, it := range b.bag {
		if s, need := b.crew.book.lesson(it, b.class); s != nil && int(b.level) >= need && !b.knows(s) && now.After(b.tried[it.id]) {
			b.tried[it.id] = now.Add(retryEvery)
			return useItem(it.id)
		}
	}
	return nil
}

// serves 判斷這樣東西給某個人有沒有用：喝了有效的藥水，或快學得會的技能書。
func (b *companion) serves(it bagItem, class int, level byte, spells spellbook) bool {
	if e := tonic(it); e != nil {
		return e.Type == "brave" && braves(e, class) || e.Type == "blue_potion" && drawsMana(class)
	}
	s, need := b.crew.book.lesson(it, class)
	return s != nil && int(level)+bookSoon >= need && !spells.has(s)
}

// hastes 是身上有幾瓶加速藥水。
func (b *companion) hastes() int32 {
	total := int32(0)
	for _, it := range b.bag {
		if e := tonic(it); e != nil && e.Type == "haste" {
			total += max(it.count, 1)
		}
	}
	return total
}

// excess 是這一疊裡可以賣掉的數量：用不到的全部賣，很少用到的各留幾個；長效的加速藥水在湊得到魔法袋的錢時就賣，
// 袋子裡有更多瓶加速，不然缺錢時留兩瓶。
func (b *companion) excess(it bagItem) int32 {
	if b.useless(it) {
		return max(it.count, 1)
	}
	if b.penned() && b.redeemable(it) {
		return max(it.count, 1)
	}
	if it.info != nil && !it.gift && b.provident() {
		if keep, spare := idle[it.info.ItemID]; spare {
			return max(it.count-keep, 0)
		}
	}
	if !b.squadding() || it.info == nil || it.info.ItemID != longHasteID || it.gift || b.crew.book == nil {
		return 0
	}
	gold, price := b.count(adenaID), b.crew.book.pawn[b.camp][longHasteID]
	if lack := potionBagGold - gold; lack > 0 && price > 0 && b.wantsBag() && it.count*price >= lack {
		return (lack + price - 1) / price
	}
	if gold < stockGold {
		return max(it.count-keepHaste, 0)
	}
	return 0
}

// purse 是身上的錢，加上在集合的村莊賣得掉的東西。
func (b *companion) purse() int32 {
	total := b.count(adenaID)
	if b.crew.book == nil {
		return total
	}
	for _, it := range b.bag {
		if it.info == nil {
			continue
		}
		if price := b.crew.book.pawn[b.camp][it.info.ItemID]; price > 0 {
			total += price * b.excess(it)
		}
	}
	return total
}

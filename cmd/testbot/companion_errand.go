package main

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 替主人跑腿：送東西、買東西，以及撿地上的道具
// ============================================================

const (
	errandFor = 3 * time.Minute // 主人交代的東西，多久沒辦好就算了
	askEvery  = 10 * time.Second
	mostAsks  = 3
	pickFor   = 30 * time.Second
	pickNear  = 2
	pickTold  = 2 * time.Second // 說要撿以後，多久內不見的算是自己撿到的

	mostPickups = 1000 // 記著這麼多誰要撿什麼時，清掉過期的
)

// errand 是主人要的東西。
type errand struct {
	item   int32
	count  int32
	buy    bool      // 不夠的先去買
	by     time.Time // 到時候還沒辦好就算了
	asked  time.Time // 上次提出交易
	asks   int
	warned time.Time // 上次提醒主人轉過來
	given  bool      // 已經放進交易視窗
}

// waters 是給得出去的補血藥水；主人只說「水」時，有哪種就給哪種。
var waters = []int32{healPotionID, strongPotionID, 40012}

// waterOf 是這個機器人能分出來的水有幾瓶。
func waterOf(p post) float64 {
	total := int32(0)
	for _, id := range waters {
		total += p.stock[id]
	}
	return float64(total)
}

func (b *companion) obeyFetch(req request, personal bool, now time.Time) string {
	buy := req.order == orderBuy
	have := func(p post) float64 {
		if req.item == healPotionID && !buy {
			return waterOf(p)
		}
		return float64(p.stock[req.item])
	}
	mine, able := b.elect("跑腿", personal, now, func(p post) float64 {
		score := have(p)
		if buy {
			score += float64(p.stock[adenaID]) / 100
		}
		if !b.heard(p, now) {
			return score / 20 // 走遠的要跑很久才送得到
		}
		return score
	})
	switch {
	case !mine:
		return ""
	case !able && b.crew.book.onSale(req.item):
		return b.offer(fmt.Sprintf("我們都沒有%s 要我去買嗎", req.name), request{order: orderBuy, item: req.item, count: req.count, name: req.name}, false, now)
	case !able:
		return "我們都沒有" + req.name
	}
	if req.item == healPotionID && !buy && b.count(healPotionID) == 0 {
		req.item = waters[slices.IndexFunc(waters, func(id int32) bool { return b.count(id) > 0 })]
		req.name = b.crew.book.itemName(req.item)
	}
	return b.fetch(req, buy, now)
}

// fetch 開始替主人準備東西；沒說要幾個時，有的分一半，要買的買十個。
func (b *companion) fetch(req request, buy bool, now time.Time) string {
	stock, count := b.count(req.item), req.count
	info := b.crew.book.items.Get(req.item)
	switch {
	case count > 0:
	case info == nil || info.Category != data.CategoryEtcItem:
		count = 1
	case buy && info.ItemType == "arrow":
		count = 200
	case buy:
		count = 10
	default:
		count = max((stock+1)/2, 1)
	}
	if buy && !b.crew.book.onSale(req.item) {
		return "商店沒有賣" + req.name
	}
	b.nextShop = time.Time{}
	want := errand{item: req.item, count: count, buy: buy && stock < count, by: now.Add(errandFor)}
	if kept := b.errand; want.buy {
		b.errand = want
		_, _, found := b.planShopping(shopFar, now)
		if b.errand = kept; !found {
			return "這附近買不到" + req.name + " 或是我錢不夠"
		}
	}
	b.dropPlans()
	b.errand = errand{item: req.item, count: count, buy: buy && stock < count, by: now.Add(errandFor)}
	switch {
	case b.errand.buy:
		b.errand.by = now.Add(errandFor + supplyFor)
		return fmt.Sprintf("好 我去買 %d 個%s", count, req.name)
	case count > stock && count < maxCount:
		return fmt.Sprintf("我只有 %d 個 都給你", stock)
	}
	return pick([]string{"好 我拿給你", "等我一下 我拿給你"})
}

// onSale 判斷有沒有商店在賣。
func (h *handbook) onSale(itemID int32) bool {
	return slices.ContainsFunc(h.merchants, func(m merchant) bool { return sells(m.shop, itemID) })
}

// deliver 把主人要的東西送過去：缺的先買，再走到他面前提出交易；ok 是 false 代表沒有要送的。
func (b *companion) deliver(now time.Time) (*packet.Writer, time.Duration, bool) {
	e := &b.errand
	if e.item == 0 || len(b.attackers(now)) > 0 { // 先打完再說
		return nil, 0, false
	}
	giveUp := func(line string) (*packet.Writer, time.Duration, bool) {
		b.errand = errand{}
		b.tell(0, line)
		return nil, 0, false
	}
	if now.After(e.by) || e.asks >= mostAsks && now.Sub(e.asked) > askEvery {
		return giveUp(pick([]string{"那下次再給你", "先算了 要的時候再叫我"}))
	}
	if e.buy {
		if b.count(e.item) < e.count {
			if pkt, wait, ok := b.shopping(now, shopFar); ok {
				return pkt, wait, true
			}
		}
		e.buy = false
	}
	if b.count(e.item) == 0 {
		return giveUp("錢不夠 買不到耶")
	}
	owner, visible := b.owner()
	if !visible {
		pkt, wait := b.search(now)
		return pkt, wait, true
	}
	front := owner.at.step(owner.heading)
	b.crew.askRoom(place{b.mapID, front}, b.charName, now)
	if b.at != front {
		if pkt, wait, ok := b.walk(front, 0); ok {
			return pkt, wait, true
		}
		if pkt, wait, ok := b.walk(owner.at, 1); ok {
			return pkt, wait, true
		}
		if now.Sub(e.warned) > askEvery {
			e.warned = now
			b.say(0, "你轉過來面對我 我才能給你")
		}
		return nil, thinkEvery, true
	}
	if h := b.at.headingTo(owner.at); h != b.heading {
		b.heading = h
		w := packet.NewWriterWithOpcode(packet.C_OPCODE_CHANGE_DIRECTION)
		w.WriteC(h)
		return w, thinkEvery, true
	}
	if now.Sub(e.asked) < askEvery {
		return nil, thinkEvery, true
	}
	e.asked = now
	e.asks++
	return packet.NewWriterWithOpcode(packet.C_OPCODE_ASK_XCHG), thinkEvery, true
}

// room 是請隊友讓出來的一格：交易要站在主人的正前方。
type room struct {
	place
	by    string
	until time.Time
}

func (c *crew) askRoom(at place, by string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.room = room{at, by, now.Add(5 * time.Second)}
}

// stepAside 站在別人要用的那一格時讓開；ok 是 false 代表不用讓。
func (b *companion) stepAside(now time.Time) (*packet.Writer, time.Duration, bool) {
	r, bd := room{}, b.crew.glimpse()
	if bd != nil {
		r = bd.room
	} else {
		b.crew.mu.Lock()
		r = b.crew.room
		b.crew.mu.Unlock()
	}
	if r.by == b.charName || now.After(r.until) || r.place != (place{b.mapID, b.at}) {
		return nil, 0, false
	}
	first := rand.IntN(8)
	for turn := range 8 {
		h := byte((first + turn) % 8)
		if pkt, wait, ok := b.walk(b.at.step(h).step(h), 0); ok {
			return pkt, wait, true
		}
	}
	return nil, 0, false
}

// handOver 把主人要的東西放進交易視窗；已經放過或沒有要給的時候是 nil。
func (b *companion) handOver() *packet.Writer {
	if pkt := b.payDues(); pkt != nil {
		return pkt
	}
	e := &b.errand
	if e.item == 0 || e.given || b.crew.member(b.partner) != nil {
		return nil
	}
	e.given = true
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_ADD_XCHG)
	if e.item == adenaID {
		w.WriteD(0)
		w.WriteD(min(e.count, b.count(adenaID)))
		return w
	}
	for _, it := range b.bag {
		if it.info != nil && it.kind() == e.item && !it.equipped {
			w.WriteD(it.id)
			w.WriteD(min(e.count, max(it.count, 1)))
			return w
		}
	}
	return nil
}

// closeTrade 在交易結束時收尾。
func (b *companion) closeTrade(done bool) {
	b.trading, b.partner, b.tradeUntil = false, "", time.Now().Add(statusBusy)
	if b.call.given {
		b.handed(done)
		b.hangUp()
		return
	}
	if b.incoming > 0 { // 別的血盟分給自己血盟的
		if done {
			b.levy += b.incoming
		}
		b.incoming = 0
		return
	}
	if !b.errand.given {
		return
	}
	b.errand = errand{}
	b.catching = true // 走回自己的位置，不要一直擋在他面前
	if done {
		b.say(time.Second, pick([]string{"給你了", "拿去用吧", "不夠再跟我說"}))
	} else {
		b.say(time.Second, "好吧 要的時候再叫我")
	}
}

// ---------- 撿東西 ----------

const firstGroundID = 700_000_000 // 這個編號以上是地上的道具

// tidy 撿地上的東西，一樣東西只有一個人去撿；ok 是 false 代表沒有要撿的。
func (b *companion) tidy(now time.Time) (*packet.Writer, time.Duration, bool) {
	if !now.Before(b.pickTill) {
		return nil, 0, false
	}
	best, bestGap := int32(0), int32(hearRange)
	for id, l := range b.litter {
		if gap := b.at.distance(l.at); gap < bestGap && now.After(b.skip[id]) && b.crew.mayPick(id, b.charName, now) {
			best, bestGap = id, gap
		}
	}
	if best == 0 {
		b.pickTill = time.Time{}
		return nil, 0, false
	}
	return b.pickUp(best, now)
}

// pickUp 走過去撿起地上的一樣東西。
func (b *companion) pickUp(id int32, now time.Time) (*packet.Writer, time.Duration, bool) {
	at := b.litter[id].at
	b.crew.keepFor(id, b.charName, now.Add(pickFor))
	if pkt, wait, ok := b.walk(at, pickNear); ok {
		return pkt, wait, true
	}
	b.skip[id] = now.Add(time.Minute) // 撿不起來的不要一直試
	if b.at.distance(at) > pickNear { // 走不過去
		return nil, 0, false
	}
	b.grabbed, b.grabbedAt = id, now
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_GET)
	w.WriteH(uint16(at.x))
	w.WriteH(uint16(at.y))
	w.WriteD(id)
	w.WriteD(0)
	return w, thinkEvery, true
}

// pickup 是某個機器人說好要去撿的東西。
type pickup struct {
	by    string
	until time.Time
}

// mayPick 判斷這樣東西是不是還沒有別人要撿。
func (c *crew) mayPick(id int32, name string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.pickups[id]
	return !ok || p.by == name || now.After(p.until)
}

package main

import (
	"cmp"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 材料放血盟倉庫：打怪掉的皮革、寶石、碎片都是做東西用的，一個人湊不齊，背在身上只是佔位子。
// 回到村裡就放進血盟倉庫，湊滿了再由一個人領出來，找工匠換成用得到的東西（companion_craft.go）。
// 不能交易的任務道具放不進去，也賣不掉、疊不起來，自己的職業用不到的就丟進垃圾桶。
// ============================================================

const (
	stashLeast = 8         // 身上的材料加起來有幾個才去放
	stashKinds = 10        // 一次最多放幾種，剩下的下次再放；伺服器每放一種就要存檔一次
	stashEvery = time.Hour // 隔多久去放一次
	stashAgain = 10 * time.Minute
	poolKinds  = 190 // 血盟倉庫最多放兩百種，快滿的時候只放裡面已經有的

	huntProofID = 49238 // 狩獵的證明，沒有任何用途
	proofMost   = 20    // 有幾個才丟
)

// lot 是一種道具與數量。
type lot struct{ item, count int32 }

// parcel 是這次要放進或領出血盟倉庫的東西。
type parcel struct {
	take  []lot    // 要領的；空的代表把身上的放進去
	had   int32    // 說要領之前，這些東西身上有幾個
	put   []lot    // 說要放的：背包裡的編號與數量
	gifts []string // 其中留給盟友的裝備與技能書
}

// pooled 判斷這一疊是不是要放進血盟倉庫：做東西用得到、可以給別人，自己平常又不會用到的材料，或是有盟友要的裝備。
func (b *companion) pooled(it bagItem) bool {
	return it.info != nil && b.crew.book.stuff[it.info.ItemID] && !it.gift && !b.reagent(it.info.ItemID) || b.bespoken(it)
}

// carrying 是身上一共有幾個 goods 裡的東西，穿著的不算。
func (b *companion) carrying(goods []lot) (total int32) {
	for _, it := range b.bag {
		if it.info != nil && !it.equipped && slices.ContainsFunc(goods, func(l lot) bool { return l.item == it.info.ItemID }) {
			total += max(it.count, 1)
		}
	}
	return total
}

// pile 是身上一共有幾個要放進血盟倉庫的東西。
func (b *companion) pile() (total int32) {
	for _, it := range b.bag {
		if b.pooled(it) {
			total += max(it.count, 1)
		}
	}
	return total
}

// stash 在村裡時把身上的材料，和盟友要的裝備放進血盟倉庫；ok 是 false 代表不用。
func (b *companion) stash(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.pact != nil || b.parcel != nil && len(b.parcel.take) > 0 {
		return nil, 0, false
	}
	if b.nextStash.IsZero() { // 剛上線時錯開，不要大家同時去放
		b.nextStash = now.Add(rand.N(stashEvery))
	}
	if b.parcel == nil {
		if now.Before(b.nextVault) || !b.squadding() || !b.mayBank() || b.levy > 0 || b.draw > 0 ||
			b.crew.war.raging.Load() || !b.crew.book.vaultNear(place{b.mapID, b.at}, townNear) {
			return nil, 0, false
		}
		if (now.Before(b.nextStash) || b.pile() < stashLeast) && !slices.ContainsFunc(b.bag, b.bespoken) { // 盟友要的不用等
			return nil, 0, false
		}
		b.parcel = &parcel{}
	}
	if pkt, wait, ok = b.visitVault(now); !ok {
		if b.parcel = nil; !now.Before(b.nextStash) { // 沒放成
			b.nextStash = now.Add(jitter(stashAgain))
		}
	}
	return pkt, wait, ok
}

// consign 向倉庫管理員說要放哪些或領哪些；倉庫裡放了 kinds 種，goods 是每種有幾個，ids 是物件編號。沒有可以辦的時候是 nil。
func (b *companion) consign(npc int32, kinds int, goods, ids map[int32]int32) *packet.Writer {
	p, kind := b.parcel, byte(vaultPut)
	var list []lot // 物件編號與數量
	if len(p.take) > 0 {
		kind, p.had = vaultTake, b.carrying(p.take)
		for _, l := range p.take {
			if n := min(l.count, goods[l.item]); n > 0 {
				list = append(list, lot{ids[l.item], n})
				goods[l.item] -= n
			}
		}
	} else {
		p.put, p.gifts = nil, nil
		order := func(x, y bagItem) int { // 先放盟友要的，再放最多的
			return cmp.Or(compareBool(b.bespoken(y), b.bespoken(x)), cmp.Compare(y.count, x.count))
		}
		for _, it := range slices.SortedFunc(slices.Values(b.bag), order) {
			if len(list) == stashKinds {
				break
			}
			if !b.pooled(it) || goods[it.info.ItemID] == 0 && kinds >= poolKinds {
				continue
			}
			if people := b.askers(it); people > 0 {
				if goods[it.info.ItemID] >= people { // 別人剛放了一樣的
					continue
				}
				p.gifts = append(p.gifts, it.info.Name)
			}
			if goods[it.info.ItemID] == 0 {
				kinds++
			}
			list = append(list, lot{it.id, max(it.count, 1)})
			goods[it.info.ItemID] += max(it.count, 1)
		}
		p.put = list
	}
	if len(list) == 0 {
		return nil
	}
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_BUY_SELL)
	w.WriteD(npc)
	w.WriteC(kind)
	w.WriteH(uint16(len(list)))
	for _, l := range list {
		w.WriteD(l.item)
		w.WriteD(l.count)
	}
	return w
}

// delivered 判斷說要放或領的東西是不是已經辦好了。
func (b *companion) delivered() bool {
	if p := b.parcel; len(p.take) > 0 {
		return b.carrying(p.take) > p.had
	}
	return slices.ContainsFunc(b.parcel.put, func(l lot) bool { return b.stack(l.item) < l.count })
}

// stow 記下放好了；還有剩的晚一點再來。
func (b *companion) stow(now time.Time) {
	if b.nextStash = now.Add(jitter(stashEvery)); b.pile() >= stashLeast {
		b.nextStash = now.Add(jitter(stashAgain))
	}
	p, stored := b.parcel, int32(0)
	for _, l := range p.put {
		stored += l.count - b.stack(l.item)
	}
	for _, name := range p.gifts {
		fmt.Printf("◆ %s「%s」把%s放進血盟倉庫留給盟友\n", now.Format(time.TimeOnly), b.charName, name)
	}
	b.crew.fund.tote(int64(stored)-int64(len(p.gifts)), 0)
	b.crew.fund.hand(int64(len(p.gifts)), 0)
}

// ---------- 大家都知道的庫存 ----------

// stock 記下血盟倉庫裡每種道具有幾個。
func (f *fund) stock(clan string, goods map[int32]int32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.goods == nil {
		f.goods = map[string]map[int32]int32{}
	}
	f.goods[clan] = goods
}

// shelf 是上次有人打開血盟倉庫時，裡面每種道具有幾個。
func (f *fund) shelf(clan string) map[int32]int32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.goods[clan])
}

// stocked 是上次有人打開血盟倉庫時，裡面有幾個這種道具。
func (f *fund) stocked(clan string, item int32) int32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.goods[clan][item]
}

// give 記下有錢的盟員存進去多少錢。
func (f *fund) give(gold int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Given += gold
}

// hand 記下留了幾件東西給盟友、領走了幾件。
func (f *fund) hand(left, claimed int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Left += left
	f.Claimed += claimed
}

// tote 記下放進去幾個材料、換了幾份東西。
func (f *fund) tote(stored, traded int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Stored += stored
	f.Traded += traded
}

// ---------- 任務道具 ----------

// relic 是一種不能交易的任務道具：哪些職業的任務用得到，一次要幾個。
type relic struct {
	classes string
	count   int32
}

// scriptClasses 是每個職業在伺服器資料裡的代號。
const scriptClasses = "PKEWDRI"

// quota 是這種任務道具自己要留幾個；不是任務道具時 ok 是 false。
func (b *companion) quota(info *data.ItemInfo) (n int32, ok bool) {
	r, ok := b.crew.book.relics[info.ItemID]
	if !ok {
		return 0, false
	}
	if r.classes == "" || slices.Contains([]byte(r.classes), scriptClasses[b.class]) {
		return r.count, true
	}
	return 0, true
}

// declutter 把用不到的任務道具丟進垃圾桶，一次一件；沒有要丟的時候是 nil。
func (b *companion) declutter(now time.Time) *packet.Writer {
	if !b.squadding() || now.Before(b.nextDiscard) {
		return nil
	}
	seen := map[int32]int32{}
	for _, it := range b.bag {
		if it.info == nil || it.gift || now.Before(b.kept[it.id]) {
			continue
		}
		if it.info.ItemID == huntProofID {
			if it.count < proofMost {
				continue
			}
		} else if keep, quest := b.quota(it.info); !quest {
			continue
		} else if seen[it.info.ItemID]++; seen[it.info.ItemID] <= keep {
			continue
		}
		b.nextDiscard, b.kept[it.id] = now.Add(time.Second), now.Add(retryEvery)
		w := packet.NewWriterWithOpcode(packet.C_OPCODE_DESTROY_ITEM)
		w.WriteD(it.id)
		w.WriteD(max(it.count, 1))
		return w
	}
	return nil
}

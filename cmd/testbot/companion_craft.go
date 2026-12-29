package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 找工匠換東西：血盟倉庫裡的材料湊滿了，就由一個人領出來，拿去找收這些材料的 NPC。
// 寶石換卡立普的袋子，打開有藥水和材料；做得出更好的裝備也去做。自己打到的任務道具，
// 夠換自己職業的裝備時也去換。自己用不到但盟友想要的也做，做好放進血盟倉庫給他領。
// 配方照伺服器的資料，哪個 NPC 收什麼則寫在 artisans。
// ============================================================

const (
	tradeLevel = 15               // 幾級以上才去；15 級的任務也是這時候才能換
	tradeFor   = 15 * time.Minute // 一趟最多花多久
	tradeLook  = time.Minute      // 隔多久看一次有沒有可以換的
	tradeRest  = time.Hour        // 換過以後，隔多久再輪到自己
	tradeRetry = 20 * time.Minute // 去不了時隔多久再試
	tradeBan   = 12 * time.Hour   // 他不肯換的，隔多久再問

	tradeKeep = 1500 // 付了工錢還要留多少錢買水
	lotLeast  = 3    // 從倉庫領一種要付三十元，至少領幾個才划算
	boxNear   = 5    // 工匠就在這個村莊時，湊到幾份袋子就去換
	boxFar    = 30   // 要特地跑一趟時
	boxWeight = 20_000
	boxEvery  = time.Second
	bagRoom   = 160 // 背包快滿時先不要打開

	whyTrade = "去找工匠"
)

// artisans 是肯收材料的 NPC 和對話裡的選項，先考慮的在前面。
var artisans = []struct {
	npc     int32
	name    string
	actions []string
}{
	{70554, "傑羅", []string{"request cloak of red"}},                                                                                               // 肯特：王族 15 級的紅色斗篷
	{70798, "瑞奇", []string{"request hood of knight"}},                                                                                             // 銀騎士村：騎士 15 級的騎士頭巾
	{70826, "歐斯", []string{"request dex helmet of elven", "request con helmet of elven"}},                                                         // 燃柳村：妖精 15 級的頭盔
	{70642, "海克特", []string{"request iron plate mail", "request iron shield", "request iron gloves", "request iron visor", "request iron boots"}}, // 奇岩：鋼鐵防具
	{70762, "卡立普", []string{ // 威頓：寶石換袋子
		"request karif bag8", "request karif bag7", "request karif bag6", "request karif bag5",
		"request karif bag4", "request karif bag3", "request karif bag2", "request karif bag1",
	}},
}

// trade 是工匠肯換的一種東西。
type trade struct {
	action  string // 對話裡的選項
	classes string // 哪些職業才能換，空的代表都可以
	needs   []lot  // 要交的材料與金幣
	makes   int32  // 換到的道具
}

// artisan 是一個工匠和他肯換的東西。
type artisan struct {
	npc    int32
	name   string
	trades []*trade
}

// swap 是要換的一種東西和份數。
type swap struct {
	*trade
	sets int32
}

// bargain 是正在辦的一趟。
type bargain struct {
	plea
	artisan
	orders []swap
	fetch  []lot // 還沒從血盟倉庫領的材料
	had    int32 // 開口之前身上有幾個材料
	since  time.Time
	made   int64 // 換到幾份
}

// dealer 是一個機器人找工匠換東西的狀態。
type dealer struct {
	pact      *bargain             // 正在辦的這一趟，沒有時是 nil
	balked    map[string]time.Time // 他不肯換的選項，這個時間之前不再問
	nextTrade time.Time
	nextBox   time.Time
	opened    lot // 上次打開的是哪一疊、那時有幾個
}

// ---------- 伺服器的配方 ----------

// isArtisan 判斷是不是肯收材料的 NPC。
func isArtisan(npc int32) bool {
	for _, a := range artisans {
		if a.npc == npc {
			return true
		}
	}
	return false
}

// learnTrades 從伺服器的配方找出哪些道具是材料、每種任務道具是哪個職業用的，以及工匠肯換什麼。
func (h *handbook) learnTrades() error {
	h.stuff, h.relics, h.boxes = map[int32]bool{}, map[int32]relic{}, map[int32]bool{}
	for _, a := range artisans {
		h.artisans = append(h.artisans, artisan{a.npc, a.name, make([]*trade, len(a.actions))})
	}
	for _, path := range []string{"data/yaml/npc_scripts.yaml", "data/yaml/npc_quest_scripts.yaml"} {
		var file data.NpcScriptFile
		if err := loadYAML(path, &file); err != nil {
			return err
		}
		h.learnScripts(slices.Concat(file.Scripts, file.Talks), "", "")
	}
	var making struct {
		Recipes []data.CraftRecipe `yaml:"recipes"`
	}
	if err := loadYAML("data/yaml/item_making_list.yaml", &making); err != nil {
		return err
	}
	for _, r := range making.Recipes {
		for _, m := range r.Materials {
			h.addMaterial(m.ItemID, m.Amount, "")
		}
	}
	for i := range h.artisans { // 伺服器的資料裡沒有的就不去換
		a := &h.artisans[i]
		a.trades = slices.DeleteFunc(a.trades, func(t *trade) bool { return t == nil })
		for _, t := range a.trades {
			box := h.items.Get(t.makes)
			if box.ItemType == "treasure_box" {
				h.boxes[t.makes] = true
				h.boxes[h.named(box.Name, uint16(box.InvGfx), byte(box.Bless)).ItemID] = true // 有名稱與圖示都一樣的任務道具，會認成那一種
			} else if box.Category != data.CategoryEtcItem && box.Tradeable && t.classes == "" {
				h.crafts = append(h.crafts, t.makes)
			}
		}
	}
	return nil
}

// learnScripts 走過腳本裡每一個收東西的地方；動作名稱與職業寫在外層的，裡面的也適用。
func (h *handbook) learnScripts(scripts []data.NpcScript, name, class string) {
	for i := range scripts {
		s := &scripts[i]
		name, class := cmp.Or(s.Name, name), cmp.Or(s.Class, classesIn(s.When), class)
		for _, it := range s.Take {
			h.addMaterial(it.ItemID, it.Amount, class)
		}
		if m := s.Make; m != nil {
			needs := make([]lot, 0, len(m.Materials))
			for _, it := range m.Materials {
				h.addMaterial(it.ItemID, it.Amount, class)
				needs = append(needs, lot{it.ItemID, it.Amount})
			}
			for i, a := range artisans {
				if j := slices.Index(a.actions, name); j >= 0 && len(m.Items) > 0 && len(needs) > 0 {
					h.artisans[i].trades[j] = &trade{name, class, needs, m.Items[0].ItemID}
				}
			}
			h.learnScripts(m.Succeed, name, class)
		}
		h.learnScripts(s.First, name, class)
		h.learnScripts(s.Do, name, class)
	}
}

// classesIn 是條件裡寫的職業的代號；沒有寫，或寫的是「不是這個職業」時是空的。
func classesIn(when string) (letters string) {
	if strings.Contains(when, "!") {
		return ""
	}
	for i, class := range []string{"royal", "knight", "elf", "wizard", "darkelf", "dragonknight", "illusionist"} {
		if slices.Contains(strings.FieldsFunc(when, func(r rune) bool { return !unicode.IsLower(r) }), class) {
			letters += scriptClasses[i : i+1]
		}
	}
	return letters
}

// addMaterial 記下有人收這種道具：可以交易又疊得起來的是材料，不能交易又疊不起來的是任務道具。
func (h *handbook) addMaterial(id, count int32, class string) {
	info := h.items.Get(id)
	if info == nil || info.Category != data.CategoryEtcItem || !slices.Contains([]string{"material", "gem", "questitem", "other"}, info.ItemType) {
		return
	}
	switch {
	case info.Tradeable && info.Stackable && id != adenaID:
		h.stuff[id] = true
	case !info.Tradeable && !info.Stackable && info.ItemType == "questitem":
		r, known := h.relics[id]
		switch {
		case !known:
			r.classes = class
		case class == "": // 哪個職業都可能要
			r.classes = ""
		case r.classes != "" && !strings.Contains(r.classes, class):
			r.classes += class
		}
		h.relics[id] = relic{r.classes, max(r.count, count, 1)}
	}
}

// ---------- 換什麼 ----------

// spare 是身上可以交出去的有幾個：穿著的、強化過的、主人給的不算。
func (b *companion) spare(itemID int32) (total int32) {
	for _, it := range b.bag {
		if it.info != nil && it.info.ItemID == itemID && !it.equipped && !it.gift && it.enchant == 0 {
			total += max(it.count, 1)
		}
	}
	return total
}

// sets 是身上的加上倉庫裡的 goods，扣掉別樣要用的 spent，一共湊得出幾份；錢要留一些買水。
func (b *companion) sets(t *trade, goods, spent map[int32]int32) int32 {
	most := int32(math.MaxInt32)
	for _, l := range t.needs {
		have := b.spare(l.item)
		if l.item == adenaID {
			have -= tradeKeep
		}
		most = min(most, (have+goods[l.item]-spent[l.item])/l.count)
	}
	return max(most, 0)
}

// propose 算出找這個工匠可以換到哪些用得到的東西；不值得跑一趟時是 nil。
func (b *companion) propose(a artisan, goods map[int32]int32, now time.Time) *bargain {
	near := slices.ContainsFunc(b.crew.book.helpers[a.npc], func(s stand) bool { return s.within(b.mapID, b.at, 2*townNear) })
	if !near && b.teamed() { // 不要為了換東西離開隊伍
		return nil
	}
	d, spent := &bargain{artisan: a, since: now}, map[int32]int32{}
	room, boxes, gear := b.countIn(loadNoRegen-1-int(b.load), boxWeight), int32(0), false
	for _, t := range a.trades {
		if t.classes != "" && !strings.Contains(t.classes, scriptClasses[b.class:b.class+1]) || now.Before(b.balked[t.action]) {
			continue
		}
		n, product := b.sets(t, goods, spent), b.crew.book.items.Get(t.makes)
		if b.crew.book.boxes[t.makes] {
			if n = min(n, room-boxes); n < lotLeast {
				continue
			}
			boxes += n
		} else if n = min(n, 1); n == 0 || b.owns(product) || b.sheds(bagItem{info: product}) && !b.treats(t, product, spent) {
			continue
		} else {
			gear = true
		}
		d.orders = append(d.orders, swap{t, n})
		for _, l := range t.needs {
			if lack := l.count*n - max(b.spare(l.item)-spent[l.item], 0); lack > 0 {
				d.fetch = append(d.fetch, lot{l.item, lack})
			}
			spent[l.item] += l.count * n
		}
	}
	if least := int32(boxNear); !gear && (boxes < least || !near && boxes < boxFar) {
		return nil
	}
	return d
}

// seekTrade 決定要不要去找工匠；一個血盟一次只有一個人去，才不會搶同一批材料。
func (b *companion) seekTrade(now time.Time) *bargain {
	if now.Before(b.nextTrade) || b.level < tradeLevel || b.crew.book == nil || !b.squadding() || b.parcel != nil || b.levy > 0 || b.draw > 0 || b.crew.war.raging.Load() {
		return nil
	}
	b.nextTrade = now.Add(jitter(tradeLook))
	var goods map[int32]int32
	if b.mayBank() && !now.Before(b.nextVault) && b.crew.book.vaultNear(place{b.mapID, b.at}, townNear) {
		goods = b.crew.fund.shelf(b.clan)
	}
	for _, a := range b.crew.book.artisans {
		d := b.propose(a, goods, now)
		if d == nil || !b.plot([]int32{a.npc}, whyTrade, now) { // 去不了的話，材料先不要領
			continue
		}
		if b.trip = (journey{}); b.crew.fund.hire(b.clan, b.charName, now) {
			return d
		}
	}
	return nil
}

// treats 判斷要不要請工匠把自己用不到的 product 做給盟友：有人想要，付了工錢以後自己還很有錢。
func (b *companion) treats(t *trade, product *data.ItemInfo, spent map[int32]int32) bool {
	gold := b.count(adenaID) - spent[adenaID]
	for _, l := range t.needs {
		if l.item == adenaID {
			gold -= l.count
		}
	}
	return gold >= richKeep && b.bespoken(bagItem{info: product})
}

// ---------- 去換 ----------

// barter 領材料、走去找工匠、一樣一樣換；ok 是 false 代表沒有要換的，或換好了。
func (b *companion) barter(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.pact == nil {
		if b.pact = b.seekTrade(now); b.pact == nil {
			return nil, 0, false
		}
	}
	d := b.pact
	if now.Sub(d.since) > tradeFor {
		b.adjourn(tradeRetry, now)
		return nil, 0, false
	}
	if len(d.fetch) > 0 {
		if b.parcel == nil {
			b.parcel = &parcel{take: d.fetch}
		}
		if pkt, wait, ok = b.visitVault(now); ok {
			return pkt, wait, true
		}
		d.fetch, b.parcel = nil, nil // 領到了；沒領到的，照身上有的換
	}
	for len(d.orders) > 0 {
		o := &d.orders[0]
		stuff, asked := b.spare(o.needs[0].item), !d.at.IsZero()
		if asked && stuff < d.had {
			d.made += int64((d.had - stuff) / o.needs[0].count)
			d.orders, d.plea = d.orders[1:], plea{}
			continue
		}
		if !asked {
			if o.sets = min(o.sets, b.sets(o.trade, nil, nil)); o.sets == 0 {
				d.orders = d.orders[1:]
				continue
			}
			d.had = stuff
		}
		if pkt, wait, ok = b.petition(&d.plea, []int32{d.npc}, o.action, whyTrade, tradeRetry, now); ok {
			return pkt, wait, true
		}
		if !asked { // 去不了
			break
		}
		if b.balked == nil {
			b.balked = map[string]time.Time{}
		}
		b.balked[o.action] = now.Add(tradeBan)
		d.orders, d.plea = d.orders[1:], plea{}
	}
	if d.made > 0 {
		fmt.Printf("⚒ %s 找%s換了 %d 份\n", b.charName, d.name, d.made)
		b.crew.fund.tote(0, d.made)
		b.adjourn(tradeRest, now)
	} else {
		b.adjourn(tradeRetry, now)
	}
	return nil, 0, false
}

// adjourn 結束這一趟，rest 之後再看有沒有要換的。
func (b *companion) adjourn(rest time.Duration, now time.Time) {
	b.callOff()
	b.nextTrade = now.Add(jitter(rest))
	b.dropTrip(whyTrade)
}

// callOff 放下正在辦的材料，換別人去；已經領出來的留在身上，下次再放回去。
func (b *companion) callOff() {
	if b.parcel != nil {
		b.crew.fund.release(b.clan, b.charName)
		b.parcel, b.openedAt, b.ordered = nil, time.Time{}, false
	}
	if b.pact != nil {
		b.crew.fund.discharge(b.clan, b.charName)
		b.pact = nil
	}
}

// onHowMany 回答工匠要換幾份。
func (b *companion) onHowMany(r *packet.Reader) {
	npc := r.ReadD()
	_, _, _ = r.ReadD(), r.ReadD(), r.ReadD()
	most := r.ReadD()
	_ = r.ReadH()
	action := r.ReadS() + " " + r.ReadS()
	if b.pact == nil || len(b.pact.orders) == 0 || b.pact.orders[0].action != action {
		return
	}
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_HYPERTEXT_INPUT_RESULT)
	w.WriteD(npc)
	w.WriteD(min(most, b.pact.orders[0].sets))
	w.WriteC(0)
	w.WriteS(action)
	b.later(jitter(time.Second), w)
}

// unbox 打開工匠給的袋子；快要重到不能自己回血，或背包快滿時先留著。
func (b *companion) unbox(now time.Time) *packet.Writer {
	if now.Before(b.nextBox) || b.load >= loadNoRegen-loadSlack || len(b.bag) >= bagRoom {
		return nil
	}
	i := slices.IndexFunc(b.bag, func(it bagItem) bool { return it.info != nil && b.crew.book.boxes[it.info.ItemID] })
	if i < 0 {
		return nil
	}
	box := lot{b.bag[i].id, b.bag[i].count}
	if box == b.opened { // 上次沒打開：裡面的東西可能太重，過一陣子再試
		b.nextBox, b.opened = now.Add(retryEvery), lot{}
		return nil
	}
	b.nextBox, b.opened = now.Add(boxEvery), box
	return useItem(box.item)
}

// ---------- 一個血盟一次一個人去 ----------

// hire 讓 name 代表血盟去找工匠；別人正在辦時是 false。
func (f *fund) hire(clan, name string, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if a := f.agents[clan]; a.by != name && now.Before(a.until) {
		return false
	}
	if f.agents == nil {
		f.agents = map[string]visit{}
	}
	f.agents[clan] = visit{name, now.Add(tradeFor)}
	return true
}

func (f *fund) discharge(clan, name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.agents[clan].by == name {
		delete(f.agents, clan)
	}
}

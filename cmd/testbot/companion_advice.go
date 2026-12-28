package main

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ============================================================
// 陪玩機器人當嚮導：推薦練功與賺錢的地方、帶路去倉庫與商店、
// 分享用不到的裝備、替人解毒，以及說明自己為什麼這樣做。
// ============================================================

// ---------- 記得主人的事 ----------

// profile 是知道的主人的事。
type profile struct {
	level      byte // 他說過自己幾級，0 代表不知道
	class      int
	classKnown bool
}

// classOf 由外型看出玩家的職業；變身中看不出來。
func classOf(gfx uint16) (class int, ok bool) {
	for class := range classNames {
		if d := charcalc.CreateData(class); d != nil && (int(gfx) == d.MaleGFX || int(gfx) == d.FemaleGFX) {
			return class, true
		}
	}
	return 0, false
}

// recognize 由外型記下主人的職業。
func (c *crew) recognize(gfx uint16) {
	class, ok := classOf(gfx)
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.owner.class, c.owner.classKnown = class, true
}

func (c *crew) about() profile {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.owner
}

func (c *crew) learnLevel(level byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.owner.level = level
}

// selfLevel 認出「我現在 15 級了」。
func selfLevel(text string) (level byte, ok bool) {
	_, after, found := strings.Cut(plain(text), "我")
	if !found {
		return 0, false
	}
	said, _, found := strings.Cut(after, "級")
	said = strings.NewReplacer("現在", "", "目前", "", "才", "", "已經", "", "剛", "", "升", "", "練", "", "到", "", "是", "", "大概", "", "只有", "", "也", "", "差不多", "").Replace(said)
	if !found || said == "" || strings.ContainsFunc(said, func(r rune) bool { return numerals[r] == 0 && r != '十' && (r < '0' || r > '9') }) {
		return 0, false
	}
	n := number(said)
	return byte(min(n, 99)), n > 0
}

// ---------- 推薦練功的地方 ----------

// taste 是挑怪物時看重什麼，數字越大越想打。
type taste func(*data.NpcTemplate) float64

// profit 是打倒一隻平均賺多少錢。
func (b *companion) profit(t *data.NpcTemplate) float64 {
	if t == nil {
		return 1
	}
	return b.crew.book.loot[t.NpcID]
}

// suits 是這一區適不適合主人的等級；不知道他幾級時一律是 1。
func (b *companion) suits(s spot) float64 {
	level := float64(b.crew.about().level)
	if level == 0 {
		return 1
	}
	total, count := 0.0, 0.0
	for _, h := range s.herds {
		total += h.count * float64(h.foe.Level)
		count += h.count
	}
	switch average := total / count; {
	case average > level+2: // 對他來說太危險
		return math.Exp(-(average - level - 2) / 3)
	case average < level*0.4: // 對他來說經驗太少
		return 0.4
	}
	return 1
}

// outing 挑一個適合和主人一起去的地方。
func (b *companion) outing(goal taste, now time.Time) (journey, *data.NpcTemplate, bool) {
	trip, ok := b.scout(farthest, goal, b.suits, now)
	if !ok {
		return journey{}, nil, false
	}
	return trip, b.favorite(b.crew.book.spots[trip.spot], goal), true
}

// aboutTraining 回答去哪裡練功、怎麼賺錢。
func (b *companion) aboutTraining(q question, now time.Time) string {
	rich := q.has("賺錢", "打錢", "好賺", "錢比較", "錢多", "賺比較", "怎麼賺", "哪裡賺")
	train := q.has("哪裡練", "去哪練", "好練", "練功", "練等", "適合我", "適合打", "適合練", "打什麼好", "推薦", "該打什麼", "要打什麼", "可以打什麼", "升級比較快", "升級快", "快速升級", "怎麼升級", "去哪打", "哪裡打怪")
	wanting := asking(string(q)) || q.has("推薦", "介紹", "想", "要")
	if !rich && !train || !wanting || q.has("多久", "還要", "你要") {
		return ""
	}
	if rich {
		return b.counsel(b.profit, func(t *data.NpcTemplate) string {
			return fmt.Sprintf("%d 級 一隻平均賺 %d", t.Level, int(b.profit(t)))
		}, now)
	}
	if _, _, named := longest(string(q), b.crew.book.foeNames); named {
		return "" // 在問某一種怪物
	}
	if _, _, named := b.crew.book.placeNamed(string(q)); named {
		return "" // 在問某個地方
	}
	return b.counsel(b.reward, expOf, now)
}

func expOf(t *data.NpcTemplate) string { return fmt.Sprintf("%d 級 一隻經驗 %d", t.Level, t.Exp) }

func (b *companion) counsel(goal taste, gain func(*data.NpcTemplate) string, now time.Time) string {
	trip, t, ok := b.outing(goal, now)
	if !ok {
		return b.advise(now)
	}
	b.discuss(aFoe, plain(t.Name), now)
	line := fmt.Sprintf("去%s打%s不錯 %s", b.crew.book.placeName(trip.place), t.Name, gain(t))
	return b.suggestive(line, "要我帶路嗎", request{order: orderHunt, name: t.Name, foes: map[int32]bool{t.NpcID: true}, who: leading}, now)
}

// obeyTrain 帶主人去適合的地方練功或賺錢。
func (b *companion) obeyTrain(goal taste, personal bool, now time.Time) string {
	mine, _ := b.elect("帶路", personal, now, byLevel)
	b.dropPlans()
	b.crew.dismiss(false)
	b.mode, b.willing, b.peaceTill, b.clearTill = modeFollow, false, time.Time{}, now.Add(wantsFor)
	if !mine {
		return ""
	}
	if b.crew.book == nil {
		return "我不知道哪裡好練 你帶路吧"
	}
	trip, t, ok := b.outing(goal, now)
	switch {
	case !ok:
		return "我不知道哪裡適合我們 先在這附近打"
	case len(trip.legs) == 0 && b.at.distance(trip.at) <= company/2:
		return "這附近就可以打" + t.Name + " 開始吧"
	}
	return b.guide(trip.place, t.Name, now)
}

// ---------- 設施 ----------

// facility 是主人會問「在哪裡」的一種設施。
type facility struct {
	name  string
	words []string
}

const (
	warehouse   = "倉庫"
	teleporters = "傳送師"
	inns        = "旅館"
	smithy      = "武器店"
	armory      = "防具店"
	grocery     = "雜貨店"
	villages    = "村莊"
)

var facilities = []facility{
	{warehouse, []string{"倉庫", "倉管", "存東西", "寄東西", "寄放"}},
	{teleporters, []string{"傳送師", "傳送員", "傳送的人"}},
	{inns, []string{"旅館", "客棧", "旅社"}},
	{smithy, []string{"武器店", "賣武器", "買武器", "換武器", "武器商"}},
	{armory, []string{"防具店", "盔甲店", "賣防具", "買防具", "賣盔甲", "買盔甲", "防具商", "換防具", "換盔甲", "換裝備", "買裝備"}},
	{grocery, []string{"雜貨", "道具店", "藥水店", "補給"}},
	{villages, []string{"最近的村", "附近的村", "哪裡有村", "村莊在哪", "村子在哪", "村莊怎麼"}},
}

// innKeepers 是出租房間的旅館老闆。
var innKeepers = []int32{70012, 70019, 70031, 70065, 70070, 70075, 70084, 70054, 70096}

// register 記下這個 NPC 提供哪些設施。
func (h *handbook) register(npc *data.NpcTemplate, shop *data.Shop, at place) {
	const several = 3 // 賣幾種以上才算這一種店
	add := func(kind string) { h.services[kind] = append(h.services[kind], at) }
	if npc.Impl == "L1Dwarf" {
		add(warehouse)
	}
	if slices.Contains(innKeepers, npc.NpcID) {
		add(inns)
	}
	if shop == nil {
		return
	}
	kinds := map[data.ItemCategory]int{}
	for _, item := range shop.SellingItems {
		if info := h.items.Get(item.ItemID); info != nil {
			kinds[info.Category]++
		}
	}
	if kinds[data.CategoryWeapon] >= several {
		add(smithy)
	}
	if kinds[data.CategoryArmor] >= several {
		add(armory)
	}
	if sells(shop, healPotionID) {
		add(grocery)
	}
}

// facilityIn 找出文字裡提到的設施。
func facilityIn(s string) (string, bool) {
	for _, f := range facilities {
		if hasAny(s, f.words...) {
			return f.name, true
		}
	}
	return "", false
}

// closest 是離自己最近的一處設施。
func (b *companion) closest(kind string, now time.Time) (at place, cost float64, ok bool) {
	reached := b.survey(farthest, now)
	cost = math.Inf(1)
	for _, p := range b.crew.book.services[kind] {
		if i, c := nearest(reached, p); i >= 0 && openMap(p.mapID) && c < cost {
			at, cost, ok = p, c, true
		}
	}
	return at, cost, ok
}

// aboutFacility 回答倉庫、商店之類的在哪裡。
func (b *companion) aboutFacility(q question, now time.Time) string {
	kind, ok := facilityIn(string(q))
	if !ok || !asking(string(q)) && !q.has("我要", "我想", "想要", "需要") {
		return ""
	}
	at, cost, ok := b.closest(kind, now)
	if !ok {
		return "我不知道哪裡有" + kind
	}
	line := fmt.Sprintf("最近的%s在%s %d,%d", kind, b.crew.book.placeName(at), at.at.x, at.at.y)
	if kind == villages {
		line = fmt.Sprintf("最近的村莊是%s 在 %d,%d", b.crew.book.placeName(at), at.at.x, at.at.y)
	}
	if goods := b.bestBuy(kind, at); goods != "" {
		line += " " + goods
	}
	if cost <= 8 {
		return line + " 就在旁邊"
	}
	return b.suggestive(line, "要我帶路嗎", request{order: orderGo, name: kind, place: at, who: leading}, now)
}

// bestBuy 推薦這家店裡最適合主人職業的一件裝備；不知道職業或沒有適合的時候是空字串。
func (b *companion) bestBuy(kind string, at place) string {
	who := b.crew.about()
	if kind != smithy && kind != armory || !who.classKnown {
		return ""
	}
	want := data.CategoryWeapon
	if kind == armory {
		want = data.CategoryArmor
	}
	best, bestScore, price := "", 0, int32(0)
	for _, m := range b.crew.book.merchants {
		if m.place != at {
			continue
		}
		for _, item := range m.shop.SellingItems {
			info := b.crew.book.items.Get(item.ItemID)
			if info == nil || info.Category != want || !fits(info, who.class) || who.level > 0 && info.MinLevel > int(who.level) {
				continue
			}
			if s := score(info, 0); s > bestScore {
				best, bestScore, price = info.Name, s, item.SellingPrice
			}
		}
	}
	if best == "" {
		return ""
	}
	return fmt.Sprintf("%s可以買%s %d 元", classNames[who.class], best, price)
}

// toFacility 認出「帶我去倉庫」。
func (b *companion) toFacility(text string, now time.Time) (request, bool) {
	s := plain(text)
	kind, ok := facilityIn(s)
	if !ok || b.crew.book == nil || !hasAny(s, "帶我", "帶路", "我們去", "一起去") {
		return request{}, false
	}
	at, _, ok := b.closest(kind, now)
	return request{order: orderGo, name: kind, place: at, who: leading}, ok
}

// ---------- 用不到的裝備 ----------

// fits 判斷這個職業能不能用這件裝備。
func fits(info *data.ItemInfo, class int) bool {
	allowed := classesOf(info)
	return allowed[class] || !slices.Contains(allowed[:], true)
}

// spares 是背包裡自己用不到的裝備。
func (b *companion) spares() []int32 {
	var ids []int32
	for _, it := range b.bag {
		if !it.equipped && !it.gift && !b.banned(it) && it.info != nil && it.info.Category != data.CategoryEtcItem && b.gain(it.info, it.enchant) <= 0 {
			ids = append(ids, it.info.ItemID)
		}
	}
	return ids
}

// gearWords 是裝備種類的說法，由上往下比對。
var gearWords = []struct {
	words []string
	match func(*data.ItemInfo) bool
}{
	{[]string{"匕首", "短刀"}, func(i *data.ItemInfo) bool { return i.Type == "dagger" }},
	{[]string{"弓"}, func(i *data.ItemInfo) bool { return i.Type == "bow" || i.Type == "singlebow" }},
	{[]string{"魔杖", "法杖"}, func(i *data.ItemInfo) bool { return i.Type == "staff" }},
	{[]string{"劍"}, func(i *data.ItemInfo) bool { return strings.Contains(i.Type, "sword") }},
	{[]string{"武器"}, func(i *data.ItemInfo) bool { return i.Category == data.CategoryWeapon }},
	{[]string{"頭盔", "帽子"}, func(i *data.ItemInfo) bool { return slotOf(i) == world.SlotHelm }},
	{[]string{"盾"}, func(i *data.ItemInfo) bool { return slotOf(i) == world.SlotShield }},
	{[]string{"手套"}, func(i *data.ItemInfo) bool { return slotOf(i) == world.SlotGlove }},
	{[]string{"靴", "鞋"}, func(i *data.ItemInfo) bool { return slotOf(i) == world.SlotBoots }},
	{[]string{"斗篷", "披風"}, func(i *data.ItemInfo) bool { return slotOf(i) == world.SlotCloak }},
	{[]string{"盔甲", "防具", "衣服"}, func(i *data.ItemInfo) bool { return i.Category == data.CategoryArmor }},
	{[]string{"裝備", "東西", "能用的", "可以用的", "用不到"}, func(*data.ItemInfo) bool { return true }},
}

// aboutSpares 回答有沒有多的裝備；主人的職業用不到的不提。
func (b *companion) aboutSpares(q question, now time.Time) string {
	if !q.has("給我", "借我", "分我", "有多的", "多餘", "沒有多", "用不到", "我能用", "我可以用", "我能穿", "我可以穿", "不要的裝備") {
		return ""
	}
	i := slices.IndexFunc(gearWords, func(g struct {
		words []string
		match func(*data.ItemInfo) bool
	}) bool {
		return q.has(g.words...)
	})
	if i < 0 {
		return ""
	}
	who, posts := b.crew.about(), b.crew.roll()
	best, holder := (*data.ItemInfo)(nil), ""
	for _, name := range slices.Sorted(maps.Keys(posts)) {
		for _, id := range posts[name].spares {
			info := b.crew.book.items.Get(id)
			if info == nil || !gearWords[i].match(info) || who.classKnown && !fits(info, who.class) {
				continue
			}
			if best == nil || score(info, 0) > score(best, 0) {
				best, holder = info, name
			}
		}
	}
	if best == nil {
		return "我們身上沒有多的" + gearWords[i].words[0] + " 打到再留給你"
	}
	if holder == b.charName {
		holder = "我"
	}
	return b.suggestive(holder+"有多的"+best.Name, "要給你嗎", request{order: orderGive, item: best.ItemID, name: best.Name}, now)
}

// share 打到自己用不到、主人可能用得到的裝備時，問他要不要；沒有問的時候是 false。
func (b *companion) share(it bagItem, now time.Time) bool {
	const worthwhile = 300 // 商店收購價低於這個的不用問
	who := b.crew.about()
	if _, visible := b.owner(); !visible || !who.classKnown || it.info.Category == data.CategoryEtcItem || !fits(it.info, who.class) ||
		b.crew.book.price[it.info.ItemID] < worthwhile || b.gain(it.info, it.enchant) > 0 || !b.crew.claimFor("share", 1, now, 2*time.Minute) {
		return false
	}
	req := request{order: orderGive, item: it.info.ItemID, count: 1, name: it.info.Name}
	b.say(time.Second, b.offer("打到"+it.info.Name+" 我用不到 你要嗎", req, false, now))
	return true
}

// belongings 說出身上值錢的東西。
func (b *companion) belongings() string {
	items := slices.Clone(b.bag)
	items = slices.DeleteFunc(items, func(it bagItem) bool {
		return it.info == nil || it.equipped || it.info.ItemID == adenaID || b.crew.book.price[it.info.ItemID] < 100
	})
	slices.SortStableFunc(items, func(p, q bagItem) int {
		return cmp.Compare(b.crew.book.price[q.info.ItemID], b.crew.book.price[p.info.ItemID])
	})
	line := fmt.Sprintf("水 %d 瓶 錢 %d", b.potions(), b.count(adenaID))
	for _, it := range items[:min(len(items), 4)] {
		line += "、" + it.info.Name
	}
	return line
}

// ---------- 解毒 ----------

const curePotionID = 40017 // 翡翠藥水

// cureSpells 是解毒術與聖潔之光。
var cureSpells = []int32{9, 37}

// bestCure 是放得出來的解毒魔法，沒有時是 nil。
func (b *companion) bestCure() *data.SkillInfo {
	if b.crew.book == nil {
		return nil
	}
	for _, id := range cureSpells {
		if s := b.crew.book.skills.Get(id); b.knows(s) && int32(s.MpConsume) <= b.mp {
			return s
		}
	}
	return nil
}

// poison 記下誰中毒、誰的毒解了。
func (b *companion) poison(id int32, on bool) {
	if id == b.id {
		b.poisoned = on
		return
	}
	if a, ok := b.actors[id]; ok {
		a.poisoned = on
		b.actors[id] = a
	}
}

// cure 替自己、主人或隊友解毒；沒有人中毒或辦不到時是 nil。
func (b *companion) cure(now time.Time) *packet.Writer {
	const again = 5 * time.Second
	if now.Before(b.nextCure) || !b.poisoned && (b.bestCure() == nil || !now.After(b.nextSpell)) { // 藥水只能自己喝
		return nil
	}
	target, at := int32(0), b.at
	if b.poisoned {
		target = b.id
	} else {
		for id, a := range b.actors {
			if a.player && a.poisoned && b.at.distance(a.at) <= spellRange && (target == 0 || a.name == b.crew.cfg.owner) &&
				(a.name == b.crew.cfg.owner || b.crew.member(a.name) != nil) {
				target, at = id, a.at
			}
		}
	}
	if target == 0 {
		return nil
	}
	if s := b.bestCure(); s != nil && now.After(b.nextSpell) {
		b.nextCure, b.nextSpell, b.cureTill = now.Add(again), now.Add(spellPause), time.Time{}
		return castSpell(s.SkillID, target, at)
	}
	if potion := b.find(curePotionID); potion != 0 && target == b.id {
		b.nextCure = now.Add(again)
		return useItem(potion)
	}
	return nil
}

func (b *companion) obeyCure(personal bool, now time.Time) string {
	const potion, spell = 1, 1000 // 會魔法的優先，藥水要跑一趟交易
	mine, able := b.elect("解毒", personal, now, func(p post) float64 {
		switch {
		case p.cures:
			return spell
		case p.stock[curePotionID] > 0:
			return potion
		}
		return 0
	})
	req := request{item: curePotionID, count: 1, name: "翡翠藥水"}
	switch {
	case !mine:
		return ""
	case able && b.bestCure() != nil:
		b.cureTill, b.nextCure = now.Add(8*time.Second), time.Time{}
		b.owned(func(a *actor) { a.poisoned = true })
		return pick([]string{"來 幫你解毒", "等我一下 馬上解"})
	case able:
		req.order = orderGive
		return "我有翡翠藥水 " + b.obey(req, true, now)
	}
	req.order = orderBuy
	return b.offer("我們沒有人會解毒 要我去買翡翠藥水嗎", req, false, now)
}

// ---------- 主人要自己打 ----------

// obeyYield 不碰主人正在打的怪物；說「這隻」就只讓這一隻。
func (b *companion) obeyYield(said string, now time.Time) string {
	line, till := "好 你打的我們不碰", now.Add(wantsFor)
	if strings.Contains(said, "這隻") {
		line, till = pick([]string{"好 這隻給你", "這隻你的"}), now.Add(time.Minute)
	}
	b.yieldTill = till
	if b.ownersFoe(b.target, now) {
		b.target = 0
	}
	return line
}

// ownersFoe 判斷這隻怪物是不是主人正在對付的。
func (b *companion) ownersFoe(id int32, now time.Time) bool {
	a, ok := b.actors[id]
	if !ok {
		return false
	}
	f, fighting := b.foes[id]
	return b.actors[a.foughtBy].name == b.crew.cfg.owner && now.Sub(a.foughtAt) < stealGuard || fighting && !f.mine && now.Sub(f.seen) < foeMemory
}

// yields 判斷現在該不該讓主人自己打；他血少時還是會幫忙。
func (b *companion) yields(now time.Time) bool { return now.Before(b.yieldTill) && b.ownerHP >= 40 }

// ---------- 說明自己為什麼這樣做 ----------

// mishap 是大家最近倒下的紀錄。
type mishap struct {
	name, line string
	when       time.Time
}

func (c *crew) mourn(m mishap) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mishaps = append(c.mishaps[max(len(c.mishaps)-5, 0):], m)
}

// obituary 說出最近誰倒下了。
func (c *crew) obituary(now time.Time) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n := len(c.mishaps); n > 0 && now.Sub(c.mishaps[n-1].when) < 10*time.Minute {
		m := c.mishaps[n-1]
		return m.name + "剛剛" + m.line
	}
	return "沒有人倒下 大家都好好的"
}

// aboutWhy 說明自己為什麼沒照主人想的做。
func (b *companion) aboutWhy(q question, now time.Time) string {
	if !q.has("為什麼", "為何", "幹嘛不", "怎麼不", "怎麼沒", "怎麼都", "怎麼一直", "怎麼跑", "怎麼站", "怎麼停", "發呆", "卡住", "怎麼還不", "在等什麼", "等什麼") {
		return ""
	}
	_, visible := b.owner()
	switch {
	case q.has("死", "倒", "掛"):
		return cmp.Or(b.lastDeath, "我還沒死過喔")
	case q.has("跑掉", "跑走", "逃", "跑來跑去", "亂跑", "跑那麼", "怎麼跑"):
		if b.fledWhy != "" && now.Sub(b.fledAt) < 3*time.Minute {
			return b.fledWhy
		}
		return b.reason(now)
	case q.has("補我", "補血"):
		switch {
		case b.bestHeal() == nil && b.class != classWizard:
			return "我不會補血 叫會補的來"
		case b.bestHeal() == nil:
			return fmt.Sprintf("沒魔力了 剩 %d", b.mp)
		case !visible:
			return "我離你太遠 補不到"
		}
		return "你血還很多啊 要補的話說 補我"
	case q.has("打", "攻擊", "動手", "幫我", "幫忙"):
		return b.reluctance(now)
	case q.has("跟我", "跟著", "跟上", "不來", "沒來", "過來") && b.mode != modeFollow:
		if b.studying() {
			return b.curriculum(now) + " 太弱了跟著你會一直倒"
		}
		return b.offer("因為你說可以自由活動啊 要我跟著你嗎", request{order: orderFollow}, false, now)
	case q.has("動", "站", "發呆", "卡", "停", "等", "走", "跟", "來", "去"):
		return b.reason(now)
	}
	return ""
}

// reluctance 說明現在為什麼沒在打怪。
func (b *companion) reluctance(now time.Time) string {
	near, nearID := actor{}, int32(0)
	for id, a := range b.actors {
		if a.monster && a.foe != nil && (near.foe == nil || b.at.distance(a.at) < b.at.distance(near.at)) {
			near, nearID = a, id
		}
	}
	switch {
	case b.peaceful(now):
		return "你叫我先別打啊 說 可以打了 我就動手"
	case b.yields(now):
		return "你說要自己打啊 要我幫忙就說 一起打"
	case b.actors[b.target].monster:
		return "有啊 " + b.doing(now)
	case near.foe == nil:
		return "附近沒看到怪耶 要換地方的話說 帶我去練功"
	case b.hp*10 < b.maxHP*6:
		return fmt.Sprintf("我血只剩 %d%% 先休息一下", b.hp*100/max(b.maxHP, 1))
	case b.afraid(near.foe):
		return "剛剛被" + near.foe.Name + "打倒過 我怕怕的"
	case b.crew.duds.known(near.foe.NpcID, now):
		return near.foe.Name + "怎麼打都沒有傷害 不理牠"
	case b.contested(nearID, near, now):
		return near.foe.Name + "有人在打了 不搶"
	case !b.winnable(nearID, now):
		return near.foe.Name + "我一個人打不贏 你先上我就幫忙"
	case b.escorting():
		return "我在顧你啊 要清附近的怪就說 清怪"
	}
	return "正要去打啊"
}

// reason 說明現在為什麼站著，或要去哪裡。
func (b *companion) reason(now time.Time) string {
	switch {
	case b.held:
		return "我被定住了 動不了"
	case b.leading && !b.waitSince.IsZero():
		return "我在等你跟上啊"
	case b.leading && now.Before(b.holdTill):
		return "你叫我等一下啊 說 走 就繼續"
	case b.mode == modeStay:
		return "你叫我在這裡等啊 說 跟我 就走"
	case !b.restUntil.IsZero():
		return fmt.Sprintf("在休息回血 現在 %d%%", b.hp*100/max(b.maxHP, 1))
	case b.trip.why != "":
		return "我正要" + b.trip.why + " " + b.crew.book.placeName(b.trip.place)
	}
	return "沒有啊 我" + b.doing(now)
}

// ---------- 指名打眼前的怪物 ----------

// singled 認出「先打弓箭手」：說的是畫面上某種怪物，名稱說一部分也可以。
func (b *companion) singled(text string) (request, bool) {
	s := core(text)
	verb, size := -1, 0
	for _, w := range []string{"先打", "先殺", "打死", "解決", "集火", "打", "殺"} {
		if i := strings.Index(s, w); i >= 0 && (verb < 0 || i < verb) {
			verb, size = i, len(w)
		}
	}
	if verb < 0 || asking(text) || denied(s[:verb]) || intentOf(s[:verb]) != byBot || strings.HasSuffix(s[:verb], "去") {
		return request{}, false
	}
	name := trim(s[verb+size:], []string{"那隻", "這隻", "那個", "這個", "旁邊的", "前面的", "後面的", "那些", "這些", "掉", "死"}, nil)
	if utf8.RuneCountInString(name) < 2 || startsWith(name, []string{"這", "那", "我", "他", "牠", "它", "前面", "後面", "旁邊", "面前", "眼前"}) {
		return request{}, false
	}
	req := request{order: orderAttack, name: name, foes: map[int32]bool{}}
	for _, a := range b.actors {
		if a.monster && a.foe != nil && strings.Contains(plain(a.foe.Name), name) {
			req.foes[a.foe.NpcID] = true
		}
	}
	return req, len(req.foes) > 0 || strings.Contains(text, "先打") // 「先打」說的是眼前的，看不到就老實說
}

// closestOf 是離 at 最近的一隻指定怪物，沒有時是 0。
func (b *companion) closestOf(foes map[int32]bool, at point) int32 {
	best, bestGap := int32(0), int32(math.MaxInt32)
	for id, a := range b.actors {
		if gap := a.at.distance(at); a.monster && a.foe != nil && foes[a.foe.NpcID] && gap < bestGap {
			best, bestGap = id, gap
		}
	}
	return best
}

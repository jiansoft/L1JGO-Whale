package main

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/expcalc"
	"github.com/l1jgo/server/internal/world"
)

// ============================================================
// 陪玩機器人的常識：查怪物、道具與地方的資料，依現況回答主人的問題
// ============================================================

// index 建立用名稱查資料的索引。
func (h *handbook) index() {
	h.foeNames, h.itemNames, h.areas, h.sources = map[string][]*data.NpcTemplate{}, map[string]*data.ItemInfo{}, map[string]place{}, map[int32][]*data.NpcTemplate{}
	h.spells = spellNames(h.lessons)
	seen := map[int32]bool{}
	for _, g := range h.grounds {
		if seen[g.foe.NpcID] {
			continue
		}
		seen[g.foe.NpcID] = true
		if name := plain(g.foe.Name); len([]rune(name)) > 1 {
			h.foeNames[name] = append(h.foeNames[name], g.foe)
		}
		for _, d := range h.drops.Get(g.foe.NpcID) {
			h.sources[d.ItemID] = append(h.sources[d.ItemID], g.foe)
		}
	}
	for id := range int32(lastItemID) {
		info := h.items.Get(id)
		if info == nil {
			continue
		}
		if name := plain(info.Name); len([]rune(name)) > 1 && h.itemNames[name] == nil {
			h.itemNames[name] = info
		}
	}
	for _, g := range h.gates {
		if !g.stepped() || h.mapNames[g.toMap] == "" {
			continue
		}
		name := plain(h.placeName(place{g.toMap, g.to}))
		if _, known := h.areas[name]; !known {
			h.areas[name] = place{g.toMap, g.to}
		}
	}
	for _, t := range h.towns {
		h.areas[plain(t.Name)] = t.place()
	}
	h.areas["隱藏之谷"] = place{beginnerMap, point{32689, 32842}}
	for _, name := range slices.Sorted(maps.Keys(h.areas)) { // 沒說幾樓就是最上面那一層
		if base := strings.TrimRight(strings.TrimSuffix(name, "樓"), "0123456789"); base != name && base != "" {
			if _, known := h.areas[base]; !known {
				h.areas[base] = h.areas[name]
			}
		}
	}
}

const (
	beginnerMap = 2005      // 新手村
	lastItemID  = 1_000_000 // 道具編號都比這個小
)

// itemNamed 找出文字裡提到的道具，名稱越長越準；一個字的名稱太容易誤判，不算。
func (h *handbook) itemNamed(s string) (string, *data.ItemInfo) {
	name, info, _ := longest(s, h.itemNames)
	return name, info
}

// itemOf 找出文字裡提到的道具，也認得玩家的叫法。
func (h *handbook) itemOf(s string) (string, int32) {
	nick, id, _ := longest(s, itemNicks)
	if name, info := h.itemNamed(s); info != nil && len(name) > len(nick) {
		return name, info.ItemID
	}
	return nick, id
}

func (h *handbook) itemName(id int32) string {
	if info := h.items.Get(id); info != nil {
		return info.Name
	}
	return "那個東西"
}

var floors = strings.NewReplacer("一樓", "1樓", "二樓", "2樓", "三樓", "3樓", "四樓", "4樓", "五樓", "5樓", "六樓", "6樓", "七樓", "7樓", "八樓", "8樓",
	"1f", "1樓", "2f", "2樓", "3f", "3樓", "4f", "4樓", "5f", "5樓", "6f", "6樓", "7f", "7樓", "地下", "")

// placeNamed 找出文字裡提到的地方；回傳的名稱是原文裡的字。
func (h *handbook) placeNamed(s string) (string, place, bool) {
	name, at, ok := longest(s, h.areas)
	if nick, full, found := longest(s, placeNicks); found && len(nick) > len(name) {
		if area, known := h.areas[full]; known {
			name, at, ok = nick, area, true
			for f := range 9 { // 「龍谷 3 樓」
				floor := strconv.Itoa(f+1) + "樓"
				if deeper, known := h.areas[full+floor]; known && strings.Contains(floors.Replace(s), floor) {
					at = deeper
				}
			}
		}
	} else if ok {
		normal := floors.Replace(s)
		if longer, deeper, found := longest(normal, h.areas); found && len(longer) > len(name) {
			at = deeper
		}
	}
	return name, at, ok
}

// droppers 是會掉這種道具的怪物。
func (h *handbook) droppers(itemID int32) []*data.NpcTemplate { return h.sources[itemID] }

// chance 是打一隻掉這種道具的機率。
func (h *handbook) chance(npcID, itemID int32) float64 {
	total := 0.0
	for _, d := range h.drops.Get(npcID) {
		if d.ItemID == itemID {
			total += float64(d.Chance) / 1e6
		}
	}
	return total
}

// question 是整理過的一句問話。
type question string

func (q question) has(words ...string) bool { return hasAny(string(q), words...) }

// explain 依現況與遊戲資料回答問題；聽不懂時回傳空字串。
func (b *companion) explain(text string, now time.Time) string {
	q := question(plain(text))
	if b.crew.book != nil {
		for _, about := range []func(question, time.Time) string{b.aboutWhy, b.aboutFacility, b.aboutTraining, b.aboutSpares, b.aboutFoe, b.aboutItem, b.aboutPlace} {
			if line := about(q, now); line != "" {
				return line
			}
		}
	}
	if !asking(text) {
		if line := smallTalk(string(q)); line != "" {
			return line
		}
		if !q.has("你") && utf8.RuneCountInString(string(q)) > 4 {
			return "" // 只是在聊天，沒有在問
		}
	}
	return cmp.Or(b.aboutOwner(q), b.aboutCrew(q, now), b.aboutHere(q, now), b.aboutMe(q, now))
}

// aboutOwner 回答主人問自己的事。
func (b *companion) aboutOwner(q question) string {
	who := b.crew.about()
	switch {
	case !b.serving:
	case q.has("我幾級", "我現在幾級", "我等級多少", "我的等級"):
		if who.level > 0 {
			return fmt.Sprintf("你說過你 %d 級", who.level)
		}
		return "你還沒跟我說過耶 你幾級"
	case q.has("我是什麼職業", "我什麼職業", "我是哪個職業"):
		if who.classKnown {
			return "你是" + classNames[who.class] + "啊"
		}
		return "看不出來耶"
	}
	return ""
}

// ---------- 接著上一句 ----------

// topic 是主人剛剛聊到的東西，下一句省略主詞時接著用。
type topic struct {
	kind  subject
	name  string
	until time.Time
}

type subject int

const (
	aFoe subject = iota
	anItem
	aPlace
)

// discuss 記下正在聊的東西。
func (b *companion) discuss(kind subject, name string, now time.Time) {
	b.crew.mu.Lock()
	defer b.crew.mu.Unlock()
	b.crew.topic = topic{kind, name, now.Add(90 * time.Second)}
}

// resolve 把省略主詞的話補完整：剛問過狼人，「在哪」就是「狼人在哪」，「帶我去」就是「帶我去打狼人」。
func (b *companion) resolve(text string, now time.Time) string {
	const longest = 9 // 比這個長的話通常自己說得清楚
	b.crew.mu.Lock()
	last := b.crew.topic
	b.crew.mu.Unlock()
	s := trim(plain(text), []string{"那", "牠", "它", "他", "這個", "那個", "這隻", "那隻"}, closers)
	aboutMe := strings.HasPrefix(s, "你") && !hasAny(s, "知道", "覺得", "打得", "打的", "能打", "敢打")
	if now.After(last.until) || b.crew.book == nil || aboutMe || hasAny(s, "附近", "這裡", "這邊", "周圍", "大家", "你們") || utf8.RuneCountInString(s) > longest || b.crew.book.mentions(s) {
		return text
	}
	ask := map[subject][]string{
		aFoe:   {"在哪", "哪裡", "掉什麼", "掉啥", "會掉", "打得贏", "打得過", "打的贏", "打的過", "弱點", "怕什麼", "經驗", "幾級", "強嗎", "強不強", "怎麼去", "怎麼走"},
		anItem: {"哪裡買", "哪買", "哪裡有", "多少錢", "誰會掉", "誰掉", "怎麼拿", "誰能用", "誰可以", "好用", "有幾", "有嗎", "有沒有", "哪裡打", "去哪打", "打什麼"},
		aPlace: {"怎麼去", "怎麼走", "在哪", "哪裡", "什麼怪", "哪些怪", "適合", "多遠"},
	}
	if hasAny(s, ask[last.kind]...) {
		return last.name + s
	}
	switch {
	case last.kind == anItem && hasAny(s, "幫我買", "去買", "買給我"):
		return "幫我買" + last.name
	case last.kind == anItem && hasAny(s, "給我", "分我", "我要"):
		return s + last.name
	case last.kind == aFoe && hasAny(s, "帶我去", "帶路", "我們去", "一起去"):
		return "帶我去打" + last.name
	case last.kind == aFoe && hasAny(s, "去打"):
		return "去打" + last.name
	case last.kind == aPlace && hasAny(s, "帶我去", "帶路", "我們去", "一起去"):
		return "帶我去" + last.name
	}
	return text
}

// mentions 判斷有沒有提到怪物、道具或地方。
func (h *handbook) mentions(s string) bool {
	if _, _, ok := longest(s, h.foeNames); ok {
		return true
	}
	if _, id := h.itemOf(s); id != 0 {
		return true
	}
	_, _, ok := h.placeNamed(s)
	return ok
}

// suggestive 在回答之後順便提議幫忙；只對主人提議，其他人問的就只回答。
func (b *companion) suggestive(line, ask string, req request, now time.Time) string {
	if _, visible := b.owner(); !b.serving || !visible || b.leading {
		return line
	}
	return b.offer(line+" "+ask, req, true, now)
}

// ---------- 怪物 ----------

func (b *companion) aboutFoe(q question, now time.Time) string {
	name, kinds, ok := longest(string(q), b.crew.book.foeNames)
	if !ok && q.has("這隻", "那隻", "牠", "這什麼怪", "這是什麼怪", "這怪") { // 指著眼前的怪物問
		if t := b.actors[b.pointed(now)].foe; t != nil {
			kinds, ok = []*data.NpcTemplate{t}, true
		}
	}
	if !ok {
		return ""
	}
	t := b.commonest(kinds)
	b.discuss(aFoe, plain(t.Name), now)
	switch {
	case q.has("掉什麼", "掉啥", "會掉", "掉寶", "噴什麼", "有什麼好", "掉哪些"):
		return b.lootOf(t)
	case q.has("哪", "位置", "怎麼去", "怎麼走"):
		return b.hauntOf(kinds, now)
	case q.has("打得贏", "打的贏", "打得過", "打的過", "打得動", "打得了", "能打", "敢打", "強嗎", "強不強", "危險", "可以打", "單挑", "會不會太強"):
		return b.sizeUp(t)
	case q.has("弱點", "怕什麼", "怕啥", "屬性"):
		return t.Name + weakness(t)
	case q.has("經驗"):
		return fmt.Sprintf("%s一隻經驗 %d", t.Name, t.Exp)
	case !asking(string(q)) && string(q) != name:
		return b.sizeUp(t) // 只是提到，說說自己的看法
	}
	temper := "不會主動打人"
	if t.Agro {
		temper = "會主動打人"
	}
	if t.AgroFamily > 0 {
		temper += " 還會叫同伴"
	}
	return fmt.Sprintf("%s %d 級 血 %d 經驗 %d %s", t.Name, t.Level, t.HP, t.Exp, temper)
}

// commonest 是同名的怪物裡，這張地圖上有的，或數量最多的那一種。
func (b *companion) commonest(kinds []*data.NpcTemplate) *data.NpcTemplate {
	best, bestCount := kinds[0], int32(-1)
	for _, t := range kinds {
		count := int32(0)
		for _, g := range b.crew.book.grounds {
			if g.foe == t {
				count += g.count
				if g.mapID == b.mapID {
					count += 1000
				}
			}
		}
		if count > bestCount {
			best, bestCount = t, count
		}
	}
	return best
}

// lootOf 說出這種怪物會掉的東西，值錢的先說。
func (b *companion) lootOf(t *data.NpcTemplate) string {
	drops := slices.Clone(b.crew.book.drops.Get(t.NpcID))
	slices.SortFunc(drops, func(p, q data.DropItem) int {
		return cmp.Or(cmp.Compare(b.crew.book.price[q.ItemID], b.crew.book.price[p.ItemID]), cmp.Compare(p.Chance, q.Chance))
	})
	var names []string
	for _, d := range drops {
		if name := b.crew.book.itemName(d.ItemID); d.ItemID != adenaID && d.Chance > 0 && !slices.Contains(names, name) && len(names) < 5 {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return t.Name + "只會掉錢"
	}
	return t.Name + "會掉 " + strings.Join(names, "、")
}

// haunt 找出離自己最近、有這些怪物出沒的地方。
func (b *companion) haunt(kinds []*data.NpcTemplate, now time.Time) (place, bool) {
	reached := b.survey(farthest, now)
	best, bestCost := place{}, math.Inf(1)
	for _, s := range b.crew.book.spots {
		count := 0.0
		for _, h := range s.herds {
			if slices.Contains(kinds, h.foe) {
				count += h.count
			}
		}
		if count < 0.3 || !openMap(s.mapID) {
			continue
		}
		center := place{s.mapID, point{s.at.x + blockSize/2, s.at.y + blockSize/2}}
		if i, cost := nearest(reached, center); i >= 0 && cost+100/count < bestCost {
			best, bestCost = center, cost+100/count
		}
	}
	return best, !math.IsInf(bestCost, 1)
}

func (b *companion) hauntOf(kinds []*data.NpcTemplate, now time.Time) string {
	at, ok := b.haunt(kinds, now)
	if !ok {
		return kinds[0].Name + "我不知道怎麼去"
	}
	req := request{order: orderHunt, name: kinds[0].Name, foes: map[int32]bool{}, who: leading}
	for _, t := range kinds {
		req.foes[t.NpcID] = true
	}
	line := fmt.Sprintf("%s在%s %d,%d 附近", kinds[0].Name, b.crew.book.placeName(at), at.at.x, at.at.y)
	return b.suggestive(line, "要我帶路嗎", req, now)
}

// sizeUp 說說自己打不打得贏這種怪物。
func (b *companion) sizeUp(t *data.NpcTemplate) string {
	one := actor{foe: t, hp: 100}
	seconds, damage, _ := b.brawl([]actor{one})
	switch {
	case !b.practice(t) && !b.survives([]actor{one}, b.maxHP, 0):
		return pick([]string{t.Name + "我一個人打不贏", fmt.Sprintf("%d 級的%s 我現在還不行", t.Level, t.Name)})
	case t.AgroFamily > 0:
		return t.Name + "單挑可以 怕牠叫同伴"
	case damage > float64(b.maxHP)*0.5:
		return t.Name + "打得贏 但會很痛"
	}
	return fmt.Sprintf("%s沒問題 大概 %d 秒", t.Name, int(seconds)+1)
}

// weakness 說出這種怪物怕什麼。
func weakness(t *data.NpcTemplate) string {
	lowest, name := t.EarthRes, "地"
	for _, r := range []struct {
		resist int16
		name   string
	}{{t.FireRes, "火"}, {t.WaterRes, "水"}, {t.WindRes, "風"}} {
		if r.resist < lowest {
			lowest, name = r.resist, r.name
		}
	}
	switch {
	case t.Undead && t.UndeadType != data.UndeadDemon:
		return "是不死系 怕銀製武器和起死回生術"
	case lowest < 0:
		return "怕" + name + "屬性"
	case t.MR < 30:
		return "抗魔很低 用魔法打很快"
	}
	return "沒什麼弱點 硬打吧"
}

// ---------- 道具 ----------

func (b *companion) aboutItem(q question, now time.Time) string {
	nick, id := b.crew.book.itemOf(string(q))
	info := b.crew.book.items.Get(id)
	if info == nil {
		return ""
	}
	b.discuss(anItem, plain(info.Name), now)
	switch {
	case q.has("誰有", "誰還有", "誰身上有"):
		return b.holders(info)
	case q.has("你要", "要不要", "你需要", "你缺"):
		return b.wouldTake(info)
	case q.has("有沒有", "還有", "幾", "有多少", "剩") || q.has("有") && asking(string(q)) && !q.has("哪", "賣", "誰"):
		if id == healPotionID {
			return fmt.Sprintf("還有 %d 瓶", b.potions())
		}
		if n := b.count(id); n > 0 {
			return fmt.Sprintf("有啊 %s %d 個", info.Name, n)
		}
		return "我沒有" + info.Name
	case id == adenaID:
		if q.has("怎麼賺", "哪裡賺", "怎麼存") {
			return "打會掉裝備的怪 撿來賣最快"
		}
		return ""
	case q.has("掉", "打什麼", "怎麼拿", "怎麼來", "怎麼得", "去哪打", "哪裡打", "刷"):
		return b.sourceOf(info)
	case q.has("買", "賣", "商店"):
		return b.shopOf(info, now)
	case q.has("多少錢", "價格", "價錢", "貴嗎", "值多少"):
		return b.priceOf(info)
	case q.has("誰能", "誰可以", "職業", "能用", "可以用", "能穿", "可以穿", "能裝", "能拿"):
		return whoCanUse(info)
	case q.has("好用", "好不好", "強嗎", "攻擊力", "防禦", "素質", "能力", "是什麼") || string(q) == nick:
		return describe(info)
	case q.has("哪"):
		return cmp.Or(b.shopOf(info, now), b.sourceOf(info))
	case q.has("多少"):
		return b.priceOf(info)
	case q.has("打到", "撿到", "拿到", "噴了", "掉了"):
		return cmp.Or(describe(info), b.priceOf(info)) + " 運氣不錯"
	}
	return ""
}

// holders 說出誰身上有這件道具。
func (b *companion) holders(info *data.ItemInfo) string {
	posts := b.crew.roll()
	var parts []string
	for _, name := range slices.Sorted(maps.Keys(posts)) {
		if n := posts[name].stock[info.ItemID]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s有 %d 個", name, n))
		}
	}
	return cmp.Or(strings.Join(parts, " "), "我們都沒有"+info.Name)
}

// wouldTake 回答要不要主人手上的這件道具。
func (b *companion) wouldTake(info *data.ItemInfo) string {
	switch {
	case info.Category != data.CategoryEtcItem && b.gain(info, 0) > 0:
		return "要啊 比我身上的好 跟我交易就可以"
	case info.Category != data.CategoryEtcItem:
		return "我用不到 " + b.priceOf(info)
	case potionPower(info.Name) > 0 && b.potions() >= potionsFull:
		return fmt.Sprintf("我還有 %d 瓶 你留著用", b.potions())
	}
	return "要啊 謝謝 跟我交易就可以"
}

// sourceOf 說出誰會掉這件道具，機率高又常見的先說。
func (b *companion) sourceOf(info *data.ItemInfo) string {
	kinds := slices.Clone(b.crew.book.droppers(info.ItemID))
	if len(kinds) == 0 {
		return "好像沒有怪會掉" + info.Name
	}
	slices.SortFunc(kinds, func(p, q *data.NpcTemplate) int {
		return cmp.Or(cmp.Compare(b.crew.book.chance(q.NpcID, info.ItemID), b.crew.book.chance(p.NpcID, info.ItemID)), cmp.Compare(p.Level, q.Level))
	})
	var names []string
	for _, t := range kinds {
		if name := fmt.Sprintf("%s(%d級)", t.Name, t.Level); len(names) < 3 && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return info.Name + " 打" + strings.Join(names, "、") + "會掉"
}

// shopOf 說出最近哪裡買得到；商店沒賣時回傳空字串以外的說明。
func (b *companion) shopOf(info *data.ItemInfo, now time.Time) string {
	reached := b.survey(farthest, now)
	best, bestCost, price := place{}, math.Inf(1), int32(0)
	for _, m := range b.crew.book.merchants {
		for _, item := range m.shop.SellingItems {
			if i, cost := nearest(reached, m.place); item.ItemID == info.ItemID && i >= 0 && cost < bestCost {
				best, bestCost, price = m.place, cost, item.SellingPrice
			}
		}
	}
	if math.IsInf(bestCost, 1) {
		if len(b.crew.book.droppers(info.ItemID)) > 0 {
			return "商店沒賣 " + b.sourceOf(info)
		}
		return "商店沒賣" + info.Name
	}
	line := fmt.Sprintf("%s在%s有賣 %d,%d 大約 %d", info.Name, b.crew.book.placeName(best), best.at.x, best.at.y, price)
	return b.suggestive(line, "要我幫你買嗎", request{order: orderBuy, item: info.ItemID, name: info.Name}, now)
}

func (b *companion) priceOf(info *data.ItemInfo) string {
	cheapest := int32(0)
	for _, m := range b.crew.book.merchants {
		for _, item := range m.shop.SellingItems {
			if item.ItemID == info.ItemID && (cheapest == 0 || item.SellingPrice < cheapest) {
				cheapest = item.SellingPrice
			}
		}
	}
	sell := b.crew.book.price[info.ItemID]
	switch {
	case cheapest > 0 && sell > 0:
		return fmt.Sprintf("%s商店賣 %d 收 %d", info.Name, cheapest, sell)
	case cheapest > 0:
		return fmt.Sprintf("%s商店賣 %d", info.Name, cheapest)
	case sell > 0:
		return fmt.Sprintf("商店沒賣%s 不過會用 %d 收", info.Name, sell)
	}
	return info.Name + "商店不買也不賣"
}

var classNames = []string{"王族", "騎士", "妖精", "法師", "黑暗妖精", "龍騎士", "幻術師"}

// whoCanUse 說出哪些職業能用這件裝備。
func whoCanUse(info *data.ItemInfo) string {
	if info.Category == data.CategoryEtcItem {
		return info.Name + "誰都可以用吧"
	}
	var names []string
	for class, allowed := range classesOf(info) {
		if allowed {
			names = append(names, classNames[class])
		}
	}
	if len(names) == len(classNames) || len(names) == 0 {
		return info.Name + "每個職業都能用"
	}
	line := info.Name + " " + strings.Join(names, "、") + "可以用"
	if info.MinLevel > 0 {
		line += fmt.Sprintf(" 要 %d 級", info.MinLevel)
	}
	return line
}

// describe 說出一件道具的能力。
func describe(info *data.ItemInfo) string {
	var parts []string
	add := func(name string, v int) {
		if v != 0 {
			parts = append(parts, fmt.Sprintf("%s%+d", name, v))
		}
	}
	switch info.Category {
	case data.CategoryWeapon:
		parts = append(parts, fmt.Sprintf("攻擊 %d/%d", info.DmgSmall, info.DmgLarge))
		add("命中", info.HitMod)
		add("傷害", info.DmgMod)
	case data.CategoryArmor:
		parts = append(parts, fmt.Sprintf("防禦 %d", max(info.AC, -info.AC)))
	default:
		return ""
	}
	add("力", info.AddStr)
	add("敏", info.AddDex)
	add("體", info.AddCon)
	add("智", info.AddInt)
	add("精", info.AddWis)
	add("魔攻", info.AddSP)
	add("血", info.AddHP)
	add("抗魔", info.MDef)
	return info.Name + " " + strings.Join(parts, " ") + fmt.Sprintf(" 安定值 %d", info.SafeEnchant)
}

// ---------- 地方 ----------

func (b *companion) aboutPlace(q question, now time.Time) string {
	_, at, ok := b.crew.book.placeNamed(string(q))
	if !ok {
		return ""
	}
	name := b.crew.book.placeName(at)
	b.discuss(aPlace, plain(name), now)
	switch {
	case q.has("怎麼去", "怎麼走", "怎麼到", "在哪", "哪裡", "多遠"):
		return b.directions(at, name, now)
	case q.has("什麼怪", "哪些怪", "練什麼", "打什麼", "幾級", "適合", "好練"):
		return b.residents(at, name)
	}
	return ""
}

// directions 說明怎麼從這裡走到 at：要找哪個傳送師，或走進哪個入口。
func (b *companion) directions(at place, name string, now time.Time) string {
	if at.mapID == b.mapID && b.at.distance(at.at) <= company {
		return "這裡就是" + name + "啊"
	}
	trip, ok := b.tripTo(at, 3, whyOrder, now)
	if !ok {
		return name + "我不知道怎麼去"
	}
	var steps []string
	for _, g := range trip.legs {
		if g.stepped() {
			steps = append(steps, fmt.Sprintf("走進 %d,%d 的入口", g.at.x, g.at.y))
		} else {
			steps = append(steps, fmt.Sprintf("找 %d,%d 的%s傳送到%s", g.at.x, g.at.y, g.keeper, b.crew.book.placeName(place{g.toMap, g.to})))
		}
	}
	line := "先" + strings.Join(steps, " 再")
	switch {
	case len(steps) == 0:
		line = fmt.Sprintf("%s往 %d,%d 走就到了", name, at.at.x, at.at.y)
	case len(steps) > 2:
		line = "有點遠 先" + steps[0]
	}
	return b.suggestive(line, "要我帶路嗎", request{order: orderGo, name: name, place: at, who: leading}, now)
}

// residents 說出某個地方有哪些怪物，數量多的先說。
func (b *companion) residents(at place, name string) string {
	counts := map[*data.NpcTemplate]float64{}
	for _, s := range b.crew.book.spots {
		if s.mapID != at.mapID || at.mapID == 4 && at.at.distance(s.at) > nearby {
			continue
		}
		for _, h := range s.herds {
			counts[h.foe] += h.count
		}
	}
	kinds := slices.SortedFunc(maps.Keys(counts), func(p, q *data.NpcTemplate) int {
		return cmp.Or(cmp.Compare(counts[q], counts[p]), cmp.Compare(p.NpcID, q.NpcID))
	})
	if len(kinds) == 0 {
		return name + "沒什麼怪"
	}
	var names []string
	for _, t := range kinds[:min(len(kinds), 4)] {
		names = append(names, fmt.Sprintf("%s(%d級)", t.Name, t.Level))
	}
	return name + "有" + strings.Join(names, "、")
}

func (b *companion) aboutHere(q question, now time.Time) string {
	switch {
	case q.has("這裡是哪", "這是哪", "這哪裡", "這裡哪", "這是什麼地方"):
		return fmt.Sprintf("這裡是%s %d,%d", b.whereAmI(), b.at.x, b.at.y)
	case q.has("附近有什麼怪", "這裡有什麼怪", "這邊有什麼怪", "有什麼怪", "什麼怪", "怪幾級"):
		if b.crew.book == nil {
			return ""
		}
		return b.residents(place{b.mapID, b.at}, "這附近")
	case q.has("哪裡有怪", "怪在哪", "有怪嗎", "有沒有怪", "怪呢", "沒怪"):
		return cmp.Or(b.nearestFoe(), b.advise(now))
	case q.has("打得贏", "打的贏", "打得過", "打的過", "強不強", "可以打", "能打"):
		return b.judge(now)
	case q.has("哪裡練", "哪裡好練", "去哪練", "打什麼好", "練什麼", "去哪打", "打什麼", "好練的"):
		return b.advise(now)
	case q.has("幾點", "現在時間"):
		return "現在 " + now.Format("15:04")
	}
	return ""
}

// nearestFoe 說出看得到的最近一隻怪物；沒看到時是空字串。
func (b *companion) nearestFoe() string {
	best := actor{}
	for _, a := range b.actors {
		if a.monster && a.foe != nil && (best.foe == nil || b.at.distance(a.at) < b.at.distance(best.at)) {
			best = a
		}
	}
	if best.foe == nil {
		return ""
	}
	return fmt.Sprintf("%d,%d 有%s", best.at.x, best.at.y, best.foe.Name)
}

func (b *companion) whereAmI() string {
	if b.crew.book == nil {
		return "這裡"
	}
	return b.crew.book.placeName(place{b.mapID, b.at})
}

// ---------- 自己與大家 ----------

func (b *companion) aboutMe(q question, now time.Time) string {
	switch {
	case q.has("機器人", "真人", "電腦", "ai", "npc", "bot", "外掛"):
		return pick([]string{"對啊 我是來陪你玩的機器人", "我是機器人沒錯 不過會認真陪你玩"})
	case q.has("你是誰", "你叫什麼", "叫什麼名字", "自我介紹"):
		return fmt.Sprintf("我是%s %d 級%s", b.charName, b.level, classNames[b.class])
	case q.has("在幹嘛", "幹嘛", "在做什麼", "在幹什麼", "在忙什麼", "在幹麼", "做什麼"):
		return b.doing(now)
	case q.has("怎麼死", "為什麼死", "誰打死", "被誰打", "死在哪", "怎麼掛"):
		return cmp.Or(b.lastDeath, "我還沒死過喔")
	case q.has("打到什麼", "掉什麼", "掉了什麼", "撿了什麼", "掉寶", "撿到什麼", "收穫", "有掉東西", "打到東西", "打到好東西"):
		return b.spoils()
	case q.has("打了幾", "殺了幾", "幾隻"):
		return fmt.Sprintf("上線到現在打了 %d 隻", b.kills)
	case q.has("裝備", "武器", "穿什麼", "拿什麼", "用什麼"):
		return b.outfit()
	case q.has("魔法", "技能", "會什麼", "法術"):
		return b.repertoire()
	case q.has("想買", "缺什麼", "需要什麼", "要買什麼", "少什麼"):
		return b.needs()
	case q.has("升級", "經驗", "練多久"):
		return b.progress(now)
	case q.has("幾級", "等級"):
		return fmt.Sprintf("我 %d 級 %s", b.level, b.progress(now))
	case q.has("在哪", "在哪裡", "位置", "跑哪", "跑去哪", "去哪了"):
		return fmt.Sprintf("我在%s %d,%d", b.whereAmI(), b.at.x, b.at.y)
	case q == "呢", q.has("人呢", "還在嗎"):
		return fmt.Sprintf("在啊 我在%s %s", b.whereAmI(), b.doing(now))
	case q.has("還好", "沒事吧", "活著", "還行嗎", "撐得住"):
		return fmt.Sprintf("沒事 血 %d/%d 水 %d 瓶", b.hp, b.maxHP, b.potions())
	case q.has("身上有什麼", "背包", "有什麼好東西", "帶了什麼"):
		return b.belongings()
	case q.has("有水", "幾瓶", "還有水", "沒水"):
		return fmt.Sprintf("還有 %d 瓶", b.potions())
	case q.has("多少錢", "有錢", "多少金"):
		return fmt.Sprintf("身上有 %d", b.count(adenaID))
	case q.has("多少血", "血多少", "剩多少血", "血量"):
		return fmt.Sprintf("血 %d/%d", b.hp, b.maxHP)
	case q.has("飽食", "肚子餓嗎", "吃飽了嗎"):
		return fmt.Sprintf("飽食度 %d%%", b.food*100/foodFull)
	case q.has("多少魔", "魔力", "有魔嗎"):
		return fmt.Sprintf("魔 %d/%d", b.mp, b.maxMP)
	}
	return ""
}

// progress 說出離升級還差多少，知道最近的速度時順便估時間。
func (b *companion) progress(now time.Time) string {
	base := expcalc.ForLevel(int(b.level))
	need := expcalc.ForLevel(int(b.level)+1) - base
	if need <= 0 || b.exp < int64(base) {
		return "升級還早得很"
	}
	left := int64(base+need) - b.exp
	line := fmt.Sprintf("還差 %d%% 升級", max(left*100/int64(need), 1))
	if b.expSince.IsZero() || b.exp <= b.expFrom {
		return line
	}
	pace := float64(b.exp-b.expFrom) / max(now.Sub(b.expSince).Minutes(), 1)
	if minutes := float64(left) / pace; minutes < 600 {
		line += fmt.Sprintf(" 大概再 %d 分鐘", int(minutes)+1)
	}
	return line
}

// outfit 說出身上的裝備。
func (b *companion) outfit() string {
	weapon, armor := "空手", []string{}
	for _, it := range b.bag {
		if !it.equipped || it.info == nil {
			continue
		}
		name := it.info.Name
		if it.enchant != 0 {
			name = fmt.Sprintf("%+d%s", it.enchant, name)
		}
		if slotOf(it.info) == world.SlotWeapon {
			weapon = name
		} else {
			armor = append(armor, name)
		}
	}
	if len(armor) == 0 {
		return "我拿" + weapon + " 沒穿什麼"
	}
	return "我拿" + weapon + " 穿" + strings.Join(armor, "、") + fmt.Sprintf(" 防禦 %d", b.ac)
}

// repertoire 說出學會的魔法。
func (b *companion) repertoire() string {
	if b.crew.book == nil {
		return ""
	}
	var names []string
	for _, s := range b.crew.book.lessons {
		if b.knows(s) {
			names = append(names, s.Name)
		}
	}
	if len(names) == 0 {
		return "我還不會魔法"
	}
	return "我會" + strings.Join(names, "、")
}

// needs 說出現在缺什麼。
func (b *companion) needs() string {
	switch {
	case b.potions() < potionsLow:
		return "我缺水 有的話分我幾瓶"
	case b.class == classElf && b.arrows() < 100:
		return "箭快沒了"
	case b.wearing(world.SlotHelm) < 0:
		return "我還缺頭盔"
	}
	if info := b.crew.book.items.Get(b.desire.item); info != nil {
		if lack := withTax(b.desire.price) - b.savings(); lack > 0 {
			return fmt.Sprintf("我在存錢買%s 還差 %d", info.Name, lack)
		}
		return "我想買" + info.Name + " 錢存夠了"
	}
	return "目前不缺 存錢換好一點的武器"
}

// spoils 說出上線後打到的裝備。
func (b *companion) spoils() string {
	if len(b.loot) == 0 {
		return "只有掉錢 沒什麼好東西"
	}
	return "打到" + strings.Join(b.loot[max(len(b.loot)-4, 0):], "、")
}

// aboutCrew 回答問大家的問題。
func (b *companion) aboutCrew(q question, now time.Time) string {
	if !q.has("大家", "你們", "誰", "隊友", "所有人", "其他人") {
		return ""
	}
	posts := b.crew.roll()
	names := slices.Sorted(maps.Keys(posts))
	list := func(tell func(string, post) string) string {
		var parts []string
		for _, name := range names {
			if part := tell(name, posts[name]); part != "" {
				parts = append(parts, part)
			}
		}
		return strings.Join(parts, " ")
	}
	switch {
	case q.has("誰最高", "誰等級最高", "誰最強", "誰最厲害"):
		best := slices.MaxFunc(append(names, b.charName), func(p, r string) int { return cmp.Compare(posts[p].level, posts[r].level) })
		return fmt.Sprintf("%s最高 %d 級", best, posts[best].level)
	case q.has("誰死", "誰掛", "誰倒", "有人死"):
		return b.crew.obituary(now)
	case q.has("還好", "沒事", "活著", "還行嗎"):
		return cmp.Or(list(func(name string, p post) string {
			if p.hp >= 50 {
				return ""
			}
			return fmt.Sprintf("%s血剩 %d%%", name, p.hp)
		}), "大家都沒事")
	case q.has("身上有什麼", "有什麼好東西"):
		return b.belongings()
	case q.has("會補", "補血", "補師"):
		return cmp.Or(list(func(name string, p post) string {
			if p.heals {
				return name
			}
			return ""
		}), "目前沒有人") + "會補血"
	case q.has("沒水", "缺水"):
		return cmp.Or(list(func(name string, p post) string {
			if p.water < potionsLow {
				return name
			}
			return ""
		}), "沒有人") + "缺水"
	case q.has("幾級", "等級"):
		return list(func(name string, p post) string { return fmt.Sprintf("%s%d級", name, p.level) })
	case q.has("在哪", "哪裡", "人呢"):
		return list(func(name string, p post) string {
			if b.crew.book == nil {
				return ""
			}
			return name + "在" + b.crew.book.placeName(place{p.mapID, p.at})
		})
	case q.has("有誰", "誰在", "幾個人", "幾個"):
		return fmt.Sprintf("%d 個 %s", len(names), strings.Join(names, "、"))
	}
	return ""
}

// roll 是每個機器人最近的近況。人多時大家看的是同一份，不要修改。
func (c *crew) roll() map[string]post {
	if bd := c.glimpse(); bd != nil {
		return bd.all()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return maps.Clone(c.posts)
}

// post 是某個人的近況。
func (c *crew) post(name string) (p post, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok = c.posts[name]
	return p, ok
}

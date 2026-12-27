package main

import (
	"hash/fnv"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/combat"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// ============================================================
// 挑裝備：沒有「哪個職業拿哪把武器」的清單，而是照自己現在的職業、等級、能力值
// 與會的魔法，用伺服器的公式算整套裝備每秒打多少傷害、挨得住多久。
// 升級、學會新魔法或換了裝備，答案就會跟著變；再從所有買得到的東西裡挑一樣存錢買。
// ============================================================

const (
	worthTravel = 20  // 強千分之幾才值得跑到別的村莊買
	worthAll    = 300 // 強這麼多時，錢花光也要買，例如手上沒有武器

	rangedEdge   = 1.3   // 站遠遠射箭少挨很多打，當成多幾成的傷害
	manaSpan     = 600.0 // 一條魔力大約用幾秒才回村補滿
	manaTick     = 32.0  // 練功時大約幾秒回一次魔：站著 16 秒、走路 32 秒、攻擊 64 秒
	drinksWorth  = 75    // 打一場架喝的水抵多少血
	perArmor     = 0.015 // 公式要好幾點防禦才看得出差別，每一點另外當成少受這麼多傷
	perWard      = 0.002 // 抗魔也一樣
	heartening   = 40    // 輔助魔法與補血術當成強千分之幾
	peerGap      = 2     // 差幾級以內算是和自己差不多強的怪物
	peersMost    = 6
	patience     = 30.0            // 要多存這麼多分鐘的錢，划算程度就減半
	pocketMoney  = 500             // 買想要的東西時，身上至少留多少錢買水
	shunBare     = 3 * time.Minute // 手上沒有武器時，買不到的多久以後再試
	shunFor      = time.Hour
	offersEvery  = 10 * time.Minute // 隔多久重新看一次哪些店去得了
	fareBasis    = 2000             // 錢還不多時，照存到這麼多錢來算付得起哪些傳送
	fareMost     = 700              // 為了買貴的東西，最多搭多少錢的傳送；買得起的時候身上的錢一定夠付
	covetEvery   = 10 * time.Second
	guessIncome  = 60.0 // 還沒有紀錄時，當成每分鐘賺多少錢
	guessMinutes = 10.0
)

// totals 是一套裝備合起來的數值。
type totals struct {
	weapon             *data.ItemInfo // nil 代表空手
	enchant            int
	str, dex, intel    int
	wis, sp, hp, mp    int
	mpr, mr, ac, block int
}

func (t *totals) add(it bagItem) {
	i := it.info
	t.str, t.dex, t.intel, t.wis, t.sp = t.str+i.AddStr, t.dex+i.AddDex, t.intel+i.AddInt, t.wis+i.AddWis, t.sp+i.AddSP
	t.hp, t.mp, t.mpr, t.mr = t.hp+i.AddHP, t.mp+i.AddMP, t.mpr+i.AddMPR, t.mr+i.MDef
	if i.Category == data.CategoryWeapon {
		t.weapon, t.enchant = i, it.enchant
		return
	}
	t.ac, t.block = t.ac+max(i.AC, -i.AC)+it.enchant, t.block+i.DmgReduction
}

func totalOf(set []bagItem) (t totals) {
	for _, it := range set {
		t.add(it)
	}
	return t
}

// wardrobe 是挑裝備時記住的東西。
type wardrobe struct {
	fit   fitting
	gains map[gearKey]int // 換上之後強千分之幾；fit 改變時要重算

	desire  ambition            // 正在存錢買的東西
	shunned map[int32]time.Time // 買不到的東西，這個時間之前先想別的

	goldSeen int32
	goldMade int64 // 上線後賺了多少錢

	coveted   int32 // 隊友用不到、自己穿了更好的裝備
	nextCovet time.Time

	peers   []*data.NpcTemplate // 和自己差不多強、最常見的怪物
	peersAt byte
	hexes   map[hexKey]float64 // 怪物的魔法打自己的平均傷害
}

type (
	gearKey struct {
		item    int32
		enchant int
	}
	hexKey    struct{ skill, mr int }
	batterKey struct {
		strikeKey
		class int
	}

	// fitting 是會影響裝備好壞的狀態。
	fitting struct {
		level                    byte
		str, dex, intel, wis, sp int
		mr, ac                   int
		maxHP, maxMP             int32
		spells                   spellbook
		armed, drilling          bool
		worn, shields            int64
	}

	ambition struct {
		item, price int32
	}

	// ware 是商店裡買得到的裝備、技能書或強化卷軸。
	ware struct {
		info  *data.ItemInfo
		price int32 // 最便宜的
		maps  []int16
	}
)

// fitted 是現在的狀態。
func (b *companion) fitted() fitting {
	f := fitting{
		level: b.level, str: b.str, dex: b.dex, intel: b.intel, wis: b.wis, sp: b.sp, mr: b.mr, ac: b.ac,
		maxHP: b.maxHP, maxMP: b.maxMP, spells: b.spells, armed: b.arrows() > 0, drilling: b.drilling,
	}
	for _, it := range b.bag {
		switch {
		case it.info == nil:
		case it.equipped:
			f.worn += int64(it.id) * int64(it.enchant+7)
		case it.info.Type == "shield":
			f.shields += int64(it.id)
		}
	}
	return f
}

// worn 是身上穿著的裝備。
func (b *companion) worn() []bagItem {
	var set []bagItem
	for _, it := range b.bag {
		if it.equipped && it.info != nil {
			set = append(set, it)
		}
	}
	return set
}

// prowess 是穿著 set 時練功的本事：每秒的傷害，乘上挨得住多久的平方根。
// lesson 是假設已經學會的魔法，沒有時是 nil。
func (b *companion) prowess(set []bagItem, lesson *data.SkillInfo) float64 {
	now, then := totalOf(b.worn()), totalOf(set)
	intel, sp := b.intel+then.intel-now.intel, b.sp+then.sp-now.sp
	damage := b.taste(then.weapon) * b.wield(then.weapon, then.enchant, b.str+then.str-now.str, b.dex+then.dex-now.dex, intel+sp)
	life := float64(max(int(b.maxHP)+then.hp-now.hp, 1) + drinksWorth)
	armor, ward := then.ac-now.ac, then.mr-now.mr
	hurt := b.mauled(b.ac-armor, b.mr+ward) - float64(then.block-now.block)
	hurt = max(hurt*math.Pow(1-perArmor, float64(armor))*math.Pow(1-perWard, float64(ward)), 0.5)
	if b.crew.book != nil && (b.class == classWizard || b.class == classIllusionist) {
		regen := charcalc.MPRegenAmount(charcalc.MPRegenContext{Wis: b.wis + then.wis - now.wis, MPR: then.mpr, Food: 100})
		mana := float64(int(b.maxMP)+then.mp-now.mp)/manaSpan + float64(max(regen, 0))/manaTick
		magic := 0
		if then.weapon != nil {
			magic = then.weapon.MagicDmgMod
		}
		if lasts := life / (b.stamina() / damage * hurt); lasts < 1 { // 近身打到一半自己就先倒了，沒有魔力時只能躲著
			damage *= math.Pow(lasts, 4)
		}
		pause, best := spellPause.Seconds(), damage
		for _, s := range b.crew.book.attacks {
			if s != lesson && !b.knows(s) || s.MpConsume <= 0 || s.SkillID == turnUndeadID || s.SkillID == tripleArrowID {
				continue
			}
			casting := min(mana*pause/float64(s.MpConsume), 1) // 魔力夠這幾成的時間一直放，其他時候用武器
			best = max(best, casting*b.spellHurt(s, nil, intel, sp, magic)/pause+(1-casting)*damage)
		}
		damage = best
	}
	return damage * math.Sqrt(life/hurt)
}

// swordsman 判斷這個騎士是不是習慣武士刀配盾牌的那一半；同一個人每次都一樣。
func (b *companion) swordsman() bool {
	h := fnv.New32a()
	h.Write([]byte(b.charName))
	return b.class == classKnight && h.Sum32()%2 == 0
}

// taste 是對這把武器的喜好，乘在傷害上：習慣拿盾牌的騎士不愛雙手武器，有強得多的單手武器時才換掉武士刀。
func (b *companion) taste(info *data.ItemInfo) float64 {
	switch {
	case info == nil || !b.swordsman():
		return 1
	case info.Type == "bow" || world.IsTwoHanded(info.Type):
		return 0.45 // 雙手武器的傷害高很多，再加上已經強化過，差距要夠大才會換
	case info.Name == "武士刀":
		return 1.15
	}
	return 1
}

// stamina 是和自己差不多強的怪物平均有多少血。
func (b *companion) stamina() float64 {
	total, peers := 0.0, b.equals()
	for _, t := range peers {
		total += float64(t.HP)
	}
	return max(total/float64(len(peers)), 1)
}

// wield 是拿這把武器平均每秒的傷害；info 是 nil 時是空手，wit 是智力加魔攻。
func (b *companion) wield(info *data.ItemInfo, enchant, str, dex, wit int) float64 {
	switch {
	case info == nil:
		return b.batter(combat.PlayerStrike{Fist: true}, strikeKey{npcID: -1, str: str, dex: dex, level: b.level})
	case chants(info):
		return b.chant(info, enchant, wit) / b.swing(info).Seconds()
	case info.Type == "bow" && b.arrows() == 0:
		return 0.1
	}
	strike := combat.PlayerStrike{
		Ranged: info.Type == "bow", Hit: info.HitMod + enchant/2, WeaponBonus: info.DmgMod + enchant, WeaponDice: (info.DmgSmall + info.DmgLarge) / 2,
	}
	edge := 1.0
	if strike.Ranged {
		strike.AmmoDice, edge = 6, rangedEdge
	}
	lucky(&strike, info)
	return edge * b.batter(strike, strikeKey{npcID: -1, weapon: info.ItemID, enchant: enchant, str: str, dex: dex, level: b.level}) / b.swing(info).Seconds()
}

// batter 是打和自己差不多強的怪物一下的平均傷害。
func (b *companion) batter(strike combat.PlayerStrike, key strikeKey) float64 {
	shared := batterKey{key, b.class}
	if v, ok := b.crew.batters.Load(shared); ok {
		return v.(float64)
	}
	strike.Class, strike.Level, strike.STR, strike.DEX, strike.TargetAC = b.class, int(b.level), key.str, key.dex, 10-int(b.level)
	const rolls = 40_000 // 要分得出差一點點的兩把
	total := 0
	for range rolls {
		total += max(0, strike.Attack().Damage)
	}
	v := float64(total) / rolls
	b.crew.batters.Store(shared, v)
	return v
}

// force 是現在拿這把武器平均每秒的傷害。
func (b *companion) force(info *data.ItemInfo, enchant int) float64 {
	return b.wield(info, enchant, b.str, b.dex, b.intel+b.sp)
}

// mauled 是防禦 ac、抗魔 mr 時，附近差不多強的怪物打自己一下的平均傷害。
func (b *companion) mauled(ac, mr int) float64 {
	key := blowKey{npcID: -int32(b.level), ac: ac, mr: mr}
	if v, ok := b.blows[key]; ok {
		return v
	}
	defer func(ac, mr int, crowd float64) { b.ac, b.mr, b.crowd = ac, mr, crowd }(b.ac, b.mr, b.crowd)
	b.ac, b.mr, b.crowd = ac, mr, 0
	total, peers := 0.0, b.equals()
	for _, t := range peers {
		total += b.blow(t)
	}
	v := total / float64(len(peers))
	b.blows[key] = v
	return v
}

// equals 是和自己差不多強的怪物裡最常見的幾種。
func (b *companion) equals() []*data.NpcTemplate {
	if len(b.peers) > 0 && b.peersAt == b.level {
		return b.peers
	}
	count := map[*data.NpcTemplate]int32{}
	if b.crew.book != nil {
		for _, g := range b.crew.book.grounds {
			if gap := int(g.foe.Level) - int(b.level); gap >= -peerGap && gap <= peerGap && !harmless(g.foe) {
				count[g.foe] += g.count
			}
		}
	}
	peers := slices.SortedFunc(maps.Keys(count), func(p, q *data.NpcTemplate) int {
		return int(count[q]-count[p])*1000 + int(p.NpcID-q.NpcID)%1000
	})
	if peers = peers[:min(len(peers), peersMost)]; len(peers) == 0 {
		peers = []*data.NpcTemplate{{Level: int16(b.level), STR: int16(10 + b.level/2)}}
	}
	b.peers, b.peersAt = peers, b.level
	return peers
}

// refits 是換上這件裝備之後可能的整套穿法；戒指可以換掉任何一個，換不了時是空的。
func (b *companion) refits(info *data.ItemInfo, enchant int) [][]bagItem {
	slot := slotOf(info)
	twoHanded := slot == world.SlotWeapon && world.IsTwoHanded(info.Type)
	rest, same, guarded := []bagItem{{info: info, enchant: enchant}}, []bagItem(nil), false
	for _, it := range b.worn() {
		switch other := slotOf(it.info); {
		case other == slot:
			same = append(same, it)
			continue
		case slot == world.SlotGuarder && other == world.SlotShield || slot == world.SlotShield && other == world.SlotGuarder:
			return nil // 盾牌與臂甲只能擇一
		case slot == world.SlotShield && other == world.SlotWeapon && world.IsTwoHanded(it.info.Type):
			return nil // 要不要改拿單手武器，由換武器的時候決定
		case twoHanded && other == world.SlotShield:
			if it.gift {
				return nil
			}
			continue // 伺服器會自動把盾牌收起來
		case other == world.SlotShield || other == world.SlotGuarder:
			guarded = true
		}
		rest = append(rest, it)
	}
	if slot == world.SlotWeapon && !twoHanded && !guarded {
		if spare, ok := b.spareShield(); ok { // 改拿單手武器就能再拿盾牌
			rest = append(rest, spare)
		}
	}
	room := 1
	if slot == world.SlotRing1 {
		room = 2
	}
	if len(same) < room {
		return [][]bagItem{append(rest, same...)}
	}
	var sets [][]bagItem
	for i, it := range same {
		if !it.gift { // 主人給的不換掉
			sets = append(sets, slices.Concat(rest, same[:i], same[i+1:]))
		}
	}
	return sets
}

// spareShield 是收在背包裡最好的盾牌。
func (b *companion) spareShield() (best bagItem, ok bool) {
	for _, it := range b.bag {
		if it.equipped || it.info == nil || it.info.Category != data.CategoryArmor || slotOf(it.info) != world.SlotShield || !usable(it.info, b.class, b.level) {
			continue
		}
		if !ok || score(it.info, it.enchant) > score(best.info, best.enchant) {
			best, ok = it, true
		}
	}
	return best, ok
}

// gain 是換上這件裝備比現在強千分之幾，不用換時是 0。打木人時只看打不打得中。
func (b *companion) gain(info *data.ItemInfo, enchant int) int {
	if info == nil || !usable(info, b.class, b.level) {
		return 0
	}
	if f := b.fitted(); b.gains == nil || f != b.fit {
		b.fit, b.gains = f, map[gearKey]int{}
	}
	key := gearKey{info.ItemID, enchant}
	if g, ok := b.gains[key]; ok {
		return g
	}
	now, best := b.prowess(b.worn(), nil), 0.0
	for _, set := range b.refits(info, enchant) {
		best = max(best, b.prowess(set, nil))
	}
	if b.drilling && info.Category == data.CategoryWeapon {
		now, best = 0.01, b.tempo(info, enchant)
		if i := b.wearing(world.SlotWeapon); i >= 0 {
			now = max(b.tempo(b.bag[i].info, b.bag[i].enchant), now)
		}
	}
	g := thousandths(now, best)
	if g > 0 && slotOf(info) == world.SlotWeapon && b.wearing(world.SlotWeapon) < 0 {
		g = max(g, worthAll) // 空手是最急的，法師也一樣
	}
	b.gains[key] = g
	return g
}

// thousandths 是 best 比 now 強千分之幾；只要有比較好就至少是 1。
func thousandths(now, best float64) int {
	const noise = 1e-6
	if now <= 0 || best <= now*(1+noise) {
		return 0
	}
	return int(math.Ceil(min(best/now-1, 100) * 1000))
}

// tuition 是學會這個魔法比現在強千分之幾；學不會或用不到時是 0。
func (b *companion) tuition(info *data.ItemInfo) int {
	s, need := b.crew.book.lesson(bagItem{info: info}, b.class)
	if s == nil || int(b.level) < need || b.knows(s) || int32(s.MpConsume) > b.maxMP {
		return 0
	}
	switch {
	case attackSpell(s):
		return thousandths(b.prowess(b.worn(), nil), b.prowess(b.worn(), s))
	case b.lessonValue(s) <= 0:
		return 0
	}
	if i := slices.Index(healSpells, s.SkillID); i >= 0 && slices.ContainsFunc(healSpells[i:], func(id int32) bool { return b.knows(b.crew.book.skills.Get(id)) }) {
		return 0 // 會更好的了
	}
	return heartening
}

// merit 是得到這樣東西比現在強千分之幾：裝備看換上之後，技能書看學會之後，強化卷軸看用掉之後。
func (b *companion) merit(info *data.ItemInfo) int {
	switch {
	case info == nil || b.owns(info):
		return 0
	case info.Category != data.CategoryEtcItem:
		return b.gain(info, 0)
	case enchants(info.ItemID):
		return b.polish(info.ItemID)
	}
	return b.tuition(info)
}

// ---------- 存錢買好東西 ----------

// stockWares 列出走得到的商人賣的所有裝備與技能書。
func (h *handbook) stockWares() {
	within := h.connected(rally.mapID)
	at := map[int32]int{}
	for _, m := range h.merchants {
		if !within[m.mapID] {
			continue
		}
		for _, item := range m.shop.SellingItems {
			info := h.items.Get(item.ItemID)
			if info == nil || item.SellingPrice <= 0 || info.Category == data.CategoryEtcItem && info.ItemType != "spellbook" && !enchants(item.ItemID) {
				continue
			}
			i, known := at[item.ItemID]
			if !known {
				i = len(h.wares)
				at[item.ItemID] = i
				h.wares = append(h.wares, ware{info: info, price: item.SellingPrice})
			}
			w := &h.wares[i]
			w.price = min(w.price, item.SellingPrice)
			if !slices.Contains(w.maps, m.mapID) {
				w.maps = append(w.maps, m.mapID)
			}
		}
	}
}

// withTax 是連稅金大約要付多少；稅率不知道，先多算三成。
func withTax(price int32) int64 { return int64(price) * 13 / 10 }

// savings 是買裝備時拿得出來的錢：扣掉要買魔法袋和留著買水的。
func (b *companion) savings() int64 {
	gold := int64(b.count(adenaID)) - pocketMoney
	if b.saving() {
		gold -= potionBagGold
	}
	return gold
}

// income 是平均每分鐘賺多少錢。
func (b *companion) income(now time.Time) float64 {
	gold := b.count(adenaID)
	if made := gold - b.goldSeen; b.goldSeen > 0 && made > 0 {
		b.goldMade += int64(made)
	}
	b.goldSeen = gold
	return (float64(b.goldMade) + guessIncome*guessMinutes) / (max(now.Sub(b.expSince).Minutes(), 0) + guessMinutes)
}

// aspire 決定要存錢買什麼：強得多的先買，但要存很久的不如先買眼前買得起的。
func (b *companion) aspire(now time.Time) {
	income := b.income(now)
	b.desire = ambition{}
	if b.crew.book == nil || !b.growing() || !b.grown() || b.founding() {
		return
	}
	best, savings := 0.0, b.savings()
	if b.endowed() { // 血盟倉庫裡有金庫的錢可以領
		savings += int64(b.crew.fund.pot(b.clan) / keepPart)
	}
	for _, w := range b.offers(now) {
		merit, least := b.merit(w.info), worthTravel
		if enchants(w.info.ItemID) { // 強化好的裝備可以一直加上去，每次只強一點點也值得
			least = worthPolish
		}
		if merit < least || now.Before(b.shunned[w.info.ItemID]) {
			continue
		}
		short := max(withTax(w.price)-savings, 0)
		if enchants(w.info.ItemID) { // 卷軸很貴，每張又只強一點：花掉的錢也算進去，讓還空著的部位先買
			short = withTax(w.price)
		}
		wait := float64(short) / income
		if value := float64(merit) / (1 + wait/patience); value > best {
			best, b.desire = value, ambition{w.info.ItemID, w.price}
		}
	}
}

// offers 是自己去得了的店賣的東西與最低價。有些店到不了，或路上的怪物太強，
// 存錢買那裡的東西只會一直存下去，連別的也不買。
func (b *companion) offers(now time.Time) []ware {
	if now.Before(b.nextOffers) {
		return b.offered
	}
	b.nextOffers = now.Add(offersEvery)
	prices := b.tagged(max(b.count(adenaID), fareBasis)/fareShare, now)
	for item, price := range b.tagged(fareMost, now) { // 很貴的東西等錢存夠了，傳送費就不算什麼
		if near, known := prices[item]; withTax(price) >= fareMost*fareShare && (!known || price < near) {
			prices[item] = price
		}
	}
	b.offered = nil
	for _, w := range b.crew.book.wares {
		if p, sold := prices[w.info.ItemID]; sold {
			w.price = p
			b.offered = append(b.offered, w)
		}
	}
	return b.offered
}

// tagged 是每次傳送最多花 fare 元時，去得了的店裡每樣東西的最低價。
func (b *companion) tagged(fare int32, now time.Time) map[int32]int32 {
	reached := b.crew.book.survey(place{b.mapID, b.at}, shopFar, func(g gate) bool {
		return g.price <= fare && now.After(b.noWay[place{g.mapID, g.at}]) && (g.toMap == silveriaMap || g.toMap == silentMap || b.suitable(g))
	})
	prices := map[int32]int32{}
	for _, m := range b.crew.book.merchants {
		i, cost := nearest(reached, m.place)
		if i < 0 || cost >= shopFar || cost > shopRange*detourRate && b.hazard(reached, i)+b.perils(m.mapID, reached[i].at, m.at) > mostPeril {
			continue
		}
		for _, item := range m.shop.SellingItems {
			if p, known := prices[item.ItemID]; !known || item.SellingPrice < p {
				prices[item.ItemID] = item.SellingPrice
			}
		}
	}
	return prices
}

// ready 判斷存的錢夠不夠買想要的東西。
func (b *companion) ready() bool {
	return b.desire.item != 0 && b.sensible(b.crew.book.items.Get(b.desire.item), b.desire.price)
}

// sensible 判斷該不該花這個錢：沒有武器這種大事先買，再來是正在存錢買的；
// 其他的東西便宜到不會拖慢存錢才買。
func (b *companion) sensible(info *data.ItemInfo, price int32) bool {
	merit := b.merit(info)
	switch cost := withTax(price); {
	case merit <= 0:
		return false
	case merit >= worthAll:
		return cost <= int64(b.count(adenaID))
	case b.founding(): // 先存錢創立血盟
		return false
	case b.desire.item == info.ItemID:
		return cost <= b.savings()
	case b.desire.item != 0 && cost*5 > withTax(b.desire.price):
		return false
	}
	return b.afford(int64(price), 5)
}

// giveUp 暫時放棄買不到的東西，先想別的。
func (b *companion) giveUp(item int32, now time.Time) {
	if b.shunned == nil {
		b.shunned = map[int32]time.Time{}
	}
	b.shunned[item] = now.Add(shunFor)
	if b.wearing(world.SlotWeapon) < 0 { // 空手不能等那麼久
		b.shunned[item] = now.Add(shunBare)
	}
	b.desire = ambition{}
}

// soldAt 判斷想要的東西是不是在這張地圖上賣。
func (b *companion) soldAt(mapID int16) bool {
	return b.desire.item != 0 && slices.ContainsFunc(b.crew.book.wares, func(w ware) bool {
		return w.info.ItemID == b.desire.item && slices.Contains(w.maps, mapID)
	})
}

// ---------- 隊友與盟友互相讓裝備 ----------

// covet 找出隊友與附近盟友用不到、自己換上去進步最多的裝備；讓給自己比賣給商店有用。
func (b *companion) covet(now time.Time) int32 {
	if b.crew.book == nil || b.mentor || !b.squadding() {
		return 0
	}
	if now.Before(b.nextCovet) {
		return b.coveted
	}
	b.nextCovet, b.coveted = now.Add(covetEvery), 0
	most := 0
	consider := func(spares []int32) {
		for _, id := range spares {
			info := b.crew.book.items.Get(id)
			if info == nil || !info.Tradeable || b.owns(info) {
				continue
			}
			if g := b.gain(info, 0); g > most || g == most && g > 0 && id < b.coveted {
				most, b.coveted = g, id
			}
		}
	}
	for _, p := range b.squad(squadStray) {
		consider(p.spares)
	}
	for _, p := range b.kin(kinNear) {
		consider(p.spares)
	}
	return b.coveted
}

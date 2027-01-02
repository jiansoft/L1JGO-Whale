package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"time"
)

// ============================================================
// 遠征：等級高了以後，村莊附近的怪物又少又弱，還要和一大群人搶。更好的地方在地下，但一個人去很容易倒下。
//
// 所以這種基地是「在村裡集合、到地下練功」：人數、職業、水和卷軸都湊齊了，整隊才一起出發；
// 過傳送點時等大家都到了再走；人少了一半或水喝完，就一起用卷軸回村裡，重新湊齊再去。
// 還沒湊齊時，先在村莊附近打。
// ============================================================

const (
	delveLeast = 4                // 幾個人以上才出發
	delveStay  = 3                // 路上或裡面剩不到幾個人就一起回去
	huntStay   = 2                // 在村莊附近練功的隊伍，隊長先離開後剩不到幾個人就不交接
	delveWater = 12               // 平均每人有幾瓶水以上才出發；太多會讓錢少的隊伍一直走不了
	delveFare  = 150              // 身上至少要有多少錢：去地下要付傳送費
	delveDry   = 5                // 在裡面平均每人剩幾瓶水以下就回去；比在村莊附近早一點，因為回程只能靠卷軸
	convoyWait = 75 * time.Second // 過了傳送點，最多等落後的人多久
	delveSteps = 500              // 從村裡走回地下大約要走幾步
	delveTry   = 20 * time.Minute // 這麼久都湊不齊，就先去別的基地
	delveCall  = 4 * time.Minute  // 東西都備齊的隊伍，回村裡集合最多花多久；比 rallyFor 久，從遠處走回來才來得及
	delveAgain = time.Minute      // 沒湊成的話，隔多久再集合一次
	fieldReach = 290              // 練功的地方和村莊在同一張地圖時，離入口幾格內都算
)

// deep 判斷這是不是「在村裡集合、到別的地方練功」的基地。
func (c camp) deep() bool { return c.field.mapID != 0 }

// open 判斷是不是要走到大陸上開闊的野外：輪到自己練的人，打得動就一個人去；怪物會叫同伴、一個人打不贏的地方不算。
// 地下的地方小，怪物要沒有人看得到才會重生，一個一個散開會把整層都看住，所以一定整隊去。
func (c camp) open() bool { return c.deep() && c.field.mapID == c.mapID && !c.pack }

// covers 判斷 at 是不是在出征的地方裡面；和村莊在同一張地圖時，離村莊比較近的不算。
func (c camp) covers(mapID int16, at point) bool {
	if c.field.mapID == c.mapID {
		return c.field.within(mapID, at, fieldReach) && c.field.at.distance(at) < c.at.distance(at)
	}
	return c.deep() && mapID == c.field.mapID
}

// hunts 判斷 at 是不是自己這一隊現在該練功的地方。
func (b *companion) hunts(mapID int16, at point, reach int32) bool {
	if b.delving {
		return camps[b.camp].covers(mapID, at)
	}
	return b.base().within(mapID, at, reach)
}

// lair 是自己這一隊現在該去的地方：出征時是地下的入口，平常是基地。
func (b *companion) lair() place {
	if b.delving {
		return camps[b.camp].field
	}
	return b.base()
}

// fronts 判斷這個職業能不能在地下走在前面：能當隊長的，或拿雙刀、鋼爪近戰的黑暗妖精。
func fronts(class int) bool { return leads(class) || class == classDarkElf }

// sortie 決定隊長現在要不要帶隊出征：在村裡湊齊了就出發，回到村裡或換了基地就重新來過。
func (b *companion) sortie(band map[string]post, now time.Time) {
	home, was := camps[b.camp], b.delving
	if !b.passed.within(b.mapID, b.at, squadStray/2) { // 一踏進去就要等，不能先看到旁邊沒有人就掉頭
		b.crossedAt = now
	}
	b.passed = place{b.mapID, b.at}
	switch {
	case !home.deep() || len(band) == 0 && !b.single():
		b.delving = false
	case len(band) == 0: // 一個人不用集合，東西備齊就走；回到村裡先補好再去
		if b.delving = was && !b.atBase(townNear) || b.complete(nil); b.delving && !was {
			b.trip = journey{}
			fmt.Printf("⛏ %s「%s」自己去%s\n", now.Format(time.TimeOnly), b.charName, b.crew.pitName(b.camp))
		}
	case b.delving:
		b.delving = !(b.atBase(townNear) && now.Before(b.rallyBy))
	case b.atBase(townNear) && !now.Before(b.rallyBy):
		packed := b.packed(band)
		if !b.complete(packed) {
			return
		}
		for who := range band {
			if _, comes := packed[who]; !comes {
				delete(band, who)
				b.crew.release(who)
			}
		}
		b.delving, b.trip, b.crossedAt = true, journey{}, now
		fmt.Printf("⛏ %s「%s」帶 %d 人去%s\n", now.Format(time.TimeOnly), b.charName, len(band), b.crew.pitName(b.camp))
	}
	b.logTrek(was, now)
}

// packed 是準備好可以出發的隊員：在旁邊、等級夠、有回村的卷軸、付得起傳送費、不是殘血。
func (b *companion) packed(band map[string]post) map[string]post {
	here := map[string]post{}
	for who, p := range band {
		if p.mapID == b.mapID && b.at.distance(p.at) <= townNear && camps[b.camp].keeps(p.level) && camps[b.camp].suits(p) && p.scroll && p.stock[adenaID] >= delveFare && p.hp >= 50 {
			here[who] = p
		}
	}
	return here
}

// complete 判斷準備好的人湊不湊得成一隊：人數、職業，還有大家的水。
func (b *companion) complete(packed map[string]post) bool {
	water, need := b.potions(), int32(len(packed)+1)*cmp.Or(camps[b.camp].water, delveWater)
	for _, p := range packed {
		water += p.water
	}
	if len(packed) == 0 {
		need = b.ration()
	}
	return b.homeScroll() != 0 && b.count(adenaID) >= delveFare && b.hp*10 >= b.maxHP*7 && b.balanced(packed) && water >= need
}

// stocked 判斷大家的錢、卷軸和水夠不夠出發；水可以回村裡再買。還不夠的先在附近打怪存錢。
func (b *companion) stocked(band map[string]post) bool {
	water, ready := b.potions()+b.refill(), b.townScroll() != 0 && b.count(adenaID) >= delveFare
	for _, p := range band {
		water += p.water + p.refill
		ready = ready && p.stock[adenaID] >= delveFare
	}
	return ready && water >= int32(len(band)+1)*cmp.Or(camps[b.camp].water, delveWater)
}

// balanced 判斷人數、職業與等級夠不夠去地下：要有人走在前面。
// 不用等會補血的人：正式伺服器上有沒有補師，每個人賺的一樣多，只是多喝一點水；等的話五分之一的高手都在村裡空等。
func (b *companion) balanced(band map[string]post) bool {
	home := camps[b.camp]
	people, front := 1, fronts(b.class)
	if !home.deep() || !home.keeps(b.level) {
		return false
	}
	if len(band) == 0 {
		return b.single()
	}
	for _, p := range band {
		if home.keeps(p.level) {
			people++
			front = front || fronts(p.class)
		}
	}
	least := delveLeast
	if !b.mentor {
		least = max(least, home.least)
	}
	return people >= least && front
}

// convoy 判斷隊長是不是該等：剛過傳送點後面的人還沒到，或是有人在路上打怪落後太遠。people 是跟著的人裡面到了的。
func (b *companion) convoy(people, all int, now time.Time) bool {
	if b.delving && people >= all {
		b.crossedAt = now
	}
	return b.delving && now.Sub(b.crossedAt) < convoyWait && people < all
}

// single 判斷是不是自己一個人去就好：輪到自己練，要去的地方一個人也應付得來。
func (b *companion) single() bool { return b.lone && camps[b.camp].open() && b.squadding() }

// parchedAlone 判斷是不是一個人出征、水快喝完了，該回村裡補。
func (b *companion) parchedAlone() bool {
	return b.delving && b.potions() <= delveDry && b.worthRestock(nil)
}

// thinned 判斷出征的隊伍是不是剩太少人，該一起回去了。people 是還在一起的人，包括自己。
func (b *companion) thinned(people int) bool { return b.delving && people < delveStay }

// afield 判斷是不是出征在外，還沒回到村裡。一個人用卷軸回到別的村莊的不算，先在那裡補給好再回去。
func (b *companion) afield() bool {
	return b.delving && !b.atBase(townNear) && !(b.inTown() && b.squadHelp(squadSoon) == 0)
}

// marooned 判斷是不是一個人留在地下：隊伍散了，先用卷軸回村裡，不要一個人走出去。
// 地面上的出征地點有別人路過，只看自己是不是去那裡的。
func (b *companion) marooned() bool {
	return b.squadding() && !b.delving && slices.ContainsFunc(camps, func(c camp) bool {
		return c.covers(b.mapID, b.at) && (c.field.mapID != c.mapID || c.place == b.base() && camps[b.camp].field == c.field)
	})
}

// keepPace 讓隊員記得現在是不是在出征；隊長換人時，接手的人才知道要去哪裡。
func (b *companion) keepPace(captain post) { b.delving = captain.delving && captain.camp == b.camp }

// bequeath 讓要一個人離開的隊長（用卷軸脫身，或倒下了）把隊伍交給還在原地的人，剩下的人繼續練功。
// 以前隊長先回到村裡，發現旁邊沒有人就叫大家都回去；留下的四個人其實都好好的，白走了好幾分鐘的路。
// 本來就要一起回村裡、剩不到幾個人，或沒有人有水又能走在前面時不交，大家照舊跟著回去。呼叫端要持有 mu。
func (c *crew) bequeath(name string, now time.Time) {
	me, least := c.posts[name], delveStay
	if !me.delving {
		if me.homing || camps[me.camp].within(me.mapID, me.at, townNear) {
			return
		}
		least = huntStay
	}
	heir, best, most, stay := "", 0, int32(0), 0
	for who := range c.bands[name] {
		p := c.posts[who]
		if !c.able(who, now) || p.mapID != me.mapID || p.at.distance(me.at) > squadStray {
			continue
		}
		stay++
		fit := p.front(delveDry)
		if p.hp < 50 || p.water < delveDry || !fronts(p.class) {
			continue
		}
		if fit > best || heir != "" && fit == best && cmp.Or(cmp.Compare(p.water, most), cmp.Compare(heir, who)) > 0 {
			heir, best, most = who, fit, p.water
		}
	}
	if heir == "" || stay < least {
		return
	}
	c.part(heir)
	for who := range c.bands[name] {
		c.follow(who, heir, now)
	}
	c.relay(name, heir)
	if me.delving {
		fmt.Printf("⛏ %s「%s」先離開，剩下 %d 個人由「%s」帶著繼續（血 %d%%、水 %d）\n", now.Format(time.TimeOnly), name, stay, heir, me.hp, me.water)
	}
}

// ---------- 分配 ----------

// missed 判斷隊伍已經到了地下，自己卻還在村裡（倒下了，或沒跟上）：不要一個人走過去，留下來跟別的隊伍。
// 有些地方找傳送師一步就到，隊長先進去時大家還在排隊，所以等一陣子才算。呼叫端要持有 mu。
func (c *crew) missed(name, captain string, now time.Time) bool {
	me, lead := c.posts[name], c.posts[captain]
	home := camps[lead.camp]
	return lead.delving && now.Sub(lead.crossed) >= convoyWait && home.covers(lead.mapID, lead.at) && home.within(me.mapID, me.at, townNear)
}

// merge 讓湊不齊人數的隊伍併進同一個基地人比較多的隊伍，回傳新的隊長；不用併時是空的。原本的隊員自己再去找位子。呼叫端要持有 mu。
func (c *crew) merge(name string, now time.Time) string {
	me := c.posts[name]
	home := camps[me.camp]
	if !home.deep() || me.delving || c.following(name, now)+1 >= max(delveLeast, home.least) {
		return ""
	}
	lead := c.captainFor(name, now)
	if lead == "" {
		return ""
	}
	for who := range c.bands[name] {
		c.part(who)
	}
	c.follow(name, lead, now)
	return lead
}

// out 記下 name 正在出征。呼叫端要持有 mu。
func (c *crew) out(name string, now time.Time) {
	if c.sorties == nil {
		c.sorties = map[string]time.Time{}
	}
	c.sorties[name] = now
}

// pitOrder 是地下的基地，怪物強的在前面。
var pitOrder = func() []int {
	var pits []int
	for i, k := range camps {
		if k.deep() {
			pits = append(pits, i)
		}
	}
	slices.SortFunc(pits, func(i, j int) int { return cmp.Or(cmp.Compare(camps[j].from, camps[i].from), j-i) })
	return pits
}()

const pitClimb = 4 // 已經有地下的基地時，要難幾級以上的地方才換

// pit 替等級夠的人挑一個地下的基地，先去最空的，到處都有人；一樣空時去越深的。不用換或沒有位子時是 -1。
// 他多半帶著等級低的人，或跟著他們，整隊去不了，所以自己離隊去和差不多強的人集合。呼叫端要持有 mu。
// 高手只有住在大陸村外、大洞穴那些地方又打不動的才出征，而且只去高手的出征地點。
func (c *crew) pit(name string, me post, now time.Time) int {
	home, had := c.lodgings[name]
	if had && now.Sub(home.since) < campStay || me.founding || me.desk != 0 || !now.After(c.idled[name]) {
		return -1
	}
	if me.level >= strongFrom && (!had || camps[home.camp].mapID != rally.mapID || abroad(me)) {
		return -1
	}
	if me.mapID == camps[islandCamp].mapID && seafarer(me.level, me.class) { // 島上的經驗比較多，不用特地搭船去
		return -1
	}
	if had && camps[home.camp].deep() && !camps[home.camp].within(me.mapID, me.at, townNear) { // 回到村裡再換
		return -1
	}
	lowest, lodged := byte(0), c.count(now).lodged
	if had && camps[home.camp].deep() && camps[home.camp].takes(me.level) && camps[home.camp].suits(me) && !c.crammed(name, home.camp, lodged) {
		lowest = camps[home.camp].from + pitClimb
	}
	full := func(i int) float64 {
		switch n := lodged[i]; {
		case camps[i].prime:
			return -2
		case n > 0 && n <= squadMost: // 先湊滿一隊再開新的地方，不然強的人散在各處，每個地方都湊不齊
			return -1
		}
		return float64(lodged[i]) / float64(c.seats.at(i))
	}
	best := -1
	for _, i := range pitOrder {
		k := camps[i]
		if k.from < lowest || me.level >= strongFrom && k.from < strongFrom || !k.takes(me.level) || !k.suits(me) || !k.reaches(me.mapID) || lodged[i] >= c.seats.at(i) || c.graves.shuns(i, now) || k.penniless(me) {
			continue
		}
		if best < 0 || full(i) < full(best) {
			best = i
		}
	}
	return best
}

// dawdled 判斷 name 這一隊在地下的基地待了很久都湊不齊；是的話一陣子內不再排他去。呼叫端要持有 mu。
func (c *crew) dawdled(name string, home lodging, now time.Time) bool {
	if now.Sub(home.since) < delveTry || now.Sub(c.sorties[name]) < delveTry {
		return false
	}
	if c.idled == nil {
		c.idled = map[string]time.Time{}
	}
	c.idled[name] = now.Add(2 * campStay)
	return true
}

// release 讓 who 離開隊伍，去找別的隊長。
func (c *crew) release(who string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.part(who)
}

// headless 判斷 captain 這一隊是不是還沒有人能走在前面。呼叫端要持有 mu。
func (c *crew) headless(captain string) bool {
	if fronts(c.posts[captain].class) {
		return false
	}
	for who := range c.bands[captain] {
		if fronts(c.posts[who].class) {
			return false
		}
	}
	return true
}

// surplus 判斷要去地下的隊伍滿了卻沒有人能走在前面，該由 name 讓出位子。呼叫端要持有 mu。
func (c *crew) surplus(name, captain string) bool {
	lead, band := c.posts[captain], c.bands[captain]
	if lead.mentor || lead.delving || !camps[lead.camp].deep() || len(band) < squadMost || !c.headless(captain) {
		return false
	}
	return slices.Max(slices.Collect(maps.Keys(band))) == name
}

// abroad 判斷大陸以外有沒有高手打得動、也去得了的地方：遺忘之島、大洞穴、要塞。
func abroad(me post) bool {
	return slices.ContainsFunc(camps, func(k camp) bool {
		return !k.deep() && k.from >= strongFrom && k.mapID != rally.mapID && k.takes(me.level) && k.suits(me) && k.reaches(me.mapID)
	})
}

// penniless 判斷 p 付不付得起去那裡的傳送費；整隊會因為一個人沒錢而走不了。還沒點過東西的先當作付得起。
func (c camp) penniless(p post) bool {
	return c.deep() && p.stock != nil && p.stock[adenaID] < delveFare
}

// seated 判斷 me 能不能加入 captain 要帶去地下的隊伍：已經出發的不等人，付不起傳送費的不收；還沒有人能走在前面時，最後的位子留給能的人。呼叫端要持有 mu。
func (c *crew) seated(captain string, me post) bool {
	lead := c.posts[captain]
	if lead.delving || !camps[lead.camp].suits(me) || camps[lead.camp].penniless(me) {
		return false
	}
	return !camps[lead.camp].deep() || len(c.bands[captain]) < squadMost-1 || fronts(me.class) || !c.headless(captain)
}

// delveNote 是近況裡的說明；不是在出征時是空的。
func (b *companion) delveNote() string {
	if !b.delving {
		return ""
	}
	return fmt.Sprintf("｜出征圖%d", camps[b.camp].field.mapID)
}

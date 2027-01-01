package main

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/combat"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/expcalc"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ============================================================
// 新手階段：找新手導師、打木人練到 5 級、領裝備，再去找主人。
// 打中木人一下只給 1 點經驗，和傷害無關，所以力量低的法師與幻術師打不快，
// 他們改在新手導師附近打怪，血或魔力不夠就回去免費補滿。
// ============================================================

const (
	tutorNPC   = 81255 // 新手導師：每次對話都補滿血魔並加速，1 級時直接升到 2 級
	trainerNPC = 81256 // 修練場管理員：送兩次升級，5 級以後送整套防具與藥水
	guideNPC   = 81257 // 旅人諮詢員：各村莊都有，免費補齊防具、斗篷與箭，藥水便宜賣

	tutorBelow = 13 // 新手導師與管理員只幫幾級以下的人
	guideBelow = 46

	valleyScrollID = 42099 // 指定傳送卷軸(隱藏之谷)
	valleyScrollTo = 12    // 幾級以下才能用這張卷軸

	// 名稱與圖示都和上面那張一樣，但會去別的地方；新手導師與管理員給的都不是這張
	oldValleyScrollID = 40101

	uniformTries = 3 // 領裝備要先對話，任務進度不對時多試幾次

	fastEnough  = 0.35             // 每秒打中木人幾下以上才值得打
	barely      = 0.05             // 再慢就連打不到怪時也不打
	famine      = 90 * time.Second // 這麼久沒有經驗，就當作附近沒有怪可以打
	plodFor     = 8 * time.Minute
	treatWithin = 40 * time.Second // 走幾秒以內到得了新手導師，就去那裡補
)

const (
	whyLearn = "去找新手導師"
	whyDrill = "去打木人"
	whyTreat = "去補血"
	whyGift  = "去領裝備"
)

// helperNPCs 是會免費幫忙的 NPC。
var helperNPCs = []int32{tutorNPC, trainerNPC, guideNPC}

// stand 是一個 NPC 站的地方。
type stand struct {
	nameID string
	place
}

// schooling 記下這次上線做過哪些新手階段的事。伺服器不會告訴客戶端任務進度，所以只能試試看。
type schooling struct {
	tutored  int  // 找過幾次新手導師
	coached  int  // 4 級時找過幾次修練場管理員
	outfits  int  // 5 級以後去領過幾次裝備
	drilling bool // 正在打木人
	dummy    int32
	noDummy  time.Time // 這個時間之前不再找木人
	plodTill time.Time // 到什麼時候以前，打得慢也打木人
	earnedAt time.Time // 最近一次得到經驗
}

// onOwn 判斷現在做的事是自己決定的，不是主人交代的。
func (b *companion) onOwn() bool {
	return !b.leading && b.trip.why != whyOrder && b.errand.item == 0 && (b.mode == modeFree || b.mode == modeFollow && b.willing)
}

// studying 判斷是不是還在新手階段，要先練到 5 級再去找主人；主人親口叫過來的就聽他的。
func (b *companion) studying() bool {
	return b.crew.book != nil && b.level > 0 && b.level < leaveLevel && b.onOwn()
}

// uniform 是修練場管理員送的整套防具。
var uniform = []int32{20028, 20126, 20173, 20206, 20232}

// unequipped 判斷是不是人還在新手村、還沒領裝備。
func (b *companion) unequipped() bool {
	if b.growing() && b.crew.cfg.goal >= tutorBelow {
		return b.graduating() // 裝備晚一點再一起領
	}
	return b.crew.book != nil && b.mapID == beginnerMap && b.level >= leaveLevel && b.level < tutorBelow && b.outfits < uniformTries && b.onOwn() &&
		slices.ContainsFunc(uniform, func(id int32) bool { return b.count(id) == 0 })
}

// enterValley 用指定卷軸去新手村；用不了的時候是 nil。
func (b *companion) enterValley(now time.Time) *packet.Writer {
	scroll := b.find(valleyScrollID)
	if scroll == 0 || b.mapID == beginnerMap || b.level > valleyScrollTo || now.Before(b.nextHome) || !b.mayEscape() {
		return nil
	}
	b.nextHome = now.Add(homeEvery)
	return useItem(scroll)
}

// school 走完新手階段的下一步；ok 是 false 代表已經畢業，或是照平常練功就好。
func (b *companion) school(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	b.drilling = false
	b.plod(now)
	if !b.studying() && !b.unequipped() {
		return nil, 0, false
	}
	if b.target != 0 || len(b.attackers(now)) > 0 {
		if pkt, wait, ok = b.fight(now); ok {
			return pkt, wait, true
		}
	}
	if b.mapID != beginnerMap {
		if pkt := b.enterValley(now); pkt != nil {
			return pkt, 2 * time.Second, true
		}
		if b.studying() && b.drills(now) {
			return b.drill(now)
		}
		return nil, 0, false
	}
	switch {
	case b.tutored == 0:
		return b.lesson(tutorNPC, "", &b.tutored, now)
	case b.level == leaveLevel-1 && b.coached == 0: // 送的經驗是升下一級要的量，越晚領越多
		return b.lesson(trainerNPC, "", &b.coached, now)
	case b.level >= leaveLevel:
		return b.lesson(trainerNPC, "a", &b.outfits, now)
	case b.drills(now):
		return b.drill(now)
	}
	return nil, 0, false
}

// lesson 去找某種 NPC 說話，action 是說完話之後要按的按鈕；times 記下找過幾次。
func (b *companion) lesson(npc int32, action string, times *int, now time.Time) (*packet.Writer, time.Duration, bool) {
	id, pkt, wait, ok := b.visit(npc, whyLearn, now)
	switch {
	case !ok:
		*times = uniformTries // 走不到就算了
		return nil, 0, false
	case id == 0:
		return pkt, wait, true
	}
	*times++
	b.expSince = time.Time{} // 送的經驗不算練功的速度
	if action != "" {
		b.later(1200*time.Millisecond, npcAction(id, action))
	}
	return talkTo(id), 2500 * time.Millisecond, true
}

// visit 走到這張地圖上最近的某種 NPC 旁邊；站到旁邊時 id 是他的物件編號，其他時候照 pkt 與 wait 走。
// ok 是 false 代表沒有這種 NPC，或是走不到。
func (b *companion) visit(npc int32, why string, now time.Time) (id int32, pkt *packet.Writer, wait time.Duration, ok bool) {
	at, found := b.standNear(npc, now)
	if !found {
		return 0, nil, 0, false
	}
	if b.at.distance(b.whereis(at.nameID, at.at)) > dealRange {
		if b.trip.why != why || b.trip.place != at.place {
			if b.trip, found = b.tripTo(at.place, dealRange-1, why, now); !found {
				b.noWay[at.place] = now.Add(noWayFor)
				return 0, nil, thinkEvery, true
			}
			b.trip.who = at.nameID
		}
		pkt, wait, _ = b.travel(now)
		return 0, pkt, max(wait, thinkEvery/3), true
	}
	if b.trip.why == why {
		b.trip = journey{}
	}
	if id = b.npcNear(at.nameID); id == 0 { // 應該在這裡卻沒看到，換下一個
		b.noWay[at.place] = now.Add(noWayFor)
	}
	return id, nil, thinkEvery, true
}

// standNear 是這張地圖上離自己最近的某種 NPC。
func (b *companion) standNear(npc int32, now time.Time) (best stand, ok bool) {
	for _, s := range b.crew.book.helpers[npc] {
		if s.mapID == b.mapID && now.After(b.noWay[s.place]) && (!ok || b.at.distance(s.at) < b.at.distance(best.at)) {
			best, ok = s, true
		}
	}
	return best, ok
}

// talkTo 是點擊 NPC 的封包。
func talkTo(id int32) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_DIALOG)
	w.WriteD(id)
	return w
}

// npcAction 是按下對話視窗裡的按鈕。
func npcAction(id int32, action string) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_HACTION)
	w.WriteD(id)
	w.WriteS(action)
	return w
}

// mayEscape 判斷這張地圖能不能用傳送卷軸離開。
func (b *companion) mayEscape() bool {
	info := b.crew.maps.GetInfo(b.mapID)
	return info != nil && info.Escapable
}

// ---------- 打木人 ----------

// tempo 是拿這把武器打木人，沒有加速時平均每秒打中幾下。
func (b *companion) tempo(info *data.ItemInfo, enchant int) float64 {
	key := strikeKey{weapon: info.ItemID, enchant: int16(enchant), str: int16(b.str), dex: int16(b.dex), level: b.level}
	shared := batterKey{key, int8(b.class)}
	if v, ok := b.crew.rates.load(shared); ok {
		return v
	}
	const rolls = 300
	strike := combat.PlayerStrike{
		Class: b.class, Level: int(b.level), STR: b.str, DEX: b.dex, Ranged: info.Type == "bow",
		Hit: info.HitMod + enchant/2, WeaponBonus: info.DmgMod + enchant, WeaponDice: info.DmgSmall,
	}
	hits := 0
	for range rolls {
		if strike.Attack().Damage > 0 {
			hits++
		}
	}
	v := float64(hits) / rolls / b.swing(info).Seconds()
	b.crew.rates.store(shared, v)
	return v
}

// swing 是拿這把武器攻擊一次的時間，不算加速。
func (b *companion) swing(info *data.ItemInfo) time.Duration {
	ms := 0
	if b.crew.sprites != nil {
		ms = b.crew.sprites.GetAttackSpeed(int(b.gfx), int(world.WeaponVisualID(info.Type))+1)
	}
	if ms <= 0 {
		ms = 1000
	}
	return time.Duration(ms) * time.Millisecond
}

// pace 是用身上最合適的武器打木人，平均每秒打中幾下。
func (b *companion) pace() float64 {
	best := 0.0
	for _, it := range b.bag {
		if it.info != nil && it.info.Category == data.CategoryWeapon && usable(it.info, b.class, b.level) {
			best = max(best, b.tempo(it.info, it.enchant))
		}
	}
	if b.haste == 1 {
		best /= 0.75
	}
	return best
}

// drills 判斷現在適不適合打木人升級。
func (b *companion) drills(now time.Time) bool {
	pace := b.pace()
	return now.After(b.noDummy) && (pace >= fastEnough || pace >= barely && now.Before(b.plodTill))
}

// plod 讓打木人很慢的職業，在怪物都被別人打光、很久沒有經驗時也去打木人，過一陣子再出來找怪。
func (b *companion) plod(now time.Time) {
	if b.studying() && !b.earnedAt.IsZero() && now.Sub(b.earnedAt) > famine {
		b.plodTill, b.earnedAt = now.Add(plodFor), now
	}
}

// drill 走到木人旁邊一直打，不會受傷；ok 是 false 代表找不到木人。
func (b *companion) drill(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	b.drilling = true
	if id := b.pickDummy(now); id != 0 {
		if b.trip.why == whyDrill {
			b.trip, b.expSince = journey{}, time.Time{} // 走路的時間不算
		}
		at := b.actors[id].at
		if b.at.distance(at) > 1 {
			if pkt, wait, ok = b.walk(at, 1); !ok {
				b.skip[id] = now.Add(time.Minute) // 圍滿人了，換一個
			}
			return pkt, max(wait, thinkEvery/3), true
		}
		if now.Before(b.nextAttack) {
			b.chat(now)
			return nil, b.nextAttack.Sub(now), true
		}
		return b.strikeAt(id, at, false), thinkEvery / 3, true
	}
	if b.trip.why != whyDrill {
		reached := b.survey(farthest, now)
		best, from, bestCost := place{}, -1, math.Inf(1)
		for _, at := range b.crew.book.dummies {
			if i, cost := nearest(reached, at); i >= 0 && cost < bestCost && now.After(b.noWay[at]) && b.hazard(reached, i) <= mostPeril {
				best, from, bestCost = at, i, cost
			}
		}
		if from < 0 {
			b.drilling, b.noDummy = false, now.Add(noWayFor)
			return nil, 0, false
		}
		b.trip = b.tripFrom(reached, from, bestCost, best, 4, whyDrill, now)
	}
	pkt, wait, _ = b.travel(now)
	return pkt, max(wait, thinkEvery/3), true
}

// besieged 判斷 at 旁邊能站的地方是不是都站了人，擠不進去。
func (b *companion) besieged(at point, taken map[point]bool) bool {
	for h := range byte(8) {
		if to := at.step(h); !taken[to] && b.crew.maps.IsPassableIgnoreOccupant(b.mapID, at.x, at.y, int(h)) {
			return false
		}
	}
	return true
}

// pickDummy 挑一個木人：原本那個還打得到就繼續打，不然找近又沒什麼人在打的；看不到木人時是 0。
// 旁邊站滿的先不考慮，不然每次都要把整塊地圖找一遍才知道走不過去。
func (b *companion) pickDummy(now time.Time) int32 {
	if a := b.actors[b.dummy]; a.dummy && b.at.distance(a.at) <= 1 {
		return b.dummy
	}
	const crowd = 6 // 旁邊每有一個人，相當於遠幾格
	b.dummy = 0
	bestCost := int32(math.MaxInt32)
	var taken map[point]bool
	for id, a := range b.actors {
		if !a.dummy || now.Before(b.skip[id]) {
			continue
		}
		if taken == nil {
			taken = b.occupied()
		}
		if b.at.distance(a.at) > 1 && b.besieged(a.at, taken) {
			b.skip[id] = now.Add(time.Minute)
			continue
		}
		cost := b.at.distance(a.at)
		for _, p := range b.actors {
			if p.player && p.at.distance(a.at) <= 1 {
				cost += crowd
			}
		}
		if cost < bestCost || cost == bestCost && id < b.dummy {
			b.dummy, bestCost = id, cost
		}
	}
	return b.dummy
}

// ---------- 免費治療 ----------

// roundTrip 是從 at 走去新手導師再回來要幾秒；他不幫忙或這張地圖沒有時是正無限大。
func (b *companion) roundTrip(at place) float64 {
	best := math.Inf(1)
	if b.crew.book == nil || b.level >= tutorBelow {
		return best
	}
	for _, s := range b.crew.book.helpers[tutorNPC] {
		if s.mapID == at.mapID {
			best = min(best, 2*float64(at.at.distance(s.at))*detourRate*b.stepEvery().Seconds()+3)
		}
	}
	return best
}

// nursed 判斷新手導師是不是就在附近，隨時可以回去補滿。
func (b *companion) nursed() bool {
	return b.roundTrip(place{b.mapID, b.at})/2 <= treatWithin.Seconds()
}

// treat 血或魔力不夠時，回新手導師那裡免費補滿；ok 是 false 代表不需要或太遠。
func (b *companion) treat(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	drained := b.casts() && (b.bestAttack() == nil || b.mp*4 < b.maxMP) // 魔力只夠再放一兩次時，打不倒任何怪物
	hurt := b.hp*10 < b.maxHP*6 && !b.selfHealing()
	if !hurt && !drained && !b.sluggish(now) || !b.nursed() {
		if b.trip.why == whyTreat {
			b.trip = journey{}
		}
		return nil, 0, false
	}
	id, pkt, wait, ok := b.visit(tutorNPC, whyTreat, now)
	if id != 0 {
		b.nextTonic = now.Add(tonicEvery)
		return talkTo(id), time.Second, true
	}
	return pkt, wait, ok
}

const tonicEvery = 3 * time.Minute // 找過新手導師還是沒有加速時，隔多久再試

// sluggish 判斷要不要為了加速去找新手導師：走路與攻擊都快三分之一，一次二十幾分鐘，還不用錢。
func (b *companion) sluggish(now time.Time) bool {
	return b.haste == 0 && b.growing() && b.level >= leaveLevel && now.After(b.nextTonic)
}

// ---------- 旅人諮詢員 ----------

// giftGear 是旅人諮詢員免費補齊的防具。
var giftGear = append(slices.Clone(uniform), 21138)

const (
	quiverID     = 49309 // 象牙塔箭筒，打開有 1000 支箭
	ivoryWaterID = 40029 // 象牙塔治癒藥水，不能給別人
	potionBagID  = 49313 // 象牙塔魔法袋，一小時能開一個
	potionCaseID = 49314 // 象牙塔補給品卷軸，打開有 100 瓶治癒藥水

	giftArrows    = 300  // 妖精的箭少於幾支就去領
	potionBagGold = 2000 // 諮詢員賣兩個魔法袋的價錢：共兩百瓶水和十二瓶加速，一瓶不到店裡的四分之一
	caseBottles   = 100  // 打開一個有幾瓶水
	caseKeeps     = 330  // 其中四十瓶的重量：打開之後超過負重一半的要丟掉，至少留得下這麼多才划算
	savingWater   = 8    // 存錢買魔法袋時，先在店裡買幾瓶應急就好
	giftEvery     = 10 * time.Minute
	bagEvery      = 2 * time.Minute // 買不成時隔多久再試
)

// wantsBag 判斷需不需要魔法袋：諮詢員肯賣、手上沒有，而且打開之後背得動。
func (b *companion) wantsBag() bool {
	if b.crew.book == nil || b.level < leaveLevel || b.level >= guideBelow || b.count(potionBagID)+b.count(potionCaseID) > 0 {
		return false
	}
	return b.roomFor(caseKeeps - b.waterWeight()) // 打開時水差不多喝完了
}

// saving 判斷是不是在存錢買魔法袋。
func (b *companion) saving() bool { return b.squadding() && b.wantsBag() }

// affordsBag 判斷現在要不要去買魔法袋。
func (b *companion) affordsBag(now time.Time) bool {
	gold := b.count(adenaID)
	if gold < potionBagGold || now.Before(b.nextBag) || !b.wantsBag() {
		return false
	}
	return b.squadding() || gold >= potionBagGold*3/2 && b.potions() < potionsLow*2
}

// waterWeight 是身上所有治癒藥水的重量。
func (b *companion) waterWeight() int32 {
	total := int64(0)
	for _, it := range b.bag {
		if it.info != nil && it.heals > 0 {
			total += weightOf(it)
		}
	}
	return int32(total)
}

// entitled 是現在值得找旅人諮詢員做的事：要按的按鈕，沒有時是空的。
func (b *companion) entitled(now time.Time) (actions []string) {
	if b.crew.book == nil || b.level < leaveLevel || b.level >= guideBelow {
		return nil
	}
	short := b.class == classElf && b.arrows() < giftArrows
	for _, id := range giftGear {
		if info := b.crew.book.items.Get(id); info != nil && !b.owns(info) && b.gain(info, 0) > 0 {
			short = true
		}
	}
	scrolls := b.temperings()
	if armor := b.temper(ivoryArmorScrollID); armor.info != nil && armor.id == 0 { // 要強化的防具還沒有，先領一套新的
		short = short || slices.Contains(scrolls, ivoryScrolls[ivoryArmorScrollID].action) || b.count(ivoryArmorScrollID) > 0
	}
	if short && !now.Before(b.nextGift) {
		actions = append(actions, "2")
	}
	if b.affordsBag(now) {
		actions = append(actions, "6")
	}
	if !now.Before(b.nextGift) {
		actions = append(actions, scrolls...)
	}
	return actions
}

// roomFor 判斷再背這麼重會不會超過一半：超過就不會自然回血回魔。
func (b *companion) roomFor(weight int32) bool {
	return int32(b.load)+b.loadOf(weight) <= loadNoRegen-loadSlack
}

// loadOf 把道具的重量換成伺服器顯示的負重（0～242）。
func (b *companion) loadOf(weight int32) int32 {
	return weight * 242 / max(world.MaxWeight(int16(b.str), int16(b.con)), 1)
}

// welfare 去旅人諮詢員那裡領免費的防具與箭，或買便宜的藥水；limit 是願意走幾格。
func (b *companion) welfare(limit float64, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.trip.why != whyGift && now.Before(b.nextGift) && !b.affordsBag(now) {
		return nil, 0, false
	}
	actions := b.entitled(now)
	if len(actions) == 0 {
		b.nextGift = latest(b.nextGift, now.Add(shopCheck))
		return nil, 0, false
	}
	if at, found := b.standNear(guideNPC, now); found && b.at.distance(b.whereis(at.nameID, at.at)) <= dealRange {
		id, _, _, _ := b.visit(guideNPC, whyGift, now)
		b.nextGift, b.nextBag = now.Add(giftEvery), now.Add(bagEvery)
		if id == 0 {
			return nil, 0, false
		}
		for i, action := range actions[1:] {
			b.later(time.Duration(i+1)*1500*time.Millisecond, npcAction(id, action))
		}
		return npcAction(id, actions[0]), time.Duration(len(actions)) * 1500 * time.Millisecond, true
	}
	if b.trip.why != whyGift {
		if len(actions) == len(b.temperings()) { // 只是要買卷軸，不要跑太遠
			limit = min(limit, temperNear)
		}
		reached := b.outings(limit, now)
		best, from, bestCost := stand{}, -1, limit
		for _, s := range b.crew.book.helpers[guideNPC] {
			if i, cost := nearest(reached, s.place); i >= 0 && cost < bestCost && now.After(b.noWay[s.place]) {
				best, from, bestCost = s, i, cost
			}
		}
		if from < 0 {
			b.nextGift, b.nextBag = latest(b.nextGift, now.Add(shopCheck)), now.Add(shopCheck)
			return nil, 0, false
		}
		b.trip = b.tripFrom(reached, from, bestCost, best.place, dealRange-1, whyGift, now)
		b.trip.who = best.nameID
	}
	return b.travel(now)
}

// latest 是比較晚的那個時間。
func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// unpack 打開裝補給品的袋子：妖精要箭，水不多時開藥水；裡面附兩張回家的卷軸，自己練功的人沒有卷軸時也開。沒有要開的時候是 nil。
// 魔法袋打開是一張卷軸，要再開一次才有藥水。
func (b *companion) unpack(now time.Time) *packet.Writer {
	if now.Before(b.nextUnpack) {
		return nil
	}
	b.nextUnpack = now.Add(3 * time.Second)
	if quiver := b.find(quiverID); quiver != 0 && b.class == classElf && b.arrows() < 100 {
		return useItem(quiver)
	}
	if b.potions() >= potionsLow*2 && (b.townScroll() != 0 || !b.squadding()) || !b.roomFor(caseKeeps) {
		return nil
	}
	if box := b.find(potionCaseID); box != 0 {
		return useItem(box)
	}
	if bag := b.find(potionBagID); bag != 0 && !now.Before(b.nextOpen) {
		b.nextOpen = now.Add(time.Minute) // 剛開過要等一小時，隔一陣子再試
		return useItem(bag)
	}
	return nil
}

// ---------- 說明進度 ----------

// curriculum 說明新手階段在做什麼、還要多久。
func (b *companion) curriculum(now time.Time) string {
	how := "在新手導師旁邊打怪"
	if b.drilling || b.drills(now) {
		how = "在打木人"
	}
	target := expcalc.ForLevel(leaveLevel)
	if b.coached == 0 {
		target = expcalc.ForLevel(leaveLevel - 1) // 到了 4 級，管理員會送最後一級
	}
	left, speed := float64(target)-float64(b.exp), 0.0
	if spent := now.Sub(b.expSince).Seconds(); !b.expSince.IsZero() && spent > 45 {
		speed = float64(b.exp-b.expFrom) / spent
	} else if b.drilling {
		speed = b.pace()
	}
	line := fmt.Sprintf("我才 %d 級 %s", b.level, how)
	if speed > 0 && left > 0 {
		line += fmt.Sprintf(" 大概再 %d 分鐘就 %d 級", int(left/speed/60)+1, leaveLevel)
	}
	return line
}

package main

import (
	"context"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// activity 是自由活動時正在做的事。
type activity int

const (
	activityRest activity = iota
	activityHunt
	activityStroll
	activityVisit // 走去找主人或別的機器人
)

const (
	thinkEvery = 300 * time.Millisecond // 沒事做時多久想一次

	followReach = 2  // 跟到主人幾格以內就停下
	followFar   = 10 // 離主人超過幾格就先不打怪
	huntRange   = 15
	spellRange  = 8
	shootRange  = 13               // 弓箭的射程，伺服器的畫面範圍再保守一點
	spellPause  = 2 * time.Second  // 兩次魔法的間隔
	targetFor   = 40 * time.Second // 一隻怪物最多打多久
	chaseFor    = 15 * time.Second // 追這麼久還碰不到就放棄
	trekAgain   = 20 * time.Second // 要繞太遠的怪物，隔多久再看一次

	excuseAfter  = 90 * time.Second // 主人停多久之後，留一個人陪他，其他的先去附近練功
	clearRange   = 10               // 主人停下來時，在他身邊幾格內找怪打
	ownerStill   = 12 * time.Second // 主人多久沒走動算停下來
	lostPatience = 45 * time.Second // 找不到主人多久之後，先在附近打怪等他
	whisperLevel = 5                // 伺服器預設幾級才能密語
)

// live 不斷決定下一個動作並送出，直到 ctx 結束。
func (b *companion) live(ctx context.Context) {
	for sleep(ctx, b.turn(time.Now())) {
	}
}

// turn 送出一個動作，回傳多久之後再做下一個。
func (b *companion) turn(now time.Time) time.Duration {
	if pkt := b.dueTask(now); pkt != nil {
		_ = b.sendPacket(pkt) // 斷線由收封包的那一邊處理
		return thinkEvery / 2
	}
	b.mu.Lock()
	pkt, wait := b.decide(now)
	b.mu.Unlock()
	if pkt != nil {
		_ = b.sendPacket(pkt)
	}
	return wait
}

// decide 決定現在要做什麼；pkt 是 nil 代表這次不動作。呼叫端要持有 mu。
func (b *companion) decide(now time.Time) (pkt *packet.Writer, wait time.Duration) {
	if !b.entered || b.maxHP == 0 {
		return nil, thinkEvery
	}
	b.catchUp(now)
	if b.hp <= 0 {
		return b.recover(now), thinkEvery
	}
	if b.held {
		return nil, thinkEvery
	}
	b.restartAt = time.Time{}
	b.report(now)
	b.volunteer(now)
	if b.trading {
		if now.Before(b.confirmAt) {
			return nil, thinkEvery
		}
		if pkt := b.handOver(); pkt != nil {
			b.confirmAt = now.Add(time.Second)
			return pkt, thinkEvery
		}
		b.confirmAt = now.Add(3 * time.Second)
		return packet.NewWriterWithOpcode(packet.C_OPCODE_ACCEPT_XCHG), thinkEvery
	}
	if pkt := b.bailOut(now); pkt != nil {
		return pkt, 2 * time.Second
	}
	if pkt := b.takeCare(now); pkt != nil {
		return pkt, thinkEvery
	}
	if pkt, wait, ok := b.evacuate(now); ok {
		return pkt, wait
	}
	if !b.storming() {
		if pkt, wait, ok := b.shun(now); ok {
			return pkt, wait
		}
		if pkt, wait, ok := b.flee(now); ok {
			return pkt, wait
		}
	}
	if pkt, wait, ok := b.ransom(now); ok {
		return pkt, wait
	}
	if !b.storming() && b.recuperate(now) {
		return b.idle(now)
	}
	if pkt, wait, ok := b.rescue(now); ok {
		return pkt, wait
	}
	if pkt, wait, ok := b.siege(now); ok {
		return pkt, wait
	}
	if pkt, wait, ok := b.audit(now); ok {
		return pkt, wait
	}
	b.warn(now)
	if pkt := b.lookFor(now); pkt != nil {
		return pkt, thinkEvery
	}
	b.nextOrder(now)
	for _, task := range []func(time.Time) (*packet.Writer, time.Duration, bool){b.aid, b.stepAside, b.recruit, b.deliver, b.tidy, b.scavenge, b.passDown, b.resupplying, b.school} {
		if pkt, wait, ok := task(now); ok {
			return pkt, wait
		}
	}
	switch b.mode {
	case modeFollow:
		return b.follow(now)
	case modeStay:
		if now.Before(b.clearTill) && b.target == 0 {
			if id, ok := b.preyNear(b.at, clearRange, now); ok {
				b.engage(id, false)
			}
		}
		if pkt, wait, ok := b.fight(now); ok {
			return pkt, wait
		}
		return b.idle(now)
	default:
		return b.roam(now)
	}
}

// recover 倒地幾秒後回村重生。
func (b *companion) recover(now time.Time) *packet.Writer {
	if b.restartAt.IsZero() {
		b.learnDeath(now)
		b.dropPlans()
		clear(b.buffed) // 倒下後輔助魔法都會消失
		b.restartAt = now.Add(jitter(6 * time.Second))
		return nil
	}
	if now.Before(b.restartAt) {
		return nil
	}
	b.restartAt = now.Add(10 * time.Second)
	b.say(3*time.Second, pick(linesDeath))
	return packet.NewWriterWithOpcode(packet.C_OPCODE_RESTART)
}

// takeCare 處理裝備、喝水、補血與輔助魔法。
func (b *companion) takeCare(now time.Time) *packet.Writer {
	if b.weapon == 0 && now.After(b.nextArm) {
		b.nextArm = now.Add(30 * time.Second)
		if id := b.pickWeapon(); id != 0 {
			return useItem(id)
		}
	}
	if pkt := b.drink(now); pkt != nil {
		return pkt
	}
	if pkt := b.cure(now); pkt != nil {
		return pkt
	}
	if pkt := b.support(now); pkt != nil {
		b.nextSpell = now.Add(spellPause)
		return pkt
	}
	if pkt := b.boost(now); pkt != nil {
		return pkt
	}
	if pkt := b.replenish(now); pkt != nil {
		return pkt
	}
	if b.crew.book == nil {
		return nil
	}
	if pkt := b.unpack(now); pkt != nil { // 打到一半水喝完了也要馬上開
		return pkt
	}
	if pkt := b.unbox(now); pkt != nil {
		return pkt
	}
	if pkt := b.renounce(now); pkt != nil {
		return pkt
	}
	if pkt := b.eat(now); pkt != nil {
		return pkt
	}
	if now.Before(b.nextGrowth) || b.target != 0 && !b.outOfArrows() {
		return nil
	}
	b.nextGrowth = now.Add(time.Second)
	if pkt := b.uncurse(now); pkt != nil {
		return pkt
	}
	if pkt := b.style(now); pkt != nil {
		return pkt
	}
	if pkt := b.declutter(now); pkt != nil {
		return pkt
	}
	if pkt := b.unburden(now); pkt != nil {
		return pkt
	}
	if pkt := b.wear(now); pkt != nil {
		return pkt
	}
	if pkt := b.enchant(now); pkt != nil {
		return pkt
	}
	if pkt := b.readUp(now); pkt != nil {
		return pkt
	}
	return b.study(now)
}

// support 施放治癒與輔助魔法：先顧自己，再顧跟著的主人。
func (b *companion) support(now time.Time) *packet.Writer {
	if now.Before(b.nextSpell) {
		return nil
	}
	ownerID, ownerAt := int32(0), point{}
	if id, a, ok := b.ownerSight(); ok && b.at.distance(a.at) <= spellRange {
		ownerID, ownerAt = id, a.at
	}
	if heal := b.bestHeal(); heal != nil && (b.potions() <= fewWater || !b.hoarding(now)) { // 要叫盟友過來時，有水就喝水
		if b.hp*10 < b.maxHP*6 {
			return castSpell(heal.SkillID, b.id, b.at)
		}
		if ownerID != 0 && (b.ownerHP < 80 || now.Before(b.healOwner)) {
			b.healOwner = time.Time{}
			return castSpell(heal.SkillID, ownerID, ownerAt)
		}
		if id := b.patient(); id != 0 {
			return castSpell(heal.SkillID, id, b.actors[id].at)
		}
	}
	if !b.restUntil.IsZero() {
		return nil // 正在回魔，先不放輔助魔法
	}
	if pkt := b.channel(); pkt != nil {
		return pkt
	}
	if pkt := b.inspire(now); pkt != nil {
		return pkt
	}
	if pkt := b.bless(now); pkt != nil {
		return pkt
	}
	if pkt := b.buff(now, b.id, b.at); pkt != nil || ownerID == 0 {
		return pkt
	}
	return b.buff(now, ownerID, ownerAt)
}

// patient 是最需要補血的隊友，沒有時是 0。有水的會自己喝，快倒下了才補；沒水的只能靠別人補，早一點補。
func (b *companion) patient() int32 {
	worst, least := int32(0), int32(100)
	for id, a := range b.actors {
		if !a.player {
			continue
		}
		p := b.mate(a.name, spellRange)
		if p == nil || p.hp <= 0 || p.hp >= least {
			continue
		}
		if p.hp < 50 || p.water < frontDry && p.hp < 75 || b.warden && p.hp < wardHeal {
			worst, least = id, p.hp
		}
	}
	return worst
}

// pickWeapon 挑一把還沒裝備的武器：先找職業適合的新手武器，沒有就用第一把。
func (b *companion) pickWeapon() int32 {
	want := "象牙塔單手劍"
	switch b.class {
	case classWizard:
		want = "象牙塔魔杖"
	case classIllusionist:
		want = "象牙塔斧頭"
	}
	first := int32(0)
	for _, it := range b.bag {
		if it.use != 1 || it.equipped || b.banned(it) {
			continue
		}
		if strings.Contains(it.name, want) {
			return it.id
		}
		if first == 0 {
			first = it.id
		}
	}
	return first
}

// follow 跟著主人，並幫忙打他的目標。
func (b *companion) follow(now time.Time) (*packet.Writer, time.Duration) {
	if excused := b.excused(now); excused != b.offDuty {
		b.offDuty, b.trip, b.target = excused, journey{}, 0
		if excused && b.crew.claimFor("excused", 1, now, repeatGap) {
			b.tell(0, pick([]string{"你先忙 我們去附近練一下 你動了我們就回來", "你在忙嗎 我們先在附近打怪 有事叫一聲"}))
		}
	}
	if b.offDuty {
		return b.roam(now)
	}
	owner, visible := b.owner()
	if !visible {
		return b.search(now)
	}
	if b.lostSince = (time.Time{}); b.trip.why == whyOwner || b.trip.why == whyLook {
		b.trip = journey{}
	}
	d := b.at.distance(owner.at)
	if d > followReach+4 {
		if pkt := b.hasten(now); pkt != nil {
			return pkt, thinkEvery
		}
	}
	if d <= followFar && (d <= followReach || now.After(b.hurryTill)) { // 叫人過來時先過來，不管怪物
		if still := b.crew.still(now) > ownerStill; b.target == 0 && !b.peaceful(now) && (still || now.Before(b.clearTill)) {
			if id, ok := b.preyNear(owner.at, clearRange, now); ok { // 主人停下來時，順便清附近的怪
				b.engage(id, false)
			}
		}
		if pkt, wait, ok := b.fight(now); ok {
			return pkt, wait
		}
		if pkt, wait, ok := b.shopping(now, followFar); ok {
			return pkt, wait
		}
	}
	if d > followReach+2 { // 主人走開了才移動，免得他每轉身一次大家就跟著繞
		b.catching = true
	}
	if b.catching {
		if pkt, wait, ok := b.walk(b.station(owner), 0); ok {
			return pkt, wait
		}
		b.catching = false
		if d > followReach+2 {
			if pkt, wait, ok := b.walk(owner.at, followReach); ok {
				return pkt, wait
			}
		}
	}
	return b.idle(now)
}

// excused 判斷可以先離開主人去附近練功：他停了很久，而且有別人陪著他。
func (b *companion) excused(now time.Time) bool {
	c := b.crew
	if c.still(now) < excuseAfter {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if b.mode != modeFollow || now.Sub(c.ownerSeen) > 3*time.Second || c.ownerAt.mapID != b.mapID ||
		b.errand.item != 0 || now.Before(b.clearTill) {
		return false
	}
	gap := func(name string) (int32, bool) {
		p, ok := c.posts[name]
		return p.at.distance(c.ownerAt.at), ok && now.Sub(p.when) < 3*time.Second && p.mode != modeFree && p.mapID == c.ownerAt.mapID
	}
	if d, ok := gap(c.keeper); !ok || d > hearRange-4 { // 陪他的人不在了，換最近的
		best := int32(math.MaxInt32)
		for _, name := range slices.Sorted(maps.Keys(c.posts)) {
			if d, ok := gap(name); ok && d < best {
				c.keeper, best = name, d
			}
		}
	}
	return c.keeper != b.charName
}

// hasten 落後太多時喝加速藥水追上去；不用喝或沒有時是 nil。
func (b *companion) hasten(now time.Time) *packet.Writer {
	if b.haste != 0 || now.Before(b.nextBoost) {
		return nil
	}
	b.nextBoost = now.Add(20 * time.Second)
	for _, it := range b.bag {
		if strings.Contains(it.name, "加速藥水") {
			return useItem(it.id)
		}
	}
	return nil
}

// search 看不到主人時去找他：先走到他消失的地方（可能是傳送點），
// 再依隊友看到的或隊伍通報的位置去找，跨地圖也會自己搭傳送。
func (b *companion) search(now time.Time) (*packet.Writer, time.Duration) {
	if b.lostSince.IsZero() {
		b.lostSince = now
	}
	if len(b.attackers(now)) > 0 {
		if pkt, wait, ok := b.fight(now); ok {
			return pkt, wait
		}
	}
	if b.chasing {
		if pkt, wait, ok := b.walk(b.lostAt, 0); ok {
			return pkt, wait
		}
		b.chasing = false
	}
	if at, ok := b.crew.whereabouts(now); ok && b.crew.book != nil && (at.mapID != b.mapID || b.at.distance(at.at) > followReach) {
		if at.mapID == beginnerMap {
			if pkt := b.enterValley(now); pkt != nil {
				return pkt, 2 * time.Second
			}
		}
		if b.trip.why != whyOwner || b.trip.mapID != at.mapID || b.trip.at.distance(at.at) > followFar {
			found := false
			if b.trip, found = b.tripTo(at, followReach, whyOwner, now); !found && b.crew.claimFor("cut off:"+b.charName, 1, now, 5*time.Minute) {
				b.tell(time.Second, b.blocked(at, now)+" 你出來的時候再叫我")
			}
		}
		if pkt, wait, ok := b.travel(now); ok {
			return pkt, wait
		}
	}
	if _, known := b.crew.whereabouts(now); !known && b.willing { // 本來就是自己跟著的，他不在就去忙自己的
		b.mode, b.willing = modeFree, false
		return b.roam(now)
	}
	if now.Sub(b.lostSince) < lostPatience {
		return b.idle(now)
	}
	if now.After(b.nextWarn) && b.level >= whisperLevel && b.crew.claimFor("where", 1, now, askAgain) {
		b.nextWarn = now.Add(askAgain)
		b.crew.asked(now)
		return whisper(b.crew.cfg.owner, pick(linesLost)), thinkEvery
	}
	if pkt, wait, ok := b.patrol(now); ok {
		return pkt, wait
	}
	return b.roam(now) // 真的找不到，先在附近打怪等他
}

// roam 自由活動：打怪、補給、換地方練功，偶爾散步、休息、找人。
func (b *companion) roam(now time.Time) (*packet.Writer, time.Duration) {
	b.waiting = false
	if pkt, wait, ok := b.unwedge(now); ok {
		return pkt, wait
	}
	if pkt, wait, ok := b.commute(now); ok {
		return pkt, wait
	}
	if pkt, wait, ok := b.fight(now); ok {
		return pkt, wait
	}
	if pkt, wait, ok := b.giveWay(now); ok {
		return pkt, wait
	}
	if b.trip.why == whyOrder { // 主人交代要去的地方，先趕路
		if pkt, wait, ok := b.travel(now); ok {
			return pkt, wait
		}
	}
	if owner, ok := b.owner(); ok && facing(owner, b.at) {
		return b.idle(now) // 主人正對著自己，可能要說話或交易，先不要走開
	}
	b.tally()
	if pkt := b.promote(now); pkt != nil {
		return pkt, thinkEvery
	}
	if pkt, wait, ok := b.treat(now); ok {
		return pkt, wait
	}
	if pkt := b.reveal(now); pkt != nil {
		return pkt, spellPause
	}
	if pkt, wait, ok := b.collect(now); ok {
		return pkt, wait
	}
	if pkt, wait, ok := b.errands(now); ok {
		return pkt, wait
	}
	if b.resting(now) {
		return b.idle(now)
	}
	if pkt, wait, ok := b.shield(now); ok {
		return pkt, wait
	}
	if id, ok := b.forage(now); ok {
		b.engage(id, false)
		return b.roam(now)
	}
	if pkt, wait, ok := b.march(now); ok {
		return pkt, wait
	}
	if pkt, wait, ok := b.seekPupils(now); ok {
		return pkt, wait
	}
	if b.scattered() && len(b.attackers(now)) == 0 && now.After(b.waitTill.Add(squadWait)) {
		b.waitTill = now.Add(squadWait)
	}
	if b.waiting = now.Before(b.waitTill) && b.scattered(); b.waiting {
		return b.idle(now)
	}
	if b.trip.why != "" && b.trip.far { // 路還很遠，先趕路
		if pkt, wait, ok := b.travel(now); ok {
			return pkt, wait
		}
	}
	if now.After(b.activeTill) {
		b.chooseActivity(now)
	}
	switch b.activity {
	case activityHunt:
		if b.peaceful(now) {
			return b.idle(now)
		}
		if id, ok := b.prey(now); ok {
			b.engage(id, false)
			return b.roam(now)
		}
		if id, ok := b.raid(now); ok {
			b.engage(id, false)
			b.raiding = true
			if b.crew.claim("raid", 1, now) {
				b.say(0, fmt.Sprintf(pick(linesRaid), b.actors[id].foe.Name))
			}
			return b.roam(now)
		}
		if pkt, wait, ok := b.travel(now); ok { // 邊走邊找怪
			return pkt, wait
		}
		if b.seekGround(now) {
			return nil, thinkEvery
		}
		b.activity, b.goal = activityStroll, b.randomGoal()
	case activityStroll, activityVisit:
		if b.at.distance(b.goal) > 1 {
			if pkt, wait, ok := b.walk(b.goal, 1); ok {
				return pkt, wait
			}
		}
		b.activeTill = now.Add(rand.N(4 * time.Second)) // 到了，站一下再想下一件事
		b.activity = activityRest
	}
	return b.idle(now)
}

// errands 去村裡辦事：領東西、存錢、補給、買賣、入盟。出征時一個人離開會讓整隊散掉，等大家一起回村再辦；分東西給旁邊的人不用離開，隨時可以。
func (b *companion) errands(now time.Time) (*packet.Writer, time.Duration, bool) {
	if pkt := b.donate(now); pkt != nil {
		return pkt, thinkEvery, true
	}
	if b.afield() {
		return nil, 0, false
	}
	if pkt, wait, ok := b.welfare(b.errandReach(now), now); ok {
		return pkt, wait, true
	}
	if pkt, wait, ok := b.reunite(now); ok {
		return pkt, wait, true
	}
	for _, task := range []func(time.Time) (*packet.Writer, time.Duration, bool){b.hail, b.bank, b.dole, b.claim, b.sponsor, b.inquire, b.reclaim, b.lyra, b.barter, b.stash} { // 先存先領，再去買東西
		if pkt, wait, ok := task(now); ok {
			return pkt, wait, true
		}
	}
	if pkt := b.resupply(now); pkt != nil {
		return pkt, 2 * time.Second, true
	}
	if pkt, wait, ok := b.shopping(now, shopRange); ok {
		return pkt, wait, true
	}
	for _, task := range []func(time.Time) (*packet.Writer, time.Duration, bool){b.goPledge, b.visitRoyal, b.host} {
		if pkt, wait, ok := task(now); ok {
			return pkt, wait, true
		}
	}
	return nil, 0, false
}

// errandReach 是為了領東西願意走幾格：自由活動時可以去別的村莊，在主人附近或正要去找他時不繞遠路。
func (b *companion) errandReach(now time.Time) float64 {
	if b.teamed() { // 跟隊伍在一起時順路才去，不要自己離隊
		return shopRange * detourRate
	}
	if _, known := b.crew.whereabouts(now); b.mode == modeFree && b.level >= leaveLevel && (!known || b.crew.free()) {
		return shopFar
	}
	return shopRange * detourRate
}

// seekGround 安排去下一個練功的地方；附近沒有適合的，或每隔一陣子，也看看別的村莊與地監。
func (b *companion) seekGround(now time.Time) bool {
	if b.crew.book == nil {
		return false
	}
	if (b.astray() || b.weaned && inValley(b.mapID) && !b.graduating()) && b.captain == "" { // 先去基地，不要一個人走過去
		trip, ok := b.tripHome(b.lair(), squadBand, whyHunt, now)
		if ok && !b.tooFar(trip, now) {
			b.trip, b.promise = trip, 0
			return true
		}
		if !ok && b.islanded() { // 大家都在找同一個傳送師，擠不過去；先在島上練功，不要站在村裡把路堵死
			b.grounded = now.Add(jitter(sailAgain))
		}
	}
	_, beside := b.owner()
	fit := !b.offDuty && b.level >= leaveLevel && b.hp*10 >= b.maxHP*8 && b.potions() > potionsLow && !beside
	far := fit && now.After(b.nextTrip)
	if far {
		b.nextTrip = now.Add(tripEvery)
	}
	trip, ok := b.huntTrip(far, now)
	if !ok && !far && !b.offDuty { // 這附近沒有適合自己的，非換地方不可
		b.nextPeek = now.Add(peekEvery)
		trip, ok = b.huntTrip(true, now)
	} else if fit && !far && now.After(b.nextPeek) { // 附近只有很差的地方時，不要一直在這裡繞
		b.nextPeek = now.Add(peekEvery)
		if better, found := b.huntTrip(true, now); found && better.score > muchBetter*trip.score {
			trip = better
		}
	}
	if !ok {
		return false
	}
	b.trip, b.promise = trip, trip.promise
	if trip.far && b.crew.claim("trip", 1, now) {
		b.say(time.Second, fmt.Sprintf(pick(linesTrip), b.crew.book.placeName(trip.place)))
	}
	return true
}

func (b *companion) chooseActivity(now time.Time) {
	b.activeTill = now.Add(20*time.Second + rand.N(40*time.Second))
	switch n := rand.IntN(20); {
	case n < 17 || b.trip.why != "" || b.growing():
		b.activity = activityHunt
		b.activeTill = now.Add(2*time.Minute + rand.N(2*time.Minute))
	case n < 18:
		b.activity, b.goal = activityStroll, b.randomGoal()
	case n < 19:
		b.activity = activityRest
		b.activeTill = now.Add(5*time.Second + rand.N(10*time.Second))
	default:
		b.activity, b.goal = activityVisit, b.friendGoal()
	}
}

func (b *companion) randomGoal() point {
	const reach = 10
	return point{b.at.x + rand.Int32N(2*reach+1) - reach, b.at.y + rand.Int32N(2*reach+1) - reach}
}

// friendGoal 找畫面內的主人或別的機器人，沒有就隨便走走。
func (b *companion) friendGoal() point {
	if owner, ok := b.owner(); ok {
		return owner.at
	}
	for _, a := range b.actors {
		if a.player && b.crew.member(a.name) != nil {
			return a.at
		}
	}
	return b.randomGoal()
}

// preyLimit 是敢打的最高等級。血量充足時才敢打比自己強的；新手村最弱的怪也有 2 級。
func (b *companion) preyLimit() byte {
	if b.hp*10 >= b.maxHP*7 {
		return b.level + 2 + b.level/5
	}
	return b.level
}

// fight 打目前的目標；沒有目標或打不到時 ok 是 false。
func (b *companion) fight(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if t := b.actors[b.target].foe; t != nil && b.crew.duds.known(t.NpcID, now) {
		b.skip[b.target], b.target = now.Add(time.Minute), 0
	}
	if b.target == 0 {
		id, found := b.nextFoe(now)
		if !found {
			return nil, 0, false
		}
		if !b.catchable(id, now) {
			b.distant[id] = now.Add(trekAgain)
			return nil, 0, false
		}
		b.engage(id, true)
	}
	enemy, seen := b.actors[b.target]
	if !seen {
		b.target = 0
		return nil, 0, false
	}
	d := b.at.distance(enemy.at)
	if enemy.hidden && d <= 1 {
		if b.lure(b.target, now) {
			return nil, thinkEvery, true
		}
		return nil, 0, false
	}
	if !enemy.hidden && d <= shootRange && now.After(b.nextSpell) && now.Before(b.targetBy) && b.seesAt(enemy.at) {
		if s := b.nuke(b.target, now); s != nil {
			b.nextSpell = now.Add(max(spellPause, time.Duration(s.ReuseDelay)*time.Millisecond))
			return castSpell(s.SkillID, b.target, enemy.at), thinkEvery, true
		}
	}
	if d <= 2 && now.Before(b.targetBy) {
		if pkt := b.embolden(enemy, now); pkt != nil {
			b.nextSpell = now.Add(spellPause)
			return pkt, thinkEvery, true
		}
	}
	shoot := !enemy.hidden && b.arrows() > 0 && b.holdsBow() && b.at.steps(enemy.at) <= shootRange && b.seesAt(enemy.at)
	if (d <= 1 || shoot) && now.Before(b.targetBy) {
		if now.Before(b.nextAttack) {
			if pkt, wait, ok := b.backstep(enemy, now); ok {
				return pkt, wait, true
			}
			return nil, b.nextAttack.Sub(now), true
		}
		if shoot {
			if pkt := b.nock(enemy.foe); pkt != nil {
				return pkt, thinkEvery, true
			}
		}
		return b.strikeAt(b.target, enemy.at, shoot), thinkEvery, true
	}
	if now.Before(b.targetBy) && now.Before(b.chaseBy) {
		if pkt, wait, ok := b.walk(enemy.at, 1); ok {
			return pkt, wait, true
		}
	}
	b.skip[b.target] = now.Add(time.Minute)
	b.target = 0
	return nil, 0, false
}

// tooLong 判斷要走 steps 步的話，會不會還沒走到就放棄了；留一點時間給會跑的怪物。
func (b *companion) tooLong(steps int) bool {
	return time.Duration(steps)*b.stepEvery() > chaseFor*4/5
}

// catchable 判斷隊友在打的怪物，自己走不走得過去；已經打過來的不用管。
func (b *companion) catchable(id int32, now time.Time) bool {
	a := b.actors[id]
	if b.crew.maps.GetInfo(b.mapID) == nil || b.at.distance(a.at) <= b.reach() && b.seesAt(a.at) || b.attackedBy(id, now) {
		return true
	}
	steps, ok := b.trek(a.at)
	return ok && !b.tooLong(steps)
}

// strikeAt 用手上的武器攻擊，並排好下一次出手的時間。
func (b *companion) strikeAt(id int32, at point, shoot bool) *packet.Writer {
	b.heading, b.nextAttack = b.at.headingTo(at), time.Now().Add(b.attackEvery())
	b.chaseBy = time.Now().Add(chaseFor)
	opcode := packet.C_OPCODE_ATTACK
	if shoot {
		opcode = packet.C_OPCODE_FAR_ATTACK
	}
	w := packet.NewWriterWithOpcode(opcode)
	w.WriteD(id)
	w.WriteH(uint16(at.x))
	w.WriteH(uint16(at.y))
	return w
}

// idle 站著：轉向面前的主人、做動作、聊天。
func (b *companion) idle(now time.Time) (*packet.Writer, time.Duration) {
	if owner, ok := b.owner(); ok && facing(owner, b.at) {
		if h := b.at.headingTo(owner.at); h != b.heading {
			b.heading = h
			w := packet.NewWriterWithOpcode(packet.C_OPCODE_CHANGE_DIRECTION)
			w.WriteC(h)
			return w, thinkEvery
		}
	}
	b.chat(now)
	if rand.IntN(200) == 0 { // 平均一分鐘一次
		return emote(emotes[rand.IntN(len(emotes))]), thinkEvery
	}
	return nil, thinkEvery
}

// facing 判斷 a 是不是站在 at 的旁邊並面向它。
func facing(a actor, at point) bool {
	return a.at != at && a.at.step(a.heading) == at
}

// stepEvery 是走一步的時間，與真的客戶端播放動作的速度相同。
func (b *companion) stepEvery() time.Duration {
	return scaled(b.crew.sprites, 640, b.haste, b.brave, func(s *data.SprTable) int { return s.GetMoveSpeed(int(b.gfx), int(b.weapon)) })
}

// attackEvery 是攻擊一次的時間。
func (b *companion) attackEvery() time.Duration {
	return scaled(b.crew.sprites, 1000, b.haste, 0, func(s *data.SprTable) int { return s.GetAttackSpeed(int(b.gfx), int(b.weapon)+1) })
}

func scaled(sprites *data.SprTable, fallback int, haste, brave byte, speed func(*data.SprTable) int) time.Duration {
	ms := fallback
	if sprites != nil {
		if v := speed(sprites); v > 0 {
			ms = v
		}
	}
	factor := 1.05 // 比理論值慢一點，不會被伺服器當成加速
	if haste == 1 {
		factor *= 0.75
	}
	switch brave {
	case 1, 4:
		factor *= 0.75
	case 3:
		factor *= 0.87
	}
	return time.Duration(float64(ms) * factor * float64(time.Millisecond))
}

func useItem(id int32) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_USE_ITEM)
	w.WriteD(id)
	return w
}

func castSpell(skill, target int32, at point) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_USE_SPELL)
	w.WriteC(byte((skill - 1) / 8))
	w.WriteC(byte((skill - 1) % 8))
	w.WriteD(target)
	w.WriteH(uint16(at.x))
	w.WriteH(uint16(at.y))
	return w
}

// emotes 是 Alt+1～4 的動作：敬禮、歡呼、挑釁、思考。
var emotes = []byte{68, 69, 67, 66}

func emote(action byte) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_ACTION)
	w.WriteC(action)
	return w
}

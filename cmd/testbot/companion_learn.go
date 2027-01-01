package main

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 從經驗學習與團隊合作：實際傷害、倒下的教訓、合力打強怪、
// 走位、回村補給，以及依現況回答主人的問題。
// ============================================================

const (
	trust       = 10 // 公式算的傷害相當於幾次實際攻擊的份量
	fearFor     = 15 * time.Minute
	dangerFor   = 10 * time.Minute
	dangerRange = 15 // 倒下的地方幾格內先不去
	raidRange   = 10 // 幾格內的隊友可以一起打強怪
	stuckAfter  = 12 * time.Second
	strideGap   = 4 * time.Second // 隔這麼久才又開始走，中間是停下來打怪、休息或等人
	homeEvery   = time.Minute     // 多久才會再用一張回家的卷軸
	fearLevels  = 2               // 被單獨一隻打倒後，要多升幾級才再去打
)

// tally 累計攻擊的次數與傷害，沒打中也算一次。
type tally struct{ swings, damage float64 }

// blend 把公式算出的每次平均傷害與實際的結果合在一起，打得越多越相信實際的。
func (t tally) blend(expected float64) float64 {
	return (expected*trust + t.damage) / (trust + t.swings)
}

func (t tally) add(damage int32) tally { return tally{t.swings + 1, t.damage + float64(damage)} }

// learnHit 記下一次實際的攻擊。
func (b *companion) learnHit(action byte, attacker, victim, damage int32) {
	if b.actors[attacker].name == b.crew.cfg.owner {
		b.ownerHits = b.ownerHits.add(damage)
	}
	if a, ok := b.actors[victim]; ok && a.monster {
		a.struck += damage
		b.actors[victim] = a
	}
	switch b.id {
	case victim:
		if t := b.actors[attacker].foe; t != nil {
			b.taken[t.NpcID] = b.taken[t.NpcID].add(damage)
		}
	case attacker:
		if t := b.actors[victim].foe; t != nil {
			b.learnStrike(t, action, damage)
		}
	}
}

// formula 是先前用公式算的這一下平均傷害，沒算過是 0。
func (b *companion) formula(key strikeKey) float64 {
	v, _ := b.crew.rates.load(batterKey{key, int8(b.class)})
	return v
}

// learnStrike 記下自己打這種怪物一下的結果。
func (b *companion) learnStrike(t *data.NpcTemplate, action byte, damage int32) {
	key, _ := b.strike(t)
	if action != actionSpell { // 魔法照公式算；混在一起會以為揮一下法杖也這麼痛，沒有魔力時去打太強的怪
		b.crew.dealt.update(batterKey{key, int8(b.class)}, func(t tally) tally { return t.add(damage) })
	}
	if damage == 0 && (action == actionSpell || b.formula(key) < 1) { // 被抵抗，或自己本來就幾乎打不傷牠，不能證明什麼
		return
	}
	if b.crew.duds.struck(t.NpcID, damage, time.Now()) {
		fmt.Printf("⚠ %s怎麼打都沒有傷害，大家先不理牠\n", t.Name)
	}
}

// confirmShot 在拿到經驗時，找出剛剛射倒的怪物。伺服器不會把血條與倒下的動作送給射箭的人，
// 只能從累計的傷害判斷；不然會對著屍體一直射，直到十秒後屍體消失。
func (b *companion) confirmShot(now time.Time) {
	if !b.holdsBow() {
		return
	}
	for id, a := range b.actors {
		if a.foe != nil && a.foughtBy == b.id && now.Sub(a.foughtAt) < 2*time.Second && a.struck*10 >= a.foe.HP*9 {
			b.seeDeath(id)
		}
	}
}

type fear struct {
	until time.Time
	level byte // 到這個等級就不怕了
}

// danger 是最近有人被圍攻的地方，等級差不多或更低的先不要去。
type danger struct {
	at    point
	until time.Time
	mapID int16
	level byte
	boss  int32 // 是頭目出沒的地方時，頭目的編號
}

// room 是要離多遠。
func (d danger) room() int32 {
	if d.boss != 0 {
		return bossLair
	}
	return dangerRange
}

func (c *crew) warnOf(d danger) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d.boss != 0 { // 頭目會走動，只留最後看到的地方
		c.dangers = slices.DeleteFunc(c.dangers, func(old danger) bool { return old.boss == d.boss && old.mapID == d.mapID })
	}
	c.dangers = append(c.dangers, d)
}

// learnDeath 在倒下時記取教訓：被一隻打倒就先不惹那種怪，被圍攻就讓大家避開那個地方。
func (b *companion) learnDeath(now time.Time) {
	b.deaths++
	b.penance.absolved = false // 又有經驗可以找回了
	b.scarred(now)
	b.buried(now)
	if e := b.exit; e.from == b.mapID && now.Before(e.until) { // 往出口的路上倒下了，回頭改走另一個出口
		b.noWay[place{e.from, e.legs[0].at}] = now.Add(noWayFor)
	}
	var killers []*data.NpcTemplate
	for id, f := range b.foes {
		if t := b.actors[id].foe; t != nil && f.mine && now.Sub(f.seen) < 2*foeMemory {
			killers = append(killers, t)
		}
	}
	if len(killers) > 0 {
		b.lastDeath = fmt.Sprintf("在%s被%s打死的", b.whereAmI(), killers[0].Name)
		if len(killers) > 1 {
			b.lastDeath = fmt.Sprintf("在%s被 %d 隻怪圍攻 有%s", b.whereAmI(), len(killers), killers[0].Name)
		}
	}
	if b.lastDeath != "" {
		b.crew.mourn(mishap{b.charName, b.lastDeath, now})
	}
	if len(killers) == 1 {
		b.fears[killers[0].NpcID] = fear{now.Add(fearFor), b.level + fearLevels}
	}
	if len(killers) > 1 {
		b.crew.warnOf(danger{mapID: b.mapID, at: b.at, until: now.Add(dangerFor), level: b.level})
	}
}

// afraid 判斷是不是剛被這種怪打倒過。
func (b *companion) afraid(t *data.NpcTemplate) bool {
	f, ok := b.fears[t.NpcID]
	return ok && b.level < f.level && time.Now().Before(f.until)
}

// dangersNear 是 at 附近最近有隊友被圍攻、level 級也不該去的地方。
func (c *crew) dangersNear(mapID int16, at point, level byte, now time.Time) []point {
	const inSight = 40
	return c.perilsOf(mapID, level, now, func(d danger) bool { return d.at.distance(at) <= inSight })
}

// perilsOf 是 level 級該避開、又符合 near 的地方。
func (c *crew) perilsOf(mapID int16, level byte, now time.Time, near func(danger) bool) []point {
	var dangers []danger
	if bd := c.glimpse(); bd != nil {
		dangers = bd.dangers
	} else {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.dangers = slices.DeleteFunc(c.dangers, func(d danger) bool { return now.After(d.until) })
		dangers = c.dangers
	}
	var spots []point
	for _, d := range dangers {
		if !now.After(d.until) && d.mapID == mapID && level <= d.level+fearLevels && near(d) {
			spots = append(spots, d.at)
		}
	}
	return spots
}

// dangerous 判斷這裡是不是最近有隊友被圍攻倒下。
func (c *crew) dangerous(mapID int16, at point, level byte, now time.Time) bool {
	return len(c.perilsOf(mapID, level, now, func(d danger) bool { return d.at.distance(at) <= d.room() })) > 0
}

// ---------- 合力打強怪 ----------

// raid 找一隻自己打不贏、但和附近隊友一起就打得贏的怪物。
func (b *companion) raid(now time.Time) (int32, bool) {
	help := 0.0 // 隊友合計的戰力，以自己為 1
	for _, p := range b.nearby(raidRange) {
		if p.hp >= 70 && !p.hunted {
			help += float64(p.level) / float64(max(b.level, 1))
		}
	}
	if help < 0.5 || len(b.attackers(now)) > 0 {
		return 0, false
	}
	best, bestExp := int32(0), int32(0)
	for id, a := range b.actors {
		if !a.monster || a.foe == nil || a.foe.Exp <= bestExp || b.crew.duds.known(a.foe.NpcID, now) || b.at.distance(a.at) > raidRange ||
			now.Before(b.skip[id]) || b.contested(id, a, now) {
			continue
		}
		if b.survives(b.gang(id, now), b.hp, help) {
			best, bestExp = id, a.foe.Exp
		}
	}
	return best, best != 0
}

// ---------- 走位 ----------

const (
	kiteEdge  = 1.4 // 怪物走一格的時間是自己的幾倍以上，才追不上邊退邊打的人
	kiteGuess = 0.5 // 還沒有實際紀錄時，當成邊退邊打仍會挨到一半的傷害
	kiteProof = 150 // 站著打該受這麼多傷害的紀錄，和猜的各信一半
)

// kiting 是全隊邊退邊打的紀錄：站著打該受多少傷害，實際受了多少。
type kiting struct{ due, lost float64 }

// share 是邊退邊打會挨到幾成的傷害；被逼到牆邊或剛好追上時還是會挨打。
func (k kiting) share() float64 {
	return min(max((kiteGuess*kiteProof+k.lost)/(kiteProof+k.due), 0.1), 1)
}

// noteKiting 記下從上次到現在，邊退邊打時少了多少血。喝水補回來的不算，所以會稍微低估。
func (b *companion) noteKiting(now time.Time) {
	lost, spent := float64(b.kiteHP-b.hp), now.Sub(b.kiteAt)
	b.kiteHP, b.kiteAt = b.hp, now
	enemy, ok := b.actors[b.target]
	if !ok || spent > fieldGap || !b.kites(enemy.foe) || len(b.attackers(now)) != 1 || !b.attackedBy(b.target, now) {
		return
	}
	b.crew.mu.Lock()
	defer b.crew.mu.Unlock()
	b.crew.kited.due += b.hurtRate(enemy.foe) * spent.Seconds()
	b.crew.kited.lost += max(lost, 0)
}

func (c *crew) kiteShare() float64 {
	if bd := c.glimpse(); bd != nil {
		return bd.kited
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.kited.share()
}

// ranged 判斷現在是不是用弓箭或攻擊魔法打怪。
func (b *companion) ranged() bool {
	return b.holdsBow() && b.arrows() > 0 || b.bestAttack() != nil && b.casts()
}

// kites 判斷能不能邊退邊打這種怪物：牠只會近戰，而且走得比自己慢很多。
func (b *companion) kites(t *data.NpcTemplate) bool {
	return t != nil && t.Ranged <= 1 && b.mode != modeStay && b.ranged() && float64(t.PassiveSpeed) >= kiteEdge*float64(b.stepEvery().Milliseconds())
}

// backstep 讓弓手與施法者在等下一次攻擊時，離近戰的怪物遠一點。追得上自己的怪物，貼身時才退一步。
func (b *companion) backstep(enemy actor, now time.Time) (*packet.Writer, time.Duration, bool) {
	step, next := b.stepEvery(), b.nextAttack
	if b.casts() {
		next = b.nextSpell
	}
	keep := int32(1)
	if b.kites(enemy.foe) {
		keep = 3
	}
	if !b.ranged() || b.mode == modeStay || b.at.distance(enemy.at) > keep || next.Sub(now) < step/2 ||
		enemy.foe == nil || enemy.foe.Ranged > 1 || int64(enemy.foe.PassiveSpeed) < step.Milliseconds() {
		return nil, 0, false
	}
	at, ok := b.roomBehind(enemy)
	if !ok {
		return nil, 0, false
	}
	return b.walk(at, 0)
}

// roomBehind 是旁邊離 enemy 比較遠、還看得到牠、後面也有路可退的格子。
func (b *companion) roomBehind(enemy actor) (point, bool) {
	taken := b.occupied()
	open := b.opening(point{}, taken)
	gap := func(at point) int32 { dx, dy := at.x-enemy.at.x, at.y-enemy.at.y; return dx*dx + dy*dy }
	best, bestScore := point{}, int32(0)
	for h := range byte(8) {
		at := b.at.step(h)
		if gap(at) <= gap(b.at) || !open(b.at, h) || !b.crew.maps.HasLineOfSight(b.mapID, at.x, at.y, enemy.at.x, enemy.at.y) {
			continue
		}
		if b.nearOthers(at) {
			continue
		}
		score := gap(at)
		for next := range byte(8) {
			if open(at, next) {
				score += 2
			}
		}
		if score > bestScore {
			best, bestScore = at, score
		}
	}
	return best, bestScore > 0
}

// nearOthers 判斷 at 旁邊有沒有別的主動怪。
func (b *companion) nearOthers(at point) bool {
	for id, a := range b.actors {
		if id != b.target && a.monster && a.foe != nil && a.foe.Agro && a.at.distance(at) <= 3 {
			return true
		}
	}
	return false
}

// station 是跟著主人時自己的位置：近戰站前面兩側，弓手與施法者站後面，不要全部擠在一起。
func (b *companion) station(owner actor) point {
	b.crew.mu.Lock()
	names := make([]string, 0, len(b.crew.members))
	for name := range b.crew.members {
		names = append(names, name)
	}
	b.crew.mu.Unlock()
	slices.Sort(names)
	i := slices.Index(names, b.charName)
	turns := []int{2, 6, 3, 5, 4} // 相對主人面向的方向
	distance := int32(2 + i/len(turns))
	if b.holdsBow() || b.casts() {
		turns, distance = []int{4, 3, 5}, 3
	}
	if b.loose {
		distance += 2
	}
	for k := range turns { // 那一格站不上去就換下一個方向
		at, turn := owner.at, turns[(max(i, 0)+k)%len(turns)]
		for range distance {
			at = at.step(byte((int(owner.heading) + turn) % 8))
		}
		if b.crew.maps.IsPassablePoint(b.mapID, at.x, at.y) {
			return at
		}
	}
	return owner.at
}

// stuck 判斷是不是走了很久都在同一個地方；停下來打怪的時間不算。
func (b *companion) stuck(now time.Time) bool {
	paused := now.Sub(b.strode) > strideGap
	b.strode = now
	if paused || b.markAt.distance(b.at) > 3 || b.marked.IsZero() || now.Sub(b.marked) > 2*stuckAfter {
		b.markAt, b.marked = b.at, now
		return false
	}
	if now.Sub(b.marked) < stuckAfter {
		return false
	}
	b.marked = time.Time{}
	return true
}

// resupply 水喝完、附近又沒有商店時，用卷軸回村去買。
func (b *companion) resupply(now time.Time) *packet.Writer {
	if b.homesick() {
		return b.enterValley(now)
	}
	if b.crew.book == nil || b.potions() > 0 || b.level < beginnerBelow || b.count(adenaID) < 1000 || now.Before(b.nextHome) || b.oneWay(now) {
		return nil
	}
	b.nextHome = now.Add(homeEvery)
	scroll := cmp.Or(b.find(ivoryHomeID), b.find(homeScrollID))
	if scroll == 0 {
		return nil
	}
	reached := b.survey(nearby, now)
	for _, m := range b.crew.book.merchants {
		if _, cost := nearest(reached, m.place); cost <= nearby && sells(m.shop, healPotionID) {
			return nil // 走過去就買得到
		}
	}
	b.nextShop = time.Time{}
	if b.crew.claim("home", 1, now) {
		b.say(0, pick(linesResupply))
	}
	return useItem(scroll)
}

// find 是背包裡某種道具的編號，沒有時是 0。
func (b *companion) find(itemID int32) int32 {
	for _, it := range b.bag {
		if it.info != nil && it.kind() == itemID {
			return it.id
		}
	}
	return 0
}

// ---------- 說明現況 ----------

// warn 跟著主人時，提醒主人正在打的怪物太強，或自己沒水了。
func (b *companion) warn(now time.Time) {
	if !b.escorting() || now.Before(b.nextWarn) {
		return
	}
	line := ""
	if a, ok := b.actors[b.target]; ok && a.foe != nil && a.hp > 50 && !b.winnable(b.target, now) {
		line = fmt.Sprintf(pick([]string{"小心 %s很強", "%s我打不贏 你撐著點", "%s不好打喔"}), a.foe.Name)
	} else if b.potions() == 0 && b.hp*2 < b.maxHP {
		line = pick([]string{"我沒水了", "水喝完了 要回去補"})
	}
	if line == "" {
		return
	}
	b.nextWarn = now.Add(time.Minute)
	if b.crew.claim("warn", 1, now) {
		b.say(0, line)
	}
}

func (b *companion) doing(now time.Time) string {
	enemy, fighting := b.actors[b.target]
	switch {
	case b.sieging && !fighting:
		return "在攻城"
	case b.studying() && !fighting:
		return b.curriculum(now)
	case now.Before(b.fleeUntil):
		return "正在逃命啦"
	case fighting && enemy.foe != nil:
		return "正在打" + enemy.foe.Name
	case fighting:
		return "正在打怪"
	case b.store.shop != nil:
		return "要去買東西"
	case b.trip.why != "" && b.trip.far:
		return "要" + b.trip.why
	case !b.restUntil.IsZero():
		return "休息一下 回個血"
	case b.mode == modeFollow:
		return "跟著你啊"
	case b.mode == modeStay:
		return "在這裡等你"
	case b.activity == activityHunt:
		return "在找怪打"
	}
	return "隨便晃晃"
}

// judge 評估離自己最近的怪物打不打得贏。
func (b *companion) judge(now time.Time) string {
	near, nearID := actor{}, int32(0)
	for id, a := range b.actors {
		if a.monster && a.foe != nil && (near.foe == nil || b.at.distance(a.at) < b.at.distance(near.at)) {
			near, nearID = a, id
		}
	}
	switch {
	case near.foe == nil:
		return "附近沒看到怪耶"
	case !b.winnable(nearID, now):
		return fmt.Sprintf("%s我一個人打不贏", near.foe.Name)
	}
	seconds, _ := b.outcome(near)
	return fmt.Sprintf("%s沒問題 大概 %d 秒", near.foe.Name, int(seconds)+1)
}

// advise 說出這附近最適合自己打的怪物。
func (b *companion) advise(now time.Time) string {
	if b.crew.book == nil {
		return ""
	}
	if s, ok := b.bestSpot(); ok {
		return fmt.Sprintf("我覺得打%s不錯 在 %d,%d 附近", b.favorite(s, b.reward).Name, s.at.x+blockSize/2, s.at.y+blockSize/2)
	}
	trip, ok := b.huntTrip(true, now)
	if !ok {
		return "這附近沒有適合我的 換個地方吧"
	}
	return fmt.Sprintf("這附近沒有適合我的 去%s打%s比較好", b.crew.book.placeName(trip.place), b.favorite(b.crew.book.spots[trip.spot], b.reward).Name)
}

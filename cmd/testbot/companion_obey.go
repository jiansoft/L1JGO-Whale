package main

import (
	"cmp"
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

// ============================================================
// 陪玩機器人照主人的話做事：跟隨、打怪、帶路、放魔法、組隊與復活
// ============================================================

const (
	hearRange  = 20 // 幾格內聽得到一般頻道
	shoutRange = 50

	peaceFor   = 2 * time.Minute
	clearFor   = 5 * time.Minute
	supplyFor  = 6 * time.Minute
	wantsFor   = 30 * time.Minute // 主人指定的怪物打多久
	leadGap    = 7                // 帶路時主人落後幾格就等他
	leadWait   = 40 * time.Second // 等多久主人還沒跟上就回頭找
	leadPause  = 4 * time.Second  // 帶路搭傳送之前，留時間讓主人看清楚怎麼走
	leadHold   = 30 * time.Second // 帶路時主人說等一下，最多等多久
	hurryFor   = 8 * time.Second
	keepFor    = 24 * time.Hour // 大家自由活動時，留下來的那個陪多久
	partyRange = 7              // 伺服器規定幾格內才能邀請組隊
	reviveNear = 5
)

// choice 是大家說好由誰做的一件事。
type choice struct {
	name  string
	able  bool // 他做得到
	until time.Time
}

// elect 決定 job 由誰做：第一個處理這句話的機器人依大家的近況算分數，選最高的，其他人都照他選的。
// 大家都在走動，要是各算各的，會變成兩個都做或都不做。
// mine 代表輪到自己，able 代表有人做得到；都做不到時由名字排最前面的那個回話。
func (b *companion) elect(job string, personal bool, now time.Time, score func(post) float64) (mine, able bool) {
	const stale = 3 * time.Second // 正在傳送或倒地的不會更新近況
	b.report(now)
	posts := b.crew.roll()
	if personal {
		return true, score(posts[b.charName]) > 0
	}
	best, bestScore := b.charName, math.Inf(-1)
	for _, name := range slices.Sorted(maps.Keys(posts)) {
		if p := posts[name]; now.Sub(p.when) > stale || b.local && name != b.charName && !b.heard(p, now) {
			continue
		} else if s := score(p); s > bestScore {
			best, bestScore = name, s
		}
	}
	c := b.crew.choose(job+":"+b.hearing, choice{best, bestScore > 0, now.Add(relayFor)}, now)
	return c.name == b.charName, c.able
}

// choose 記下這件事由誰做；已經有人決定時照他的決定。
func (c *crew) choose(job string, mine choice, now time.Time) choice {
	c.mu.Lock()
	defer c.mu.Unlock()
	maps.DeleteFunc(c.choices, func(_ string, old choice) bool { return now.After(old.until) })
	if old, ok := c.choices[job]; ok {
		return old
	}
	if c.choices == nil {
		c.choices = map[string]choice{}
	}
	c.choices[job] = mine
	return mine
}

// inSight 是要看得到主人才做得到的事；點名叫走遠的人做時，他要先過來。
func inSight(o order) bool {
	switch o {
	case orderAttack, orderHeal, orderBuff, orderCast, orderPick, orderParty, orderCure, orderTrain, orderEarn:
		return true
	}
	return false
}

// atHand 是只對主人身邊的人說的話；走遠的隊友聽到轉告也不用理會。
func atHand(o order) bool {
	switch o {
	case orderStay, orderCease, orderClear, orderRetreat, orderSpread, orderEmote, orderYield:
		return true
	}
	return inSight(o)
}

// outOfReach 判斷這句話是不是說給主人身邊的人聽的，而自己不在那裡。「過來幫忙」則是叫大家都去。
func (b *companion) outOfReach(req request, now time.Time) bool {
	b.report(now)
	return atHand(req.order) && !strings.Contains(req.said, "來") && !b.heard(b.crew.roll()[b.charName], now)
}

// attended 判斷主人身邊有沒有人。
func (b *companion) attended(now time.Time) bool {
	for _, p := range b.crew.roll() {
		if b.heard(p, now) {
			return true
		}
	}
	return false
}

// heard 判斷隊友是不是也聽到了主人剛剛說的話。
func (b *companion) heard(p post, now time.Time) bool {
	reach := int32(hearRange)
	switch b.heardOn {
	case channelShout:
		reach = shoutRange
	}
	at, known := b.crew.whereabouts(now)
	return !known || p.mapID == at.mapID && p.at.distance(at.at) <= reach
}

func byLevel(p post) float64 { return float64(p.level) + 1 }

// obey 執行命令，回傳要說的話；空字串代表不用出聲，換行代表分成好幾句。
func (b *companion) obey(req request, personal bool, now time.Time) string {
	b.local = atHand(req.order)
	defer func() { b.local = false }()
	if _, visible := b.owner(); !visible && inSight(req.order) { // 先過去，看到他再做
		b.dropPlans()
		b.mode, b.queue, b.queueBy = modeFollow, []request{req}, now.Add(errandFor)
		return pick([]string{"我離你有點遠 馬上過去", "等我一下 我過去找你"})
	}
	if _, visible := b.owner(); !visible && b.studying() && (req.order == orderFollow || req.order == orderJoin) {
		if req.order == orderJoin {
			b.crew.expect(req.place, now)
		}
		b.crew.dismiss(false)
		return b.curriculum(now) + " 升級就過去找你" // 太弱了，出去只會被打倒
	}
	switch req.order {
	case orderFollow:
		if goAhead := slices.Contains([]string{"走", "走走", "出發", "上路"}, req.said); goAhead && b.leading {
			b.holdTill = time.Time{}
			return pick([]string{"好 繼續走", "走 這邊"})
		} else if goAhead && b.mode == modeFollow && b.crew.guided() {
			return ""
		}
		b.dropPlans()
		b.crew.dismiss(false)
		b.mode, b.willing, b.peaceTill, b.loose, b.catching, b.hurryTill = modeFollow, false, time.Time{}, false, true, now.Add(hurryFor)
		if _, visible := b.owner(); !visible {
			return pick([]string{"好 我過去找你", "等我一下 馬上過去"})
		}
		return pick([]string{"好 跟你走", "來了", "走走走"})
	case orderStay:
		if b.leading {
			b.holdTill = now.Add(leadHold)
			return pick([]string{"好 慢慢來", "我等你"})
		} else if !req.stay && b.mode == modeFollow && b.crew.guided() {
			return "" // 有人在帶路，他是叫帶路的等一下
		}
		b.dropPlans()
		b.mode = modeStay
		return pick([]string{"好 我在這等", "收到 不動"})
	case orderFree:
		stays, _ := b.elect("留守", personal, now, b.closeness(now))
		b.dropPlans()
		b.peaceTill, b.activeTill, b.willing = time.Time{}, time.Time{}, false
		if !personal {
			b.crew.dismiss(true)
			if stays && len(b.crew.roll()) > 1 { // 留一個在聽得到的地方，才叫得回大家
				b.mode, b.clearTill = modeFollow, now.Add(keepFor)
				return pick([]string{"大家去玩囉 我留下來陪你 有事跟我說", "他們去練功 我陪你 要叫大家回來跟我說一聲"})
			}
		}
		b.mode = modeFree
		if personal {
			return pick([]string{"好 我自己晃晃", "那我去打怪囉"})
		}
		return ""
	case orderCancel:
		b.dropPlans()
		clear(b.wants)
		return pick([]string{"好 當我沒聽到", "收到 不弄了"})
	case orderCease:
		b.target, b.clearTill, b.peaceTill = 0, time.Time{}, now.Add(peaceFor)
		return pick([]string{"好 先不打", "收到 停手"})
	case orderAttack:
		return b.obeyAttack(req, now)
	case orderYield:
		return b.obeyYield(req.said, now)
	case orderClear:
		b.dropPlans()
		b.peaceTill, b.yieldTill, b.clearTill = time.Time{}, time.Time{}, now.Add(clearFor)
		return pick([]string{"好 附近的交給我們", "開打囉"})
	case orderRetreat:
		b.target, b.fleeUntil = 0, now.Add(fleeFor)
		if b.mode == modeStay {
			b.mode = modeFollow
		}
		return pick([]string{"撤!", "快跑"})
	case orderHeal:
		return b.obeyHeal(personal, now)
	case orderBuff:
		return b.obeyBuff(personal, now)
	case orderCure:
		return b.obeyCure(personal, now)
	case orderTrain:
		return b.obeyTrain(b.reward, personal, now)
	case orderEarn:
		return b.obeyTrain(b.profit, personal, now)
	case orderHush:
		b.crew.hush(now)
		return pick([]string{"好 我不吵了", "喔 好"})
	case orderRevive:
		return b.obeyRevive(personal, now)
	case orderParty:
		return b.obeyParty(personal, now)
	case orderLeave:
		b.later(rand.N(time.Second), packet.NewWriterWithOpcode(packet.C_OPCODE_LEAVE_PARTY))
		return "好 離隊了"
	case orderSpread:
		b.loose, b.catching = true, true
		return pick([]string{"好 我站開一點", "不好意思 讓開讓開"})
	case orderHelp:
		return b.obeyHelp(personal, now)
	case orderPick:
		if len(b.litter) == 0 {
			return "地上沒看到東西耶"
		}
		b.pickTill = now.Add(pickFor)
		return pick([]string{"好 我來撿", "收到 撿起來"})
	case orderGive, orderBuy:
		return b.obeyFetch(req, personal, now)
	case orderCast:
		return b.obeyCast(req, personal, now)
	case orderHunt:
		return b.obeyHunt(req, personal, now)
	case orderAvoid:
		for id := range req.foes {
			b.fears[id] = fear{now.Add(wantsFor), math.MaxUint8}
			delete(b.wants, id)
		}
		if t := b.actors[b.target].foe; t != nil && req.foes[t.NpcID] {
			b.target = 0
		}
		return "好 不打" + req.name
	case orderGo:
		return b.obeyGo(req, personal, now)
	case orderJoin:
		return b.obeyJoin(req, personal, now)
	case orderSupply:
		return b.obeySupply(now)
	case orderHome:
		return b.obeyHome(now)
	case orderReport:
		return b.obeyReport(personal, now)
	case orderEmote:
		b.later(rand.N(time.Second), emote(emotes[rand.IntN(2)]))
	}
	return ""
}

// dropPlans 放下手上的事，聽新的命令。
func (b *companion) dropPlans() {
	b.target, b.chasing, b.trip, b.store, b.errand, b.queue = 0, false, journey{}, merchant{}, errand{}, nil
	b.leading, b.stayThere, b.awaiting = false, false, false
	b.callOff()
	b.restUntil, b.supplyBy, b.clearTill, b.pickTill, b.hurryTill, b.holdTill = time.Time{}, time.Time{}, time.Time{}, time.Time{}, time.Time{}, time.Time{}
}

// occupiedWith 判斷主人交代的事是不是還在做。
func (b *companion) occupiedWith(now time.Time) bool {
	return b.trip.why == whyOrder || b.errand.item != 0 || b.store.shop != nil || now.Before(b.supplyBy) || now.Before(b.pickTill) || now.Before(b.healOwner)
}

// nextOrder 做完一件事之後，接著做主人一起交代的下一件。
func (b *companion) nextOrder(now time.Time) {
	if len(b.queue) == 0 || b.target != 0 || b.occupiedWith(now) {
		return
	}
	req, rest := b.queue[0], b.queue[1:]
	if _, visible := b.owner(); now.After(b.queueBy) || inSight(req.order) && !visible {
		if now.After(b.queueBy) {
			b.queue = nil
		}
		return
	}
	if line := b.obey(req, true, now); line != "" && b.crew.claim("next:"+req.name, 2, now) {
		b.tell(time.Second, line)
	}
	b.queue = rest
}

// hush 主人嫌吵時，一陣子不主動閒聊；問話還是會回答。
func (c *crew) hush(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hushTill = now.Add(time.Hour)
}

func (c *crew) hushed(now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return now.Before(c.hushTill)
}

// dismiss 記下主人要不要大家自由活動。
func (c *crew) dismiss(free bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dismissed = free
}

// guided 判斷是不是有人正在帶路。
func (c *crew) guided() bool {
	for _, p := range c.roll() {
		if p.leading {
			return true
		}
	}
	return false
}

func (b *companion) obeyHelp(personal bool, now time.Time) string {
	if mine, _ := b.elect("說明", personal, now, byLevel); !mine {
		return ""
	}
	return strings.Join([]string{
		"說 跟我、等我、自由活動、打這隻、清怪、停手、這隻讓給我、撤退",
		"也可以 帶我去練功、帶我去賺錢、去打狼人、帶我去龍谷三樓",
		"還有 給我 5 瓶水、幫我買箭、補血、解毒、上狀態、組隊、撿東西",
		"想知道什麼也能問 像是 狼人掉什麼、倉庫在哪、我 15 級要打什麼、你為什麼不動",
	}, "\n")
}

func (b *companion) obeyReport(personal bool, now time.Time) string {
	if personal {
		return fmt.Sprintf("%d 級 血 %d/%d 魔 %d/%d 水 %d 瓶 錢 %d %s", b.level, b.hp, b.maxHP, b.mp, b.maxMP, b.potions(), b.count(adenaID), b.doing(now))
	}
	if mine, _ := b.elect("報告", false, now, b.closeness(now)); !mine {
		return ""
	}
	var parts []string
	posts := b.crew.roll()
	for _, name := range slices.Sorted(maps.Keys(posts)) {
		p := posts[name]
		part := fmt.Sprintf("%s%d級", name, p.level)
		if p.hp < 50 {
			part += fmt.Sprintf("血%d%%", p.hp)
		}
		if p.water < potionsLow {
			part += "缺水"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, " ")
}

// ---------- 戰鬥 ----------

// peaceful 判斷主人是不是要大家先不要動手；快被打倒時還是會還手。
func (b *companion) peaceful(now time.Time) bool {
	return now.Before(b.peaceTill) && b.hp*2 >= b.maxHP
}

func (b *companion) obeyAttack(req request, now time.Time) string {
	b.peaceTill, b.yieldTill = time.Time{}, time.Time{}
	id := b.pointed(now)
	if len(req.foes) > 0 { // 指名要打哪一種
		at := b.at
		if owner, visible := b.owner(); visible {
			at = owner.at
		}
		id = b.closestOf(req.foes, at)
	} else if req.name != "" {
		return "附近沒看到" + req.name
	}
	if id == 0 {
		b.clearTill = now.Add(clearFor)
		return pick([]string{"附近沒看到怪 看到就打", "好 有怪我就打"})
	}
	b.engage(id, true)
	delete(b.skip, id)
	if t := b.actors[id].foe; t != nil {
		return "打" + t.Name
	}
	return "上!"
}

// pointed 是主人說「打這隻」時指的怪物：他正在打的、正在打他的，或離他面前最近的。
func (b *companion) pointed(now time.Time) int32 {
	owner, visible := b.owner()
	if !visible {
		owner.at, owner.heading = b.at, b.heading
	}
	best, bestScore := int32(0), int32(huntRange)
	for id, a := range b.actors {
		if !a.monster {
			continue
		}
		if visible && b.actors[a.foughtBy].name == b.crew.cfg.owner && now.Sub(a.foughtAt) < stealGuard {
			return id
		}
		score := a.at.distance(owner.at)
		if f, ok := b.foes[id]; ok && !f.mine && now.Sub(f.seen) < foeMemory {
			score -= huntRange
		} else if owner.at != a.at && owner.at.headingTo(a.at) != owner.heading {
			score += 3 // 不在他面前
		}
		if score < bestScore {
			best, bestScore = id, score
		}
	}
	return best
}

func (b *companion) obeyHeal(personal bool, now time.Time) string {
	mine, able := b.elect("補血", personal, now, func(p post) float64 {
		if !p.heals {
			return 0
		}
		return byLevel(p)
	})
	switch {
	case mine && able:
		b.healOwner = now.Add(6 * time.Second)
		return pick([]string{"來了 撐住", "補你"})
	case able:
		return ""
	}
	if mine, stocked := b.elect("分水", personal, now, waterOf); mine && stocked {
		return b.offer("現在沒人能補血 要不要分你水", request{order: orderGive, item: healPotionID, name: "治癒藥水"}, false, now)
	} else if mine {
		return "現在沒人能補血 你先喝水"
	}
	return ""
}

func (b *companion) obeyBuff(personal bool, now time.Time) string {
	owner, visible := b.owner()
	if b.crew.book == nil || !visible {
		return "你太遠了 我加不到"
	}
	helpful := false
	for _, group := range buffGroups {
		for _, id := range group {
			if s := b.crew.book.skills.Get(id); b.knows(s) && s.Target == "buff" {
				helpful = true
				for key := range b.buffed {
					if key.skill == id && b.actors[key.target].name == owner.name {
						delete(b.buffed, key)
					}
				}
			}
		}
	}
	if helpful {
		return pick([]string{"好 幫你加", "上狀態囉"})
	}
	if mine, able := b.elect("狀態", personal, now, func(p post) float64 { return float64(p.buffs) }); mine && !able {
		return "我們還沒有人學會輔助魔法"
	}
	return ""
}

// obeyCast 放主人指定的魔法：攻擊魔法打他指的怪物，其他的放在他或自己身上。
func (b *companion) obeyCast(req request, personal bool, now time.Time) string {
	s := b.crew.book.skills.Get(req.skill)
	mine, able := b.elect("魔法", personal, now, func(p post) float64 {
		if !p.spells.has(s) {
			return 0
		}
		return byLevel(p)
	})
	switch {
	case !mine:
		return ""
	case !able:
		return "我們沒有人會" + req.name
	case b.mp < int32(s.MpConsume):
		return "魔力不夠 等我回一下"
	}
	target, at := b.id, b.at
	if attackSpell(s) || s.SkillID == turnUndeadID {
		if target = b.pointed(now); target == 0 {
			return "要打誰 附近沒看到怪耶"
		}
		at = b.actors[target].at
		b.engage(target, true)
	} else if s.Target == "buff" {
		for id, a := range b.actors {
			if a.name == b.crew.cfg.owner {
				target, at = id, a.at
			}
		}
	}
	if b.at.distance(at) > spellRange {
		return "太遠了 我放不到"
	}
	b.nextSpell = now.Add(spellPause)
	b.later(thinkEvery, castSpell(s.SkillID, target, at))
	return ""
}

// ---------- 救主人 ----------

func (b *companion) obeyRevive(personal bool, now time.Time) string {
	if owner, visible := b.owner(); visible && !owner.dead { // 還活著，是要人過去幫忙
		if id := b.pointed(now); id != 0 {
			b.engage(id, true)
		}
		if b.bestHeal() != nil {
			b.healOwner = now.Add(6 * time.Second)
		}
		if b.mode == modeFree {
			b.mode = modeFollow
		}
		return pick([]string{"來了 撐住", "我來幫你"})
	}
	mine, able := b.elect("復活", personal, now, func(p post) float64 { return float64(p.stock[reviveScrollID]) })
	switch {
	case !mine:
		return ""
	case !able:
		return "我們沒有復活卷軸 你先回村 我們去找你"
	}
	b.reviveBy = now.Add(20 * time.Second)
	return pick([]string{"等我 馬上拉你", "來了 我有復活卷軸"})
}

// aid 走到主人旁邊補血，或用復活卷軸救他；ok 是 false 代表現在不需要。
func (b *companion) aid(now time.Time) (*packet.Writer, time.Duration, bool) {
	reviving := now.Before(b.reviveBy)
	if !reviving && !now.Before(b.healOwner) && !now.Before(b.cureTill) {
		return nil, 0, false
	}
	for id, a := range b.actors {
		if !a.player || a.name != b.crew.cfg.owner {
			continue
		}
		if !reviving {
			return b.walk(a.at, spellRange-2) // 走近之後由 support 補血、cure 解毒
		}
		scroll := b.find(reviveScrollID)
		if scroll == 0 || !a.dead {
			b.reviveBy = time.Time{}
			return nil, 0, false
		}
		if pkt, wait, ok := b.walk(a.at, reviveNear); ok {
			return pkt, wait, true
		}
		b.reviveBy = time.Time{}
		w := useItem(scroll)
		w.WriteD(id)
		return w, thinkEvery, true
	}
	return nil, 0, false
}

// ---------- 組隊 ----------

func (b *companion) obeyParty(personal bool, now time.Time) string {
	if b.crew.partied(now) {
		return "我們已經同隊了啊"
	}
	mine, _ := b.elect("揪隊", personal, now, func(p post) float64 {
		if p.class == classRoyal {
			return byLevel(p) + 100 // 王族當隊長，大家的經驗比較多
		}
		return byLevel(p)
	})
	b.dropPlans()
	b.mode, b.catching, b.hurryTill = modeFollow, true, now.Add(hurryFor) // 走近一點才邀得到
	b.later(0, packet.NewWriterWithOpcode(packet.C_OPCODE_LEAVE_PARTY))   // 先離開舊的隊伍
	b.partyAt = time.Time{}
	if !mine {
		return ""
	}
	b.recruitBy, b.invited = now.Add(recruitFor), map[int32]invitation{}
	return pick([]string{"好 我邀大家", "組起來"})
}

// invitation 記下邀請過某個人幾次。
type invitation struct {
	count int
	last  time.Time
}

// recruit 把走近的主人與隊友一個一個邀進隊伍；ok 是 false 代表現在沒有要邀的人。
func (b *companion) recruit(now time.Time) (*packet.Writer, time.Duration, bool) {
	const gap, again, most = 1500 * time.Millisecond, 12 * time.Second, 2
	if !now.Before(b.recruitBy) {
		return nil, 0, false
	}
	posts := b.crew.roll()
	for id, a := range b.actors {
		asked := b.invited[id]
		if !a.player || b.at.distance(a.at) > partyRange || asked.count >= most || now.Sub(asked.last) < again {
			continue
		}
		p, mate := posts[a.name]
		if !b.recruits(a.name) {
			continue
		}
		if a.name == b.crew.cfg.owner && b.crew.partied(now) || a.name != b.crew.cfg.owner && (!mate || p.partied) {
			continue
		}
		b.invited[id] = invitation{asked.count + 1, now}
		w := packet.NewWriterWithOpcode(packet.C_OPCODE_WHO_PARTY)
		w.WriteC(0)
		w.WriteD(id)
		return w, gap, true
	}
	return nil, 0, false
}

// partied 判斷主人是不是和機器人同一隊；同隊時伺服器會一直通報他的位置。
func (c *crew) partied(now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return now.Sub(c.partySeen) < 30*time.Second
}

const recruitFor = 40 * time.Second // 揪隊揪多久

const (
	eventPartyList = 0x68
	eventPartyJoin = 0x69
	eventPartyAt   = 0x6E
)

// readParty 讀取隊伍通報，記下主人的編號與位置。
func (b *companion) readParty(kind byte, r *packet.Reader) {
	now := time.Now()
	spot := func() place { return place{int16(r.ReadD()), point{int32(r.ReadH()), int32(r.ReadH())}} }
	switch kind {
	case eventPartyList, eventPartyJoin, eventPartyAt:
		b.partyAt = now
	}
	switch kind {
	case eventPartyList:
		for range int(r.ReadC()) + 1 { // 人數不含隊長
			id, name := r.ReadD(), r.ReadS()
			_ = r.ReadC() // 血量
			b.meet(id, name, spot(), now)
		}
	case eventPartyJoin:
		id, name := r.ReadD(), r.ReadS()
		b.meet(id, name, spot(), now)
	case eventPartyAt:
		for range int(r.ReadC()) {
			id := r.ReadD()
			b.meet(id, "", spot(), now)
		}
	}
}

// meet 由隊伍通報得知一個隊員的位置；是主人就記下來告訴大家。
func (b *companion) meet(id int32, name string, at place, now time.Time) {
	c := b.crew
	if bd := c.glimpse(); bd != nil && name != c.cfg.owner && (id == 0 || id != bd.ownerID) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if name == c.cfg.owner {
		c.ownerID = id
	}
	if id != 0 && id == c.ownerID {
		c.ownerAt, c.ownerSeen, c.partySeen = at, now, now
	}
}

// ---------- 去打什麼、去哪裡 ----------

func (b *companion) obeyHunt(req request, personal bool, now time.Time) string {
	kinds := b.crew.book.kinds(req.foes)
	at, reachable := b.haunt(kinds, now)
	name := b.commonest(kinds).Name
	b.discuss(aFoe, plain(name), now)
	mine := true
	if req.who != byBot { // 帶主人去，或跟著他去
		mine, _ = b.elect("帶路", personal, now, byLevel)
		b.dropPlans()
		b.mode, b.wants, b.wantsBy, b.clearTill = modeFollow, req.foes, now.Add(wantsFor), now.Add(wantsFor)
		if req.who == joining {
			return pick([]string{"好 跟你去打" + name, "走 打" + name})
		}
	}
	switch {
	case !mine:
		return ""
	case !reachable:
		return "我不知道哪裡有" + name
	case req.who == leading:
		return b.guide(at, name, now)
	case !slices.ContainsFunc(kinds, func(t *data.NpcTemplate) bool {
		return b.practice(t) || b.survives([]actor{{foe: t, hp: 100}}, b.maxHP, 0)
	}):
		return name + "太強了 我一個人打不贏 你帶我去才行"
	}
	b.dropPlans()
	b.mode, b.activity, b.activeTill, b.peaceTill = modeFree, activityHunt, now.Add(wantsFor), time.Time{}
	b.wants, b.wantsBy = req.foes, now.Add(wantsFor)
	b.nextTrip = now // 不在附近就直接過去
	return fmt.Sprintf("好 我去%s打%s", b.crew.book.placeName(at), name)
}

// kinds 列出這些編號的怪物。
func (h *handbook) kinds(ids map[int32]bool) []*data.NpcTemplate {
	var kinds []*data.NpcTemplate
	for _, g := range h.grounds {
		if ids[g.foe.NpcID] && !slices.Contains(kinds, g.foe) {
			kinds = append(kinds, g.foe)
		}
	}
	return kinds
}

// wish 判斷這是不是主人指定要打的怪物。
func (b *companion) wish(npcID int32) bool { return b.wants[npcID] && time.Now().Before(b.wantsBy) }

func (b *companion) obeyGo(req request, personal bool, now time.Time) string {
	b.discuss(aPlace, plain(req.name), now)
	if req.place.mapID == b.mapID && b.at.distance(req.place.at) <= followFar {
		return fmt.Sprintf("%s就在 %d,%d 旁邊而已", req.name, req.place.at.x, req.place.at.y)
	}
	switch req.who {
	case joining: // 主人自己走，大家跟著
		b.dropPlans()
		b.mode = modeFollow
		return pick([]string{"好 跟你去" + req.name, "走 去" + req.name})
	case leading:
		mine, _ := b.elect("帶路", personal, now, byLevel)
		b.dropPlans()
		b.mode = modeFollow
		if !mine {
			return ""
		}
		line := b.guide(req.place, "", now)
		b.trip.label = req.name
		return line
	}
	trip, ok := b.tripTo(req.place, 3, whyOrder, now)
	if !ok {
		return b.blocked(req.place, now)
	}
	b.dropPlans()
	b.mode, b.trip, b.stayThere = modeFree, trip, req.stay
	b.trip.far = true
	return fmt.Sprintf(pick([]string{"好 我去%s", "出發去%s"}), req.name)
}

// blocked 說明為什麼去不了 at。
func (b *companion) blocked(at place, now time.Time) string {
	name := b.crew.book.placeName(at)
	if _, cost := nearest(b.crew.survey(place{b.mapID, b.at}, farthest, func(gate) bool { return true }), at); !math.IsInf(cost, 1) {
		return "去" + name + "的傳送費太貴了 我錢不夠"
	}
	return name + "我不知道怎麼走"
}

// obeyJoin 主人說了自己在哪裡，過去找他。
func (b *companion) obeyJoin(req request, personal bool, now time.Time) string {
	if _, visible := b.owner(); visible { // 他就在眼前，說的是想去的地方
		if mine, _ := b.elect("帶路", personal, now, byLevel); !mine {
			return ""
		}
		return b.offer("要去"+req.name+"嗎 我知道怎麼走", request{order: orderGo, name: req.name, place: req.place, who: leading}, true, now)
	}
	trip, ok := b.tripTo(req.place, followReach, whyOwner, now)
	b.dropPlans()
	b.mode = modeFollow
	if !ok {
		return b.blocked(req.place, now)
	}
	b.crew.expect(req.place, now)
	b.trip = trip
	return fmt.Sprintf(pick([]string{"好 我們去%s找你", "收到 馬上到%s"}), req.name)
}

// guide 開始帶主人去 to；foe 是要去打的怪物，沒有時是空的。
func (b *companion) guide(to place, foe string, now time.Time) string {
	trip, ok := b.tripTo(to, 3, whyOrder, now)
	if !ok {
		return b.blocked(to, now)
	}
	b.mode, b.trip, b.leading, b.waitSince, b.told = modeFree, trip, true, time.Time{}, place{}
	b.trip.far, b.trip.foe = true, foe
	name := b.crew.book.placeName(to)
	if foe != "" {
		name += "打" + foe
	}
	line := "好 跟我來 去" + name
	if reached := b.survey(farthest, now); len(reached) > 0 {
		if i, _ := nearest(reached, to); i >= 0 && b.hazard(reached, i)+b.perils(to.mapID, reached[i].at, to.at) > 1 {
			line += " 路上有點危險 跟緊我"
		}
	}
	return line
}

// lead 帶路時顧著主人：落後太多就等他，等太久就回去找；搭傳送之前先說清楚怎麼走。
// waiting 代表這次先不要走。
func (b *companion) lead(now time.Time) (waiting bool) {
	owner, visible := b.owner()
	if !visible || b.at.distance(owner.at) > leadGap {
		if b.waitSince.IsZero() {
			b.waitSince = now
			if now.After(b.holdTill) {
				b.say(time.Second, pick([]string{"快跟上", "我等你", "這邊這邊"}))
			}
		}
		b.trip.by = b.trip.by.Add(thinkEvery) // 等人的時間不算
		if now.Sub(b.waitSince) > leadWait {
			b.dropPlans()
			b.mode = modeFollow
		}
		return true
	}
	b.waitSince = time.Time{}
	if now.Before(b.holdTill) {
		return true
	}
	if len(b.trip.legs) == 0 {
		return false
	}
	g := b.trip.legs[0]
	stop := place{g.mapID, g.at}
	if b.mapID != g.mapID || b.at.distance(g.at) > dealRange {
		return false
	}
	if b.told != stop {
		b.told, b.toldAt = stop, now
		if g.stepped() {
			b.say(0, fmt.Sprintf("從 %d,%d 進去 我先走 你踩同一格就會到", g.at.x, g.at.y))
		} else {
			b.say(0, fmt.Sprintf("找這個%s 傳送到%s 我先過去等你", g.keeper, b.crew.book.placeName(place{g.toMap, g.to})))
		}
	}
	return now.Sub(b.toldAt) < leadPause
}

// tripDone 在主人交代的路走完之後回報；done 是 false 代表走不到。
func (b *companion) tripDone(trip journey, done bool) {
	name := cmp.Or(trip.label, b.crew.book.placeName(trip.place))
	led, wait := b.leading, b.stayThere
	b.leading, b.stayThere = false, false
	switch {
	case !done:
		b.mode = modeFollow
		b.tell(0, "往"+name+"的路過不去 我先回來")
	case led && trip.foe != "":
		b.mode = modeFollow
		b.say(0, "到了 這附近就有"+trip.foe)
	case led:
		b.mode = modeFollow
		b.say(0, fmt.Sprintf(pick([]string{"到了 這裡就是%s", "%s到囉"}), name))
	case wait:
		b.mode, b.awaiting = modeStay, true
		b.tell(0, "我到"+name+"了 在這等你")
	default:
		b.nextTrip = time.Now().Add(3 * tripEvery) // 先在這裡練一陣子
	}
}

// ---------- 補給 ----------

func (b *companion) obeySupply(now time.Time) string {
	if b.crew.book == nil {
		return "我不知道哪裡有賣"
	}
	b.nextShop = time.Time{}
	if _, _, found := b.planShopping(shopFar, now); !found {
		return pick([]string{"沒有要買的 東西夠用", "目前不缺東西"})
	}
	b.dropPlans()
	b.supplyBy = now.Add(supplyFor)
	return pick([]string{"好 我去買 等等回來", "馬上去補"})
}

// resupplying 走去買東西，買完就回來；ok 是 false 代表沒有在補給。
func (b *companion) resupplying(now time.Time) (*packet.Writer, time.Duration, bool) {
	if !now.Before(b.supplyBy) {
		return nil, 0, false
	}
	if pkt, wait, ok := b.shopping(now, shopFar); ok {
		return pkt, wait, true
	}
	b.supplyBy = time.Time{}
	b.tell(0, pick([]string{"買好了", "補完了 回去找你"}))
	return nil, 0, false
}

// obeyHome 回最近的村莊：有卷軸就用，沒有就用走的。
func (b *companion) obeyHome(now time.Time) string {
	if b.oneWay(now) { // 用卷軸會被送出新手村，再也進不來
		trip, ok := b.tripTo(b.crew.book.areas["隱藏之谷"], 3, whyOrder, now)
		if b.dropPlans(); ok {
			b.mode, b.trip = modeFree, trip
		}
		return pick([]string{"好 回村莊", "先回去囉"})
	}
	if scroll := cmp.Or(b.find(homeScrollID), b.find(ivoryHomeID)); scroll != 0 {
		b.dropPlans()
		b.later(jitter(time.Second), useItem(scroll))
		return pick([]string{"好 回村", "先回去囉"})
	}
	if b.crew.book == nil {
		return "我沒有回家的卷軸"
	}
	reached := b.survey(farthest, now)
	best, bestCost := town{}, math.Inf(1)
	for _, t := range b.crew.book.towns {
		if i, cost := nearest(reached, t.place()); i >= 0 && cost < bestCost {
			best, bestCost = t, cost
		}
	}
	if best.Name == "" {
		return "沒卷軸了 也不知道怎麼走回去"
	}
	trip, _ := b.tripTo(best.place(), 3, whyOrder, now)
	b.dropPlans()
	b.mode, b.trip = modeFree, trip
	b.trip.far = true
	return "沒卷軸了 我走回" + best.Name
}

package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/l1jgo/server/internal/combat"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/expcalc"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ============================================================
// 陪玩機器人的判斷：打不打得贏、該打誰、什麼時候撤退、去哪裡練功
// 數字都用伺服器的怪物資料與戰鬥公式推算，不是只看等級。
// ============================================================

const (
	foeMemory   = 6 * time.Second // 幾秒內打過人的怪物算是正在交戰
	stealGuard  = 8 * time.Second // 別人幾秒內打過的怪物不去搶
	fleeFor     = 6 * time.Second
	restAtMost  = 2 * time.Minute
	kinRange    = 20 // 打一隻怪，幾格內的同族會過來幫忙（伺服器的規則）
	guardRange  = 6  // 主人身邊幾格內的主動怪先清掉
	rescueRange = 15 // 隊友在幾格內遇險會去幫忙
	regionRange = 150

	beginnerBelow = 5
	lowLevelBonus = 10 // 未滿 10 級的怪物打玩家時多 10 點傷害

	tripEvery = 3 * time.Minute // 多久想一次要不要去別的村莊或地監
)

// foe 是正在攻擊自己或主人的怪物。
type foe struct {
	seen time.Time
	mine bool // 打的是自己
}

// post 是機器人告訴隊友的近況。
type post struct {
	mapID  int16
	at     point
	hp     int32 // 百分比
	target int32
	hunted bool  // 正在被怪物打
	life   int32 // 滿血是多少
	level  byte
	raid   bool // 一個人打不贏 target，需要幫忙
	exp    int64
	class  int
	buffs  int // 會幾種能放在別人身上的輔助魔法
	spells spellbook
	heals  bool    // 會補血
	cures  bool    // 會解毒
	spares []int32 // 自己用不到的裝備與技能書
	asks   []int32 // 想要盟友讓給自己的；發佈之後不再修改
	clan   string
	rank   int16           // 在血盟裡的階級
	water  int32           // 治癒藥水剩幾瓶
	room   int32           // 還背得動幾瓶治癒藥水
	scroll bool            // 現在用卷軸回得到集合的村莊
	homing bool            // 隊長：要大家一起回村裡
	stock  map[int32]int32 // 背包裡每種道具的數量；發佈之後不再修改
	purse  int32           // 錢，加上在集合的村莊賣得掉的東西
	refill int32           // 現在回村大約補得到幾瓶水
	pocket int32           // 湊錢給別人時，自己要留多少
	saving bool            // 正在存錢買魔法袋
	broke  bool            // 沒錢搬去別的基地
	hastes int32           // 有幾瓶加速藥水
	lone   bool            // 這一陣子自己練功
	fast   bool            // 正在加速

	leading bool // 正在替主人帶路
	partied bool // 已經有隊伍
	mode    mode
	hunting int   // 正要去哪一區練功（handbook.spots 的位置），沒有時是 -1
	squad   bool  // 可以編隊
	follows bool  // 正要去找隊長，不是在忙別的
	alone   bool  // target 是自己挑的，不用別人幫忙
	calls   bool  // target 要大家一起打
	rushing bool  // 正在趕去很遠的地方
	seeking bool  // 隊長：正在附近找怪
	delving bool  // 正和隊伍去地下練功
	camp    int   // 哪一個基地（camps 的位置）
	spent   []int // 今天時間不夠、不能再去的限時地圖組別
	when    time.Time

	weak     []place   // 裝備還不夠好、打不動的基地；發佈之後不再修改
	crossed  time.Time // 出征時上次全隊都在一起、過傳送點或出發的時間
	mr       int       // 魔防
	grown    bool      // 不靠隱藏之谷了，會用到基地
	mentor   bool      // 帶別人練功的人，包括護衛
	elite    bool      // 另外的那些很強的人，有自己的血盟
	stuck    bool      // 剛發現去別的基地只能用走的
	hemmed   bool      // 被旁邊的人圍住，走不出去
	founding bool      // 王族：要在村裡等大家拿錢來創立血盟
	leaving  bool      // 正要離開大洞穴
	trapped  bool      // 在走不出去的地方
	desk     int       // 盟主：在第幾個基地等人加入，從 1 算起；0 代表沒有在等
}

// stockFor 是人多時多久盤點一次自己有什麼給隊友看。隊友看到的是大家的快照，本來就晚一點。
const stockFor = time.Second

// assets 是公佈給隊友看的家當，要把整個背包看一遍才知道。
type assets struct {
	when                  time.Time
	spares                []int32 // 已經公佈出去的不能改，每次都用新的
	gifts                 int
	purse, hastes, refill int32
}

// showGoods 盤點家當；人少時每次都看，馬上就會反應。
func (b *companion) showGoods(now time.Time) {
	if b.crew.board.Load() != nil && now.Sub(b.assets.when).Abs() < stockFor {
		return
	}
	b.assets = assets{when: now, spares: b.spares(), gifts: b.gifts()}
	if b.squadding() && b.crew.book != nil {
		b.grant = b.relief(now)
		b.assets.purse, b.assets.hastes, b.assets.refill = b.purse(), b.hastes(), b.refill()
	}
}

// report 更新自己的近況。呼叫端要持有 mu。
func (b *companion) report(now time.Time) {
	b.showGoods(now)
	p := post{
		mapID: b.mapID, at: b.at, hp: 100, life: b.maxHP, target: b.target, hunted: b.pressure(now) > 0, level: b.level, exp: int64(b.exp), raid: b.raiding,
		class: b.class, heals: b.bestHeal() != nil, water: b.potions(), stock: b.stock, buffs: b.assets.gifts, spells: b.spells, leading: b.leading,
		partied: now.Sub(b.partyAt) < partyFresh, when: now, mode: b.mode, hunting: -1, cures: b.bestCure() != nil, spares: b.assets.spares, asks: b.covet(now), clan: b.clan, rank: b.standing,
		homing: now.Before(b.rallyBy), fast: b.haste == 1, camp: b.camp, delving: b.delving, crossed: b.crossedAt, broke: b.broke(now),
	}
	if b.squadding() && b.crew.book != nil {
		p.room, p.scroll, p.purse, p.hastes = b.canCarry(), b.homeScroll() != 0, b.assets.purse, b.assets.hastes
		p.refill, p.saving, p.pocket = b.assets.refill, b.saving(), b.pocket()
	}
	if b.trip.why == whyHunt {
		p.hunting = b.trip.spot
	}
	if !b.delving { // 出征到一半不改，不然整隊會散在地下
		b.lone = b.alone(now)
	}
	p.lone = b.lone
	p.squad = b.squadding() && !b.trip.apart && !b.hosting && !b.sieging && !b.walled && !b.trapped && !b.auditing()
	p.mentor, p.stuck = b.warden || b.mentor && b.maxHP >= eliteLife, now.Before(b.grounded)
	p.elite, p.weak, p.spent = b.elite(), b.weakCamps(now), b.spent(now)
	p.grown, p.founding = b.squadding(), b.founding() && now.After(b.nextHost)
	p.leaving, p.trapped = b.trip.why == whyLeave, b.trapped
	if b.hosting && b.clan != "" {
		p.desk = cmp.Or(b.desk, b.camp+1)
	} else if p.founding && b.seceder {
		p.desk = b.desk
	}
	p.alone, p.calls = b.target != 0 && b.target == b.ownPrey, b.target != 0 && b.target == b.called
	p.rushing, p.seeking = b.rushing(), b.seeking()
	p.follows = b.captain != "" && b.store.shop == nil && (b.trip.why == "" || b.trip.why == whySquad) && b.restUntil.IsZero()
	b.checkHemmed(now)
	p.mr, p.hemmed = b.mr, b.hemmed
	if b.crowd, b.frail, b.softest = 0, 0, b.mr; b.squadding() {
		b.crowd = b.squadHelp(squadSoon)
		if b.crowd > 0 {
			b.frail, b.softest = b.weakest()
		}
	}
	b.countHerds(now)
	b.noteHarvest(now)
	b.noteKiting(now)
	if owner, visible := b.owner(); visible {
		b.crew.sighted(place{b.mapID, owner.at}, now)
	}
	if b.maxHP > 0 {
		p.hp = b.hp * 100 / b.maxHP
	}
	if b.hp > 0 {
		p.hp = max(p.hp, 1)
	}
	b.crew.mu.Lock()
	if b.crew.posts == nil {
		b.crew.posts = map[string]post{}
	}
	b.crew.posts[b.charName] = p
	if p.delving {
		b.crew.out(b.charName, now)
	}
	n := len(b.crew.posts)
	b.crew.mu.Unlock()
	if n > boardFrom && b.crew.board.Load() == nil {
		b.crew.redraw()
	}
}

// ---------- 勝算 ----------

// 估值快取的鍵有幾百萬筆，欄位用放得下的最小型別。
type strikeKey struct {
	npcID             int32
	weapon, arrow     int32
	enchant, str, dex int16
	level             byte
	ogre              bool // 放了「幻覺：歐吉」
}

// strike 是用手上的武器打這種怪物的條件。
func (b *companion) strike(t *data.NpcTemplate) (strikeKey, combat.PlayerStrike) {
	key := strikeKey{npcID: t.NpcID, str: int16(b.str), dex: int16(b.dex), level: b.level}
	strike := combat.PlayerStrike{Class: b.class, Level: int(b.level), STR: b.str, DEX: b.dex, Fist: true, TargetAC: int(t.AC)}
	if i := b.wearing(world.SlotWeapon); i >= 0 {
		w := b.bag[i]
		key.weapon, key.enchant = w.info.ItemID, int16(w.enchant)
		strike.Fist, strike.Ranged = false, w.info.Type == "bow"
		strike.Hit, strike.WeaponBonus = w.info.HitMod+w.enchant/2, w.info.DmgMod+w.enchant
		strike.WeaponDice = w.info.DmgSmall
		if strings.EqualFold(t.Size, "large") {
			strike.WeaponDice = w.info.DmgLarge
		}
		tip := w.info // 打到怪物的是武器還是箭
		if strike.Ranged {
			strike.AmmoDice = 6 // 一般的箭
			if arrow, _ := b.quiver(t); arrow.info != nil {
				tip, key.arrow, strike.AmmoDice = arrow.info, arrow.info.ItemID, arrowDice(arrow.info, t)
			}
		}
		if fearsSilver(t) && silvery(tip) {
			strike.WeaponBonus += silverBonus
		}
		if !strike.Ranged && b.ogre() != nil {
			key.ogre = true
			strike.Hit += ogreBonus
			strike.WeaponBonus += ogreBonus
		}
		lucky(&strike, w.info)
	}
	return key, strike
}

// lucky 加上鋼爪與雙刀的特殊效果：鋼爪有時打出最大傷害，雙刀有時傷害加倍。
func lucky(strike *combat.PlayerStrike, info *data.ItemInfo) {
	switch info.Type {
	case "claw":
		strike.MaxHitChance = info.DoubleDmgChance
	case "edoryu":
		strike.DoubleHitChance = info.DoubleDmgChance
	}
}

// chants 判斷是不是幻術師的奇古獸。
func chants(info *data.ItemInfo) bool {
	return info.Type == "kiringku" || info.Type == "tohandkiringku"
}

// chant 是奇古獸打一下的平均傷害：一定打中，看智力加魔攻（wit），和力量無關。
func (b *companion) chant(info *data.ItemInfo, enchant, wit int) float64 {
	const sapphire = 270 // 藍寶石奇古獸比其他的強一點
	base := 22.0
	if info.ItemID == sapphire {
		base = 24
	}
	return base*(1+float64(max(1, wit-12))*3/32) + float64(enchant)
}

// hitDamage 是用手上的武器打這種怪物一下的平均傷害，沒打中也算；
// 先用伺服器的公式算，打過之後再用實際的傷害修正。
func (b *companion) hitDamage(t *data.NpcTemplate) float64 {
	if t == nil {
		return float64(b.level)/2 + 5
	}
	key, strike := b.strike(t)
	shared := batterKey{key, int8(b.class)}
	perHit, ok := b.crew.rates.load(shared)
	if i := b.wearing(world.SlotWeapon); i >= 0 && chants(b.bag[i].info) {
		perHit, ok = b.chant(b.bag[i].info, b.bag[i].enchant, b.intel+b.sp)*(1-min(float64(t.MR), 100)/200), true
	}
	if !ok {
		const rolls = 200
		total := 0
		for range rolls {
			total += max(0, strike.Attack().Damage-int(t.DamageReduction))
		}
		perHit = float64(total) / rolls
		b.crew.rates.store(shared, perHit)
	}
	dealt, _ := b.crew.dealt.load(shared)
	return dealt.blend(perHit)
}

// damageRate 是打這種怪物平均每秒的傷害，魔法比較強時用魔法算。
func (b *companion) damageRate(t *data.NpcTemplate) float64 {
	return max(b.hitDamage(t)/b.attackEvery().Seconds(), b.spellRate(t), 0.05)
}

// harmless 判斷這種怪物是不是被打只會逃跑，不會還手。
func harmless(t *data.NpcTemplate) bool { return t.AtkSpeed == 0 }

// hurtRate 是這種怪物打自己時，平均每秒的傷害；被打過之後用實際的傷害修正。
func (b *companion) hurtRate(t *data.NpcTemplate) float64 {
	if harmless(t) {
		return 0
	}
	key := blowKey{t.NpcID, int16(b.ac), int16(b.mr), int16(b.crowd), int8(b.class)}
	perHit, ok := b.crew.blows.load(key)
	if !ok {
		perHit = b.blow(t)
		b.crew.blows.store(key, perHit)
	}
	return b.taken[t.NpcID].blend(perHit) * 1000 / float64(max(int(t.AtkSpeed), 400))
}

type blowKey struct {
	npcID  int32
	ac, mr int16
	crowd  int16 // 範圍魔法會打到旁邊的隊友
	class  int8  // 盾牌格擋看職業
}

// blow 是這種怪物出手一次的平均傷害，普通攻擊與技能依出現的機率混合。
func (b *companion) blow(t *data.NpcTemplate) float64 {
	defense := 10 - float64(b.ac)
	if b.ac < 0 {
		defense = 10 + float64(-b.ac)/2 // 負防禦是擲骰決定的，取平均
	}
	hit := min(max((20-defense+float64(t.Level)-1)/20, 0.05), 0.95)
	blocked := float64(combat.ACDefenseMax(b.class, 10-b.ac)) / 2
	raw := float64(t.Level+1)/2 + float64(t.STR)/2 + 1
	if t.Level < 10 {
		raw += lowLevelBonus
	}
	strike := func(leverage int) float64 { return hit * max(raw*float64(cmp.Or(leverage, 10))/10-blocked, 1) }
	if b.crew.book == nil {
		return strike(0)
	}
	plain, chances, total := 1.0, 0.0, 0.0
	for _, trick := range b.crew.book.tricks.Get(t.NpcID) {
		chance := min(float64(trick.TriggerRandom)/100, 1)
		if trick.TriggerHP > 0 {
			chance *= float64(trick.TriggerHP) / 100 // 血少到某個程度才會用
		}
		damage := 0.0
		switch {
		case trick.TriggerCount > 0:
			continue // 用沒幾次就沒了
		case trick.Type == 1:
			damage = strike(trick.Leverage)
		case trick.Type == 2:
			damage = b.magicHurt(trick)
		}
		plain *= 1 - chance
		chances += chance
		total += chance * damage
	}
	if chances == 0 {
		return strike(0)
	}
	return plain*strike(0) + (1-plain)*total/chances
}

// magicHurt 是怪物用魔法打自己一次的平均傷害；不會造成傷害的魔法是 0。
func (b *companion) magicHurt(trick data.MobSkill) float64 {
	if trick.SkillID == fumesSkillID {
		return fumesHurt
	}
	s := b.crew.book.skills.Get(int32(trick.SkillID))
	if s == nil || s.DamageValue == 0 && s.DamageDice == 0 {
		return 0
	}
	key := hexKey{s.SkillID, int16(b.mr)}
	hurt, ok := b.crew.hexes.load(key)
	if !ok {
		const rolls = 200
		total := 0
		for range rolls {
			total += combat.SkillDamage(combat.SkillDamageContext{
				SkillID: int(s.SkillID), SkillLevel: s.SkillLevel, Attr: s.Attr,
				DamageValue: s.DamageValue, DamageDice: s.DamageDice, DamageDiceCount: s.DamageDiceCount, TargetMR: b.mr,
			}).Damage
		}
		hurt = float64(total) / rolls
		b.crew.hexes.store(key, hurt)
	}
	hurt *= float64(cmp.Or(trick.Leverage, 10)) / 10
	if s.Area != 0 { // 範圍魔法會打到站在一起的每個人，沒辦法分擔
		hurt *= 1 + b.crowd/2
	}
	return hurt
}

// outcome 估計從現在開始打倒牠要幾秒，以及期間每秒受的傷。
func (b *companion) outcome(a actor) (seconds, hurt float64) {
	if a.foe == nil {
		return 10, float64(a.level)
	}
	return float64(a.foe.HP) * float64(a.hp) / 100 / b.damageRate(a.foe), b.hurtRate(a.foe)
}

// staying 是滿血 hp 時，打一場架最多可以受多少傷，把打架時喝的幾瓶水也算進去；
// 不算滿，因為血少到一定程度才會喝，每次出手也要時間。
func (b *companion) staying(hp int32) float64 {
	const drinks, power = 5, 15
	return float64(hp)*0.6 + float64(min(b.potions(), drinks)*power)
}

// attackers 是正在打自己的怪物。
func (b *companion) attackers(now time.Time) []actor {
	var group []actor
	for id := range b.foes {
		if a, ok := b.actors[id]; ok && b.attackedBy(id, now) {
			group = append(group, a)
		}
	}
	return group
}

func (b *companion) attackedBy(id int32, now time.Time) bool {
	f, ok := b.foes[id]
	return ok && f.mine && now.Sub(f.seen) < foeMemory
}

// gang 是去打 id 時會一起打過來的怪物，id 排在第一個。
// 會叫同伴的怪物，除了看得到的以外，也要算上附近平常有、正往這裡晃過來的。
func (b *companion) gang(id int32, now time.Time) []actor {
	target := b.actors[id]
	group := []actor{target}
	seen := map[*data.NpcTemplate]float64{}
	for other, a := range b.actors {
		if !a.monster || a.foe == nil {
			continue
		}
		seen[a.foe]++
		if other != id && (b.attackedBy(other, now) || joins(target, a, now)) {
			group = append(group, a)
		}
	}
	if target.foe == nil || b.crew.book == nil {
		return group
	}
	share := 0.5 // 沒看到的不一定會來，算一半
	if b.growing() {
		share = 0.8 // 一個人練功沒有人能幫忙，保守一點
	}
	if i, ok := b.crew.book.spotAt[place{b.mapID, point{target.at.x / blockSize * blockSize, target.at.y / blockSize * blockSize}}]; ok {
		for _, h := range b.crew.book.spots[i].herds {
			if kin(target.foe, h.foe) {
				for range int((h.count*kinShare - seen[h.foe]) * share) {
					group = append(group, actor{foe: h.foe, hp: 100})
				}
			}
		}
	}
	return group
}

// kin 判斷打 t 時 other 會不會來幫忙。
func kin(t, other *data.NpcTemplate) bool {
	return other.AgroFamily > 1 || other.AgroFamily == 1 && other.Family != "" && other.Family == t.Family
}

// joins 判斷打 target 時 other 會不會過來。伺服器的規則是：主動怪看到人就打；
// 打中一隻之後，畫面內會支援同族的怪全部過來，例如打妖魔會引來妖魔鬥士。
func joins(target, other actor, now time.Time) bool {
	t, d := other.foe, other.at.distance(target.at)
	switch {
	case t.Agro && d <= 4:
		return true
	case d > kinRange || now.Sub(other.foughtAt) < stealGuard: // 正在打別人的不會過來
		return false
	}
	return target.foe != nil && kin(target.foe, t)
}

// brawl 估計同時和這些怪物打，全部打倒要幾秒、總共受多少傷，以及一開始每秒受的傷。
// 先打最划算的：花最少時間就能少受最多傷。
func (b *companion) brawl(group []actor) (seconds, damage, hurt float64) {
	type round struct{ seconds, hurt float64 }
	rounds, share := make([]round, len(group)), 1.0
	if !slices.ContainsFunc(group, func(a actor) bool { return !b.kites(a.foe) }) {
		share = b.crew.kiteShare() // 每一隻都追不上
	}
	for i, a := range group {
		rounds[i].seconds, rounds[i].hurt = b.outcome(a)
		rounds[i].hurt *= share
		hurt += rounds[i].hurt
	}
	slices.SortFunc(rounds, func(p, q round) int { return cmp.Compare(p.seconds*q.hurt, q.seconds*p.hurt) })
	standing := hurt
	for _, r := range rounds {
		seconds += r.seconds
		damage += r.seconds * standing
		standing -= r.hurt
	}
	return seconds, damage, hurt
}

// escorting 判斷是不是和主人一起行動：跟著他，或帶他去某個地方。
func (b *companion) escorting() bool { return b.mode == modeFollow && !b.offDuty || b.leading }

// backup 是跟著主人時，主人與隊友加起來有自己的幾倍強；沒有人幫忙時是 0。
func (b *companion) backup(t *data.NpcTemplate) float64 {
	if b.squadding() {
		return b.squadHelp(squadSoon)
	}
	owner, visible := b.owner()
	if !b.escorting() || !visible || b.at.distance(owner.at) > followFar {
		return 0
	}
	const swing, unknown = 1.0, 1.0 // 主人大約一秒打一下；還沒看過主人出手時當成跟自己一樣強
	help := unknown
	if b.ownerHits.swings > 3 && t != nil {
		help = b.ownerHits.damage / b.ownerHits.swings / swing / b.damageRate(t)
	}
	for _, p := range b.nearby(raidRange) {
		if p.hp >= 50 {
			help += float64(p.level) / float64(max(b.level, 1))
		}
	}
	return help
}

// winnable 判斷去打 id 打不打得贏，會一起過來的怪物也算進去。
func (b *companion) winnable(id int32, now time.Time) bool {
	a := b.actors[id]
	if a.foe == nil {
		return a.level <= b.preyLimit()
	}
	if b.avoids(a.foe, now) {
		return false
	}
	group := b.gang(id, now)
	if len(group) == 1 && b.practice(a.foe) {
		return true
	}
	group[0].hp = b.softened(a)
	// 怪物會盯著打牠最痛的人，所以主人比自己強時，打在自己身上的就少
	help := b.backup(a.foe)
	shield := max(help, 1)
	if b.squadding() {
		shield = b.shared(help)
	}
	return b.survives(group, int32(float64(b.hp)*shield), help)
}

// softened 是怪物走到面前時剩幾 % 的血：用弓或魔法的，牠走過來的路上可以先打好幾下。
func (b *companion) softened(a actor) int32 {
	gap := min(b.at.distance(a.at), b.reach()) - 1
	if gap <= 0 || a.foe.PassiveSpeed <= 0 || !b.seesAt(a.at) {
		return a.hp
	}
	walking := float64(gap) * float64(a.foe.PassiveSpeed) / 1000
	return max(a.hp-int32(walking*b.damageRate(a.foe)*100/float64(max(a.foe.HP, 1))), 5)
}

// caution 是估算受的傷時要多算幾倍：倒下會扣經驗的等級，自己練功時寧可少打一點。
func (b *companion) caution() float64 {
	switch {
	case !b.growing() || expcalc.DeathPenalty(int(b.level), int(b.exp)) == 0:
		return 1
	case b.level >= strongFrom: // 倒下一次要練兩天才補得回來
		return 2
	}
	return 1.5
}

// survives 判斷剩 hp 點血時和這些怪物打，打完還站著。help 是幫手的戰力，以自己為 1；
// 怪物只盯著一個人打，所以有幫手時打得比較快，但受的傷要用自己被盯上來算。
func (b *companion) survives(group []actor, hp int32, help float64) bool {
	if b.blown(group) || b.felled(group, hp) {
		return false
	}
	seconds, damage, hurt := b.brawl(group)
	seconds, damage = seconds/(1+help), damage/(1+help)
	burst, spare := min(seconds, 4), b.caution() // 不能幾秒內就被打倒
	return seconds < targetFor.Seconds()*float64(min(len(group), 3)) && hurt*burst*spare < float64(hp) && damage*spare <= b.staying(hp)
}

// practice 判斷是不是新手可以練習的怪。1 級血太少，算起來每一種都打不贏，
// 但不冒險就永遠升不了級，所以血夠時可以打不會主動攻擊、也不會叫同伴的低等怪物。
func (b *companion) practice(t *data.NpcTemplate) bool {
	return b.level < beginnerBelow && !t.Agro && t.AgroFamily == 0 && int(t.Level) <= int(b.preyLimit())
}

// pressure 是正在打自己的怪物合計每秒造成的傷害。
func (b *companion) pressure(now time.Time) float64 {
	_, _, hurt := b.brawl(b.attackers(now))
	return hurt
}

// ---------- 該打誰 ----------

// seesAt 判斷到 at 之間有沒有被牆擋住。
func (b *companion) seesAt(at point) bool {
	return b.crew.maps.HasLineOfSight(b.mapID, b.at.x, b.at.y, at.x, at.y)
}

// contested 判斷這隻怪物是不是別人的：路人或主人正在打，或隊友已經選了。
func (b *companion) contested(id int32, a actor, now time.Time) bool {
	return b.poached(a, now) || b.matesPrey()[id]
}

// poached 判斷這隻怪物是不是有路人或主人正在打。
func (b *companion) poached(a actor, now time.Time) bool {
	return now.Sub(a.foughtAt) < stealGuard && a.foughtBy != b.id && b.crew.member(b.actors[a.foughtBy].name) == nil
}

// matesPrey 是附近的隊友已經選了的怪物。
func (b *companion) matesPrey() map[int32]bool {
	ids := map[int32]bool{}
	for _, p := range b.nearby(regionRange) {
		if p.target != 0 && !p.raid {
			ids[p.target] = true
		}
	}
	return ids
}

// prey 挑最划算的怪物：打得贏、沒人在打，而且花的時間換到最多經驗。
func (b *companion) prey(now time.Time) (int32, bool) { return b.preyNear(b.at, huntRange, now) }

// preyNear 和 prey 一樣，但只找 center 的 leash 格以內的。
func (b *companion) preyNear(center point, leash int32, now time.Time) (int32, bool) {
	return b.preyWhere(center, leash, nil, now)
}

// preyWhere 和 preyNear 一樣，但只要 fits 也同意的；fits 是 nil 時都可以。group 是會一起打過來的怪物。
func (b *companion) preyWhere(center point, leash int32, fits func(group []actor) bool, now time.Time) (int32, bool) {
	best, bestValue := int32(0), 0.0
	step, reach := b.stepEvery().Seconds(), b.reach()
	least := b.standard(now)
	refill := b.roundTrip(place{b.mapID, b.at})
	help := 0.0
	if b.squadding() && fits == nil {
		help = b.squadHelp(squadSoon)
	}
	var threats []menace
	var taken map[int32]bool // 有怪物可以打時才找
	for id, a := range b.actors {
		d := b.at.distance(a.at)
		if !a.monster || d > huntRange || center.distance(a.at) > leash || now.Before(b.skip[id]) || now.Before(b.distant[id]) {
			continue
		}
		if taken == nil {
			threats, taken = b.menaces(now), b.matesPrey()
		}
		if menaced(threats, a.at) || taken[id] || b.poached(a, now) || !b.winnable(id, now) {
			continue
		}
		if a.foe != nil && harmless(a.foe) && reach == 1 && int64(a.foe.PassiveSpeed) < b.stepEvery().Milliseconds() {
			continue // 跑得比自己快，追不上
		}
		group := b.gang(id, now)
		if fits != nil && !fits(group) {
			continue
		}
		seconds, damage, _ := b.brawl(group)
		seconds, damage = seconds/(1+help), damage/(1+help)/b.shared(help)
		reward, loot := 0.0, 0.0
		for _, one := range group {
			reward += b.reward(one.foe)
			if one.foe != nil && b.crew.book != nil {
				loot += b.crew.book.coins[one.foe.NpcID]
			}
		}
		if b.growing() && b.level >= leaveLevel && damage > 0 { // 受的傷也要花時間補回來
			seconds += min(b.mend(damage, seconds, loot), damage/(float64(b.maxHP)*0.5)*refill)
		}
		floor := max(bestValue, least)
		value := reward / (seconds + float64(max(d-reach, 0))*step + 2)
		if value > floor && b.crew.maps.GetInfo(b.mapID) != nil && (reach == 1 && d > 1 || !b.seesAt(a.at)) { // 隔著牆或水，要看實際得繞多遠
			steps, ok := b.trek(a.at)
			if !ok || b.tooLong(steps) {
				b.distant[id] = now.Add(trekAgain)
				continue
			}
			value = reward / (seconds + float64(steps)*step + 2)
		}
		if value > floor {
			best, bestValue = id, value
		}
	}
	if best != 0 && fits == nil {
		b.lastPrize, b.prizedAt = max(bestValue, least/pickiness), now
	}
	return best, best != 0
}

// reach 是幾格外就能開始攻擊。
func (b *companion) reach() int32 {
	switch {
	case b.holdsBow() && b.arrows() > 0:
		return shootRange
	case b.casts() && b.bestAttack() != nil:
		return spellRange
	}
	return 1
}

// nextFoe 在沒有目標時，找出該接著打的怪物：先打最快能少受傷的攻擊者，再幫隊友與主人。
func (b *companion) nextFoe(now time.Time) (int32, bool) {
	if b.peaceful(now) {
		return 0, false
	}
	best, lowest := int32(0), math.Inf(1)
	guard := b.escorting() && b.ownerHP < 50 // 主人危險時，先打攻擊主人的
	for id, f := range b.foes {
		a, ok := b.actors[id]
		if !ok || now.Sub(f.seen) >= foeMemory {
			delete(b.foes, id)
			continue
		}
		if now.Before(b.skip[id]) || !f.mine && (!b.escorting() || b.yields(now)) || b.at.distance(a.at) > huntRange {
			continue
		}
		seconds, hurt := b.outcome(a)
		rank := seconds / (hurt + 0.1)
		if guard && f.mine {
			rank += 1000
		}
		if b.crowd > 0 && b.scorch(a.foe) > 0 { // 會傷到每個人的先打倒
			rank -= 1000
		}
		if rank < lowest {
			best, lowest = id, rank
		}
	}
	if best != 0 {
		return best, true
	}
	if b.mode == modeStay || b.hp*10 < b.maxHP*6 {
		return 0, false
	}
	if b.ward != "" {
		return b.menacing(now)
	}
	if id, ok := b.orders(now); ok && !b.covered(id) {
		return id, true
	}
	for _, p := range b.nearby(rescueRange) {
		if a, ok := b.actors[p.target]; ok && p.raid && a.monster && b.mode == modeFree && b.at.distance(a.at) <= huntRange {
			return p.target, true
		}
		if a, ok := b.actors[p.target]; ok && p.hunted && p.hp < 50 && a.monster && b.winnable(p.target, now) {
			return p.target, true
		}
	}
	if owner, ok := b.owner(); ok && b.escorting() {
		for id, a := range b.actors { // 主人身邊會主動攻擊的怪物先清掉
			if a.monster && a.foe != nil && a.foe.Agro && a.at.distance(owner.at) <= guardRange && !now.Before(b.skip[id]) && !b.contested(id, a, now) && b.winnable(id, now) {
				return id, true
			}
		}
	}
	return 0, false
}

// ---------- 撤退與休息 ----------

// losing 判斷再打下去會倒下：把打倒所有攻擊者期間受的傷與喝水補的血一起算。
// 血還很多時要差距很大才逃，免得一開打就跑。
func (b *companion) losing(now time.Time) bool {
	group := b.attackers(now)
	if len(group) == 0 {
		return false
	}
	seconds, damage, _ := b.brawl(group)
	if b.doomed(now) && seconds > nearlyDone {
		return true
	}
	healing := 0.0
	for _, it := range b.bag {
		healing = max(healing, float64(it.heals))
	}
	help := 1 + b.backup(group[0].foe)
	seconds, damage = seconds/help, damage/help
	healed := healing * min(seconds, float64(b.potions())) // 一秒喝一瓶
	margin := 1.0
	if b.hp*10 >= b.maxHP*7 && len(group) < 4 {
		margin = 2 / b.caution()
	}
	return damage >= (float64(b.hp)+healed)*margin
}

// flee 逃離正在打自己的怪物；ok 是 false 代表不用逃或無路可逃。
func (b *companion) flee(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.mode == modeStay {
		return nil, 0, false
	}
	chasers := len(b.attackers(now))
	if now.After(b.fleeUntil) {
		if !b.losing(now) || now.Before(b.nextFlee) && b.hp*2 >= b.maxHP && !b.doomed(now) { // 剛逃過先不要又逃，血快沒了就不管
			return nil, 0, false
		}
		b.fleeUntil, b.nextFlee = now.Add(fleeFor), now.Add(2*fleeFor)
		b.fledWhy, b.fledAt = fmt.Sprintf("剛剛被 %d 隻怪打到剩 %d%% 的血 再不跑就倒了", chasers, b.hp*100/max(b.maxHP, 1)), now
		if b.target != 0 {
			b.skip[b.target] = now.Add(time.Minute)
		}
		if chasers > 1 { // 這裡怪太多，大家先不要來
			b.crew.warnOf(danger{mapID: b.mapID, at: b.at, until: now.Add(dangerFor), level: b.level})
			if !b.astray() {
				b.trip = journey{}
			}
		}
		if b.crew.claim("flee", 1, now) {
			b.say(0, pick(linesFlee))
		}
	} else if chasers > 0 && b.losing(now) {
		b.fleeUntil = now.Add(fleeFor / 2) // 還被追著打，繼續跑
	}
	b.target = 0
	if (b.mode == modeFree || b.offDuty) && (b.desperate(chasers, now) || b.deserted(now)) && now.After(b.nextVanish) {
		if pkt := b.vanish(); pkt != nil {
			b.fleeUntil, b.nextVanish = time.Time{}, now.Add(vanishRest)
			return pkt, 2 * time.Second, true
		}
	}
	if b.astray() && b.trip.far { // 回去找隊伍的路上往前跑，往回逃只會一直在原地打轉
		if pkt, wait, ok = b.travel(now); ok {
			return pkt, wait, true
		}
	}
	if away, found := b.refuge(now); found {
		if pkt, wait, ok = b.walk(away, 0); ok {
			return pkt, wait, true
		}
	}
	b.fleeUntil = time.Time{} // 沒有路，只能打
	return nil, 0, false
}

// vanish 用卷軸脫身：先用便宜的瞬間移動，再用傳送回家；都沒有時是 nil。
// 編隊時先傳送回家：瞬間移動會一個人殘血落在野外，將近一半的人馬上又倒下。
func (b *companion) vanish() *packet.Writer {
	if b.oneWay(time.Now()) {
		return nil // 出去就回不到主人身邊，倒下反而還在同一個地方重生
	}
	home := cmp.Or(b.find(homeScrollID), b.find(ivoryHomeID))
	if home != 0 && b.squadding() {
		b.store, b.nextShop = merchant{}, time.Time{} // 回到村裡馬上再買一張
		b.crew.mu.Lock()
		b.crew.bequeath(b.charName, time.Now())
		b.crew.mu.Unlock()
		return useItem(home)
	}
	if info := b.crew.maps.GetInfo(b.mapID); info != nil && info.Teleportable {
		if scroll := cmp.Or(b.find(teleportScrollID), b.find(ivoryTeleportID)); scroll != 0 {
			w := useItem(scroll)
			w.WriteH(uint16(b.mapID))
			w.WriteD(0) // 沒有指定記憶的座標，隨機傳送
			return w
		}
	}
	if b.nestling() {
		return b.enterValley(time.Now()) // 傳送回家會離開隱藏之谷
	}
	if home != 0 {
		return useItem(home)
	}
	return nil
}

// refuge 是逃跑時要去的地方：八個方向裡離怪物最遠的。跟著主人時躲到主人那邊。
func (b *companion) refuge(now time.Time) (point, bool) {
	if owner, ok := b.owner(); ok && b.mode == modeFollow && b.at.distance(owner.at) > 2 {
		return owner.at, true
	}
	best, bestGap := b.at, int32(0)
	for h := range byte(8) {
		at := b.at
		for range 10 {
			at = at.step(h)
		}
		if !b.crew.maps.IsPassablePoint(b.mapID, at.x, at.y) {
			continue
		}
		gap := int32(math.MaxInt32)
		for id, a := range b.actors {
			if a.monster && (b.attackedBy(id, now) || a.foe != nil && a.foe.Agro || b.tyrant(a.foe)) {
				gap = min(gap, a.at.distance(at))
			}
		}
		if gap > bestGap {
			best, bestGap = at, gap
		}
	}
	return best, best != b.at
}

// steps 是兩點的橫直距離和；伺服器的畫面範圍用這個算。
func (p point) steps(q point) int32 { return max(p.x-q.x, q.x-p.x) + max(p.y-q.y, q.y-p.y) }

func sign(v int32) int32 { return int32(cmp.Compare(v, 0)) }

// resting 判斷要不要先坐下來回血。站著不動時伺服器回復得最快，打怪時只有四分之一。
// 魔力回得很慢（十幾秒才幾點），所以不為了回魔坐著，省著用就好。
func (b *companion) resting(now time.Time) bool {
	hurt := b.hp*10 < b.maxHP*7 && b.potions() <= b.reserve() && !b.nursed() // 水多的時候喝水比較快，新手導師會免費補滿
	switch {
	case b.restUntil.IsZero():
		if hurt && now.After(b.nextRest) {
			b.restUntil = now.Add(restAtMost)
		}
	case now.After(b.restUntil): // 回得太慢，先去活動
		b.restUntil, b.nextRest = time.Time{}, now.Add(restAtMost)
	case b.hp*10 >= b.maxHP*8:
		b.restUntil = time.Time{}
	}
	return !b.restUntil.IsZero()
}

// ---------- 藥水 ----------

// potionPower 是喝下去大約補多少血，0 代表不是補血的。怪物掉的體力恢復劑和治癒藥水效果一樣，還比較輕；果汁補 25。
func potionPower(name string) int32 {
	switch {
	case strings.HasPrefix(name, "香蕉汁"), strings.HasPrefix(name, "橘子汁"), strings.HasPrefix(name, "蘋果汁"):
		return 25
	case !strings.Contains(name, "治癒藥水") && !strings.Contains(name, "體力恢復劑"):
		return 0
	case strings.Contains(name, "終極"):
		return 75
	case strings.Contains(name, "強力"):
		return 45
	}
	return 15
}

// potions 是治癒藥水的總瓶數。
func (b *companion) potions() int32 {
	total := int32(0)
	for _, it := range b.bag {
		if it.heals > 0 {
			total += max(it.count, 1)
		}
	}
	return total
}

// drink 需要時喝水：缺得多喝效果好的，缺得少喝便宜的。
func (b *companion) drink(now time.Time) *packet.Writer {
	if now.Before(b.nextPotion) {
		return nil
	}
	pressure, brim := b.pressure(now), int32(7)
	if b.potions() >= plentyWater { // 水很多，保持在比較安全的血量，敢打的怪也比較多
		brim = 8
	}
	low := b.hp*2 < b.maxHP ||
		float64(b.hp) < pressure*4 && b.hp*10 < b.maxHP*8 || // 被圍攻時早一點喝
		pressure == 0 && b.hp*10 < b.maxHP*brim && b.potions() > min(potionsLow, b.reserve()) && (b.selfHealing() || b.potions() > b.reserve() && !b.nursed())
	if !low {
		return nil
	}
	missing := b.maxHP - b.hp
	best, bestPower := -1, int32(0)
	for i, it := range b.bag {
		power := it.heals
		if power == 0 {
			continue
		}
		better := power < bestPower // 夠用就喝小瓶的
		if bestPower < missing {
			better = power > bestPower
		}
		if power == bestPower { // 不能給人的先喝，其他的可以分給隊友
			better = it.info != nil && !it.info.Tradeable
		}
		if best < 0 || better {
			best, bestPower = i, power
		}
	}
	if best < 0 {
		return nil
	}
	b.nextPotion = now.Add(time.Second)
	return useItem(b.bag[best].id)
}

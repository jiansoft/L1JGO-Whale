package main

import (
	"math"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/combat"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/skillcalc"
	"github.com/l1jgo/server/internal/world"
)

// ============================================================
// 陪玩機器人的魔法：學什麼、什麼時候放哪一個
// ============================================================

// buffGroups 是會自己施放的輔助魔法。同一組效果會互相取代，後面的比較好，只放學會的最後一個。
var buffGroups = [][]int32{
	{3}, {21}, {8, 12, 48}, {26}, {42}, {43, 54}, {79}, // 法師
	{88},                // 騎士
	{117}, {114}, {115}, // 王族：命中大多已經到頂，加傷害的先放
	{102}, {107}, {99}, {101}, {109}, {110}, // 黑暗妖精：燃燒鬥志有三分之一的機率多一半傷害
	{149, 156, 166}, {150}, // 妖精：弓的傷害、走路加速
	{186}, {181}, {191}, // 龍騎士：血之渴望和勇敢藥水一樣加快攻擊
	{201}, {206}, {211}, {216}, // 幻術師
}

// itemBuffs 是施放在裝備上的魔法：擬似魔法武器、暗影之牙與鎧甲護持。
var itemBuffs = map[int32]world.EquipSlot{12: world.SlotWeapon, 107: world.SlotWeapon, 21: world.SlotArmor}

// bowBuffs 是拿弓才有用的魔法，braveBuffs 是會蓋掉勇敢類藥水的走路加速。
var (
	bowBuffs   = []int32{149, 156, 166}
	braveBuffs = []int32{101, 150}
)

// visions 是幻術師開打前替自己放的幻覺，可以同時存在：化身多 10 點傷害、歐吉多 4 點、巫妖多 2 點魔攻。
var visions = []int32{avatarID, ogreID, 209}

// healSpells 由弱到強。
var healSpells = []int32{1, 19, 35}

const (
	turnUndeadID  = 18  // 起死回生術：有機率讓不死系怪物直接倒下
	ogreID        = 204 // 幻覺：歐吉：一分鐘內每下多 4 點傷害、命中加 4
	avatarID      = 219 // 幻覺：化身：一分鐘內每下多 10 點傷害
	bodyToMindID  = 130 // 心靈轉換：用血量換魔力
	tripleArrowID = 132 // 三重矢：一次射三箭

	ogreBonus = 4
)

// oddAttacks 是不當成一般攻擊用的魔法：火牢要指定地點，會心一擊用光魔力，
// 屠宰者與疼痛的歡愉要配合別的條件。
var oddAttacks = []int32{58, 108, 187, 218}

// learnable 判斷是不是玩家學得到的魔法。同一份資料裡還有怪物專用的技能，編號與等級對不起來。
func learnable(s *data.SkillInfo) bool {
	return s.SkillLevel >= 1 && s.SkillLevel <= len(spellbook{}) && int(s.SkillID-1)/8+1 == s.SkillLevel
}

func attackSpell(s *data.SkillInfo) bool {
	const typeAttack = 64
	return s.Type == typeAttack && s.Target == "attack" && s.ItemConsumeID == 0 && !slices.Contains(oddAttacks, s.SkillID)
}

// spellReach 是幾格內放得到。
func spellReach(s *data.SkillInfo) int32 {
	if s.SkillID == tripleArrowID {
		return shootRange
	}
	return min(int32(max(s.Ranged, 1)), spellRange)
}

// spellbook 是學會的魔法：每個位元組一級，每個位元是該級的一個魔法。
type spellbook [28]byte

func (k spellbook) has(s *data.SkillInfo) bool {
	return s != nil && s.SkillLevel >= 1 && s.SkillLevel <= len(k) && k[s.SkillLevel-1]&byte(s.IDBitmask) != 0
}

// learnSpells 讀取魔法清單封包：每個位元組是一級，每個位元是該級的一個魔法。
func (b *companion) learnSpells(r *packet.Reader) {
	_ = r.ReadC()
	for level := range b.spells {
		if r.Remaining() == 0 {
			return
		}
		b.spells[level] |= r.ReadC()
	}
}

func (b *companion) knows(s *data.SkillInfo) bool { return b.spells.has(s) }

// ---------- 傷害 ----------

// spellKey 是估算魔法傷害的條件。
type spellKey struct {
	skill, npcID int32
	intel, sp    int16
	magic        int16 // 武器的魔法傷害加成
	wis          int16 // 只有心靈破壞看精神
}

// undying 是起死回生術對這種怪物有效的機率。
func (b *companion) undying(t *data.NpcTemplate) float64 {
	if t == nil || !t.EffectiveTurnUndeadable() || t.UndeadType != data.UndeadNone && t.UndeadType != data.UndeadNormal && t.UndeadType != data.UndeadBoss {
		return 0
	}
	const dice, highest = 4, 90 // 每一點魔攻擲一顆七面骰，平均 4 點
	return float64(min(max(dice*(b.sp+1)-int(t.MR), 0), highest)) / 100
}

// spellGain 是對這隻怪物放一次魔法，平均能打掉多少血。
func (b *companion) spellGain(s *data.SkillInfo, a actor) float64 {
	if s.SkillID == turnUndeadID {
		return b.undying(a.foe) * remaining(a)
	}
	return min(b.spellPower(s, a.foe), remaining(a))
}

// spellPower 是這個魔法打這種怪物的平均傷害，用伺服器的公式擲骰估算；t 是 nil 時不算抗魔。
func (b *companion) spellPower(s *data.SkillInfo, t *data.NpcTemplate) float64 {
	if s.SkillID == turnUndeadID {
		if t == nil {
			return 0
		}
		return b.undying(t) * float64(t.HP)
	}
	if s.SkillID == tripleArrowID {
		if !b.holdsBow() || b.arrows() < 3 {
			return 0
		}
		return 3 * b.hitDamage(t)
	}
	magic := 0
	if i := b.wearing(world.SlotWeapon); i >= 0 {
		magic = b.bag[i].info.MagicDmgMod
	}
	return b.spellHurt(s, t, b.intel, b.sp, magic)
}

// 傷害照固定算式、不用擲骰的魔法，和還要看精神的魔法。
const (
	mindBreakID    = 207
	joyOfPainID    = 218
	criticalBlowID = 108
)

// spellHurt 是智力 intel、魔攻 sp、武器魔法加成 magic 時，這個魔法打這種怪物的平均傷害。
func (b *companion) spellHurt(s *data.SkillInfo, t *data.NpcTemplate, intel, sp, magic int) float64 {
	key := spellKey{skill: s.SkillID, intel: int16(intel), sp: int16(sp), magic: int16(magic)}
	ctx := combat.SkillDamageContext{
		SkillID: int(s.SkillID), SkillLevel: s.SkillLevel, Attr: s.Attr,
		DamageValue: s.DamageValue, DamageDice: s.DamageDice, DamageDiceCount: s.DamageDiceCount,
		AttackerINT: intel, AttackerWIS: b.wis, AttackerSP: sp, AttackerWeaponMagicDmg: magic,
		AttackerHP: int(b.hp), AttackerMaxHP: int(b.maxHP), AttackerMP: int(b.mp),
	}
	if t != nil {
		key.npcID = t.NpcID
		ctx.TargetMR, ctx.TargetMP = int(t.MR), int(t.MP)
		ctx.TargetFireRes, ctx.TargetWaterRes, ctx.TargetWindRes, ctx.TargetEarthRes = int(t.FireRes), int(t.WaterRes), int(t.WindRes), int(t.EarthRes)
	}
	switch s.SkillID {
	case joyOfPainID, criticalBlowID: // 看當下的血量、魔力，算一次就是答案
		return float64(combat.SkillDamage(ctx).Damage)
	case mindBreakID:
		key.wis = int16(b.wis)
	}
	power, ok := b.crew.spells.load(key)
	if !ok {
		const rolls = 2000 // 要分得出差一點點的兩把法杖；結果會記住，不會一直算
		total := 0
		for range rolls {
			total += combat.SkillDamage(ctx).Damage
		}
		power = float64(total) / rolls
		b.crew.spells.store(key, power)
	}
	return power
}

// spellRate 是用魔法打這種怪物平均每秒的傷害；魔力連放三次都不夠的不算。
func (b *companion) spellRate(t *data.NpcTemplate) float64 {
	if b.crew.book == nil {
		return 0
	}
	best := 0.0
	for _, s := range b.crew.book.attacks {
		if b.knows(s) && b.mp >= int32(s.MpConsume)*3 && b.affordable(s) {
			best = max(best, b.spellPower(s, t))
		}
	}
	return best / spellPause.Seconds()
}

// manaFor 是用魔法打倒這種怪物要多少魔力；不靠魔法的職業是 0。
func (b *companion) manaFor(t *data.NpcTemplate) float64 {
	if !b.casts() {
		return 0
	}
	cheapest := math.Inf(1)
	for _, s := range b.crew.book.attacks {
		if !b.knows(s) {
			continue
		}
		if power := b.spellPower(s, t); power > 0 {
			cheapest = min(cheapest, float64(s.MpConsume)*math.Ceil(float64(t.HP)/power))
		}
	}
	if math.IsInf(cheapest, 1) {
		return 0
	}
	return cheapest
}

// affordable 判斷魔力夠不夠放攻擊魔法。靠魔法打怪的職業留一次治癒的魔力，其他職業留一半補血。
func (b *companion) affordable(s *data.SkillInfo) bool {
	reserve := int32(0)
	if heal := b.bestHeal(); heal != nil {
		reserve = b.maxMP / 2
		if b.casts() {
			reserve = int32(heal.MpConsume)
		}
		if p, ok := b.captainPost(time.Now()); ok && p.water < frontDry { // 隊長沒水喝，一次治癒抵得過一瓶水，魔力都留給他
			reserve = b.maxMP
		}
	}
	reserve = max(reserve, b.pledge)
	return b.mp-int32(s.MpConsume) >= reserve && (s.HpConsume == 0 || int32(s.HpConsume) < b.hp/4)
}

// nuke 挑這時候打 id 最划算的攻擊魔法：能一發打倒就用省魔力的，魔力越少越省著用。
// 範圍魔法打中的怪物都會過來，所以只有全部加起來也打得贏時才用。
func (b *companion) nuke(id int32, now time.Time) *data.SkillInfo {
	if b.crew.book == nil {
		return nil
	}
	enemy := b.actors[id]
	thrift := 0.2 + 1 - float64(b.mp)/float64(max(b.maxMP, 1)) // 一點魔力當成多少傷害
	var best *data.SkillInfo
	bestScore := 0.0
	for _, s := range b.crew.book.attacks {
		if !b.knows(s) || !b.affordable(s) || b.at.distance(enemy.at) > spellReach(s) {
			continue
		}
		gain := b.spellGain(s, enemy)
		if s.Area > 0 {
			extra, safe := b.blast(id, s, now)
			if !safe {
				continue
			}
			gain += extra
		}
		if score := gain - thrift*float64(s.MpConsume); score > bestScore {
			best, bestScore = s, score
		}
	}
	return best
}

// remaining 是怪物剩下的血量；認不出來時當成很多。
func remaining(a actor) float64 {
	if a.foe == nil {
		return 1000
	}
	return float64(a.foe.HP) * float64(a.hp) / 100
}

// blast 估計範圍魔法多打中的傷害；safe 是 false 代表會引來打不贏的怪物。
func (b *companion) blast(id int32, s *data.SkillInfo, now time.Time) (extra float64, safe bool) {
	center := b.actors[id].at
	for other, a := range b.actors {
		if other == id || !a.monster || a.at.distance(center) > int32(s.Area) {
			continue
		}
		if !b.attackedBy(other, now) && !b.winnable(other, now) {
			return 0, false
		}
		extra += b.spellGain(s, a)
	}
	return extra, true
}

// bestAttack 是目前魔力放得出來、傷害最高的攻擊魔法。
func (b *companion) bestAttack() *data.SkillInfo {
	if b.crew.book == nil {
		return nil
	}
	var best *data.SkillInfo
	for _, s := range b.crew.book.attacks {
		if b.knows(s) && b.affordable(s) && b.spellPower(s, nil) > 0 && (best == nil || b.spellPower(s, nil) > b.spellPower(best, nil)) {
			best = s
		}
	}
	return best
}

// bestHeal 是目前放得出來最強的治癒術。
func (b *companion) bestHeal() *data.SkillInfo {
	if b.crew.book == nil {
		return nil
	}
	for _, id := range slices.Backward(healSpells) {
		if s := b.crew.book.skills.Get(id); b.knows(s) && int32(s.MpConsume) <= b.mp {
			return s
		}
	}
	return nil
}

// casts 判斷是不是靠魔法打怪：法師與幻術師，而且學會了攻擊魔法。
func (b *companion) casts() bool {
	return b.crew.book != nil && (b.class == classWizard || b.class == classIllusionist) && slices.ContainsFunc(b.crew.book.attacks, b.knows)
}

// ---------- 學魔法 ----------

// study 買下一個魔法；學魔法不用走到商人旁邊。
func (b *companion) study(now time.Time) *packet.Writer {
	s := b.nextLesson(now)
	if s == nil {
		return nil
	}
	b.lessons[s.SkillID] = now.Add(retryEvery)
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_BUYABLE_SPELL)
	w.WriteH(1)
	w.WriteD(s.SkillID)
	return w
}

// nextLesson 是現在買得起、學得會的魔法裡最有用的一個。
func (b *companion) nextLesson(now time.Time) *data.SkillInfo {
	var best *data.SkillInfo
	bestValue := 0.0
	for _, tier := range skillcalc.SpellTiers(b.class) {
		if int(b.level) < tier.MinCharLevel || !b.afford(int64(tier.Cost), 3) {
			continue
		}
		for _, s := range b.crew.book.lessons {
			if s.SkillLevel < tier.MinSkillLevel || s.SkillLevel > tier.MaxSkillLevel || b.knows(s) || now.Before(b.lessons[s.SkillID]) {
				continue
			}
			if value := b.lessonValue(s); value > bestValue {
				best, bestValue = s, value
			}
		}
	}
	return best
}

// lessonValue 是學這個魔法的好處，0 代表用不到。先學補血，再學打怪，最後才是輔助。
func (b *companion) lessonValue(s *data.SkillInfo) float64 {
	switch {
	case slices.Contains(healSpells, s.SkillID):
		return 3000
	case slices.Contains(cureSpells, s.SkillID):
		if slices.ContainsFunc(cureSpells, func(id int32) bool { return b.knows(b.crew.book.skills.Get(id)) }) {
			return 0 // 會一種就夠了
		}
		return 800
	case s.SkillID == tripleArrowID:
		return 2000
	case s.SkillID == bodyToMindID:
		return 1900 // 三重矢很耗魔力
	case s.SkillID == turnUndeadID:
		return 900
	case attackSpell(s):
		power, known := b.spellPower(s, nil), 0.0
		for _, other := range b.crew.book.attacks {
			if b.knows(other) && other.Area == s.Area {
				known = max(known, b.spellPower(other, nil))
			}
		}
		if power <= known*1.1 {
			return 0 // 比會的強不了多少，不花這個錢
		}
		return 1000 + power + float64(spellReach(s)-int32(s.MpConsume)) // 一樣強時選射程遠、省魔力的
	}
	return 500 - float64(s.SkillID)/10
}

// useful 判斷機器人會不會用這個魔法。
func useful(s *data.SkillInfo) bool {
	return attackSpell(s) || s.SkillID == turnUndeadID || s.SkillID == bodyToMindID || s.SkillID == detectionID || slices.Contains(visions, s.SkillID) || slices.Contains(healSpells, s.SkillID) || slices.Contains(cureSpells, s.SkillID) ||
		slices.ContainsFunc(buffGroups, func(g []int32) bool { return slices.Contains(g, s.SkillID) })
}

// ---------- 輔助魔法 ----------

// gifts 是會幾種能放在別人身上的輔助魔法。
func (b *companion) gifts() int {
	if b.crew.book == nil {
		return 0
	}
	count := 0
	for _, group := range buffGroups {
		for _, id := range group {
			if s := b.crew.book.skills.Get(id); b.knows(s) && s.Target == "buff" {
				count++
			}
		}
	}
	return count
}

// channel 在沒事做又滿血時，用心靈轉換把血量換成魔力。
func (b *companion) channel() *packet.Writer {
	if b.crew.book == nil || b.target != 0 || b.hp*20 < b.maxHP*19 || b.mp*2 >= b.maxMP || !b.knows(b.crew.book.skills.Get(bodyToMindID)) {
		return nil
	}
	return castSpell(bodyToMindID, b.id, b.at)
}

// cast 是對某個人放的一個魔法。
type cast struct{ skill, target int32 }

// prepared 判斷放這個輔助魔法要的材料與武器齊不齊；有勇敢類的藥水可以喝時，不放效果比較差的走路加速。
func (b *companion) prepared(s *data.SkillInfo) bool {
	switch {
	case slices.Contains(bowBuffs, s.SkillID) && !b.holdsBow():
		return false
	case slices.Contains(braveBuffs, s.SkillID) && slices.ContainsFunc(b.bag, func(it bagItem) bool {
		e := tonic(it)
		return e != nil && e.Type == "brave" && braves(e, b.class)
	}):
		return false
	}
	return s.ItemConsumeID == 0 || b.count(int32(s.ItemConsumeID)) >= int32(s.ItemConsumeCount)
}

// reagent 判斷這種材料是不是會放的輔助魔法要用的。
func (b *companion) reagent(itemID int32) bool {
	return b.crew.book != nil && slices.ContainsFunc(buffGroups, func(group []int32) bool {
		return slices.ContainsFunc(group, func(id int32) bool {
			s := b.crew.book.skills.Get(id)
			return b.knows(s) && int32(s.ItemConsumeID) == itemID
		})
	})
}

// buff 替 target 補上已經過期的輔助魔法。
func (b *companion) buff(now time.Time, target int32, at point) *packet.Writer {
	if b.crew.book == nil || b.target != 0 || b.mp*2 < b.maxMP || b.hoarding(now) {
		return nil
	}
	for _, group := range buffGroups {
		for _, id := range slices.Backward(group) {
			s := b.crew.book.skills.Get(id)
			if !b.knows(s) || !b.prepared(s) || target != b.id && s.Target != "buff" {
				continue // 有些魔法只能對自己放
			}
			aim := target
			if slot, ok := itemBuffs[id]; ok { // 目標是身上的裝備
				i := b.wearing(slot)
				if i < 0 {
					continue
				}
				aim = b.bag[i].id
			}
			key := cast{id, aim}
			if int32(s.MpConsume) <= b.mp && int32(s.HpConsume) < b.hp/4+1 && now.After(b.buffed[key]) {
				b.buffed[key] = now.Add(time.Duration(s.BuffDuration) * time.Second * 9 / 10)
				return castSpell(id, aim, at)
			}
			break
		}
	}
	return nil
}

// ---------- 替隊友施放 ----------

// auras 是王族放一次全隊都有的魔法，加傷害的先放。
var auras = []int32{117, 114}

// uplift 是「靈魂昇華」：體力與魔力上限多兩成，護衛也會放在別的血盟的人身上。
const uplift = 79

// toAnyone 是可以放在任何玩家身上的魔法（TargetTo 的位元）；沒有的話只能放給同血盟或同隊的人。
const toAnyone = 1

// blessings 是值得放在隊友身上的魔法：後面的比較好，只放學會的最後一個。
// 神聖武器只要十點魔力，隊友二十分鐘裡每一下都多一點傷害，比拿去放光箭多好幾倍。
var blessings = []struct {
	spells []int32
	fits   func(p post) bool
}{
	{[]int32{43}, func(p post) bool { return !p.fast }},
	{[]int32{8, 48}, melee},
	{[]int32{42}, melee},
	{[]int32{26}, func(p post) bool { return p.class == classElf }},
	{[]int32{uplift}, func(post) bool { return true }},
}

// melee 判斷是不是靠近身武器打怪的職業。
func melee(p post) bool {
	return p.class != classElf && p.class != classWizard && p.class != classIllusionist
}

// blessed 是某個人身上的一種魔法。
type blessed struct {
	skill int32
	name  string
}

// inspire 讓王族趁隊友都在身邊時放光環；有一半以上的人沒有了才放，只有自己一個人時省下魔力。
func (b *companion) inspire(now time.Time) *packet.Writer {
	if b.class != classRoyal || b.crew.book == nil || !b.squadding() || b.hoarding(now) {
		return nil
	}
	team := []string{b.charName}
	for name, p := range b.squad(spellRange) {
		if p.partied && p.hp > 0 {
			team = append(team, name)
		}
	}
	if len(team) < 2 || len(team)*2 < len(b.squad(squadReach))+1 {
		return nil
	}
	for _, id := range auras {
		s := b.crew.book.skills.Get(id)
		if !b.knows(s) || int32(s.MpConsume) > b.mp {
			continue
		}
		lacking := 0
		for _, name := range team {
			if now.After(b.blessings[blessed{id, name}]) {
				lacking++
			}
		}
		if lacking*2 <= len(team) {
			continue
		}
		for _, name := range team {
			b.bestow(id, name, s, now)
		}
		return castSpell(id, b.id, b.at)
	}
	return nil
}

// bless 替旁邊的隊友補上已經過期的魔法；魔力還不夠時先存著，不拿去打怪。
func (b *companion) bless(now time.Time) *packet.Writer {
	b.pledge = 0
	if b.crew.book == nil || !b.casts() && !b.warden || !b.squadding() {
		return nil
	}
	team := b.squad(spellRange)
	if b.warden { // 旁邊的人都幫
		team = b.mates(spellRange)
	}
	for id, a := range b.actors {
		p, mate := team[a.name]
		if !a.player || !mate || p.hp <= 0 {
			continue
		}
		s := b.blessing(a.name, p, now)
		if s == nil {
			continue
		}
		if int32(s.MpConsume) > b.mp || b.target != 0 {
			b.pledge = min(int32(s.MpConsume), b.maxMP/3)
			continue
		}
		b.bestow(s.SkillID, a.name, s, now)
		return castSpell(s.SkillID, id, a.at)
	}
	return nil
}

// blessing 是這個隊友現在缺的一個魔法，都還有效時是 nil。
func (b *companion) blessing(name string, p post, now time.Time) *data.SkillInfo {
	for _, group := range blessings {
		if !group.fits(p) {
			continue
		}
		for _, skill := range slices.Backward(group.spells) {
			if s := b.crew.book.skills.Get(skill); b.knows(s) && (!b.warden || s.TargetTo&toAnyone != 0) {
				if now.After(b.blessings[blessed{skill, name}]) {
					return s
				}
				break
			}
		}
	}
	return nil
}

// ogre 是目前魔力放得出來的「幻覺：歐吉」，沒學會或魔力不夠時是 nil。
func (b *companion) ogre() *data.SkillInfo {
	if b.crew.book == nil {
		return nil
	}
	if s := b.crew.book.skills.Get(ogreID); b.knows(s) && int32(s.MpConsume) <= b.mp {
		return s
	}
	return nil
}

// embolden 在開打前替自己放「幻覺：歐吉」，魔力還有一半以上時也放別的幻覺，再替一起打的隊友放歐吉。
// 幻術師力氣小，拿斧頭只有騎士一半的傷害，放了之後多三成以上，而一分鐘回的魔力剛好夠放一次。
// 怪物快倒下時先不放，留給下一隻。
func (b *companion) embolden(enemy actor, now time.Time) *packet.Writer {
	s := b.ogre()
	if s == nil || now.Before(b.nextSpell) || remaining(enemy) < 3*b.hitDamage(enemy.foe) {
		return nil
	}
	rich := b.mp*2 >= b.maxMP
	for _, id := range visions {
		v, key := b.crew.book.skills.Get(id), cast{id, b.id}
		if b.knows(v) && int32(v.MpConsume) <= b.mp && (rich || id == ogreID) && !b.holdsBow() && now.After(b.buffed[key]) {
			b.buffed[key] = now.Add(time.Duration(v.BuffDuration) * time.Second * 9 / 10)
			return castSpell(id, b.id, b.at)
		}
	}
	if !rich {
		return nil
	}
	team := b.squad(int32(s.Ranged))
	for id, a := range b.actors {
		if p, mate := team[a.name]; a.player && mate && melee(p) && p.hp > 0 && p.target != 0 && now.After(b.blessings[blessed{ogreID, a.name}]) {
			b.bestow(ogreID, a.name, s, now)
			return castSpell(ogreID, id, a.at)
		}
	}
	return nil
}

// bestow 記下某個人身上的魔法什麼時候要補。
func (b *companion) bestow(skill int32, name string, s *data.SkillInfo, now time.Time) {
	if b.blessings == nil {
		b.blessings = map[blessed]time.Time{}
	}
	b.blessings[blessed{skill, name}] = now.Add(time.Duration(s.BuffDuration) * time.Second * 9 / 10)
}

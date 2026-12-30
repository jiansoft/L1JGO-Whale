package main

import (
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

const (
	bluePotionID = 40015
	energyBookID = 40171 // 魔法書(通暢氣脈術)：法師 16 級能學
)

// used 是這個封包使用的道具；不是使用道具時是 0。
func used(w *packet.Writer) int32 {
	if w == nil || w.Bytes()[0] != packet.C_OPCODE_USE_ITEM {
		return 0
	}
	return packet.NewReader(w.RawBytes()).ReadD()
}

// casting 是這個封包放的魔法與對象；不是放魔法時是 0。
func casting(w *packet.Writer) (skill, target int32) {
	if w == nil || w.Bytes()[0] != packet.C_OPCODE_USE_SPELL {
		return 0, 0
	}
	r := packet.NewReader(w.RawBytes())
	row, column := int32(r.ReadC()), int32(r.ReadC())
	return row*8 + column + 1, r.ReadD()
}

// teach 讓機器人學會一個魔法。
func (b *companion) teach(ids ...int32) {
	for _, id := range ids {
		s := b.crew.book.skills.Get(id)
		b.spells[s.SkillLevel-1] |= byte(s.IDBitmask)
	}
}

// see 讓機器人看到旁邊的隊友。
func (b *companion) see(id int32, mate *companion) {
	b.actors[id] = actor{name: mate.charName, at: mate.at, player: true, hp: 100}
}

func TestDrinksEveryKindOfHaste(t *testing.T) {
	b, _ := squadOf(t)
	b.give(t, 910, longHasteID, 2, " (2)")
	b.give(t, 911, ivoryHasteID, 3, " (3)")
	b.wild(t, mobID, wolfID, point{b.at.x - 1, b.at.y})
	b.engage(mobID, false)
	now := time.Now()
	if got := used(b.boost(now)); got != 911 {
		t.Errorf("應該先喝時間短的，卻用了 %d", got)
	}
	b.bag = b.bag[:len(b.bag)-1]
	if got := used(b.boost(now.Add(time.Minute))); got != 910 {
		t.Errorf("強化自我加速藥水也要會喝，卻用了 %d", got)
	}
	b.haste = 1
	if got := used(b.boost(now.Add(2 * time.Minute))); got != 0 {
		t.Errorf("已經在加速了，不該再喝 %d", got)
	}
}

func TestBravePotionOnlyWorksForKnights(t *testing.T) {
	knight, archer := squadOf(t)
	now := time.Now()
	for _, b := range []*companion{knight, archer} {
		b.haste = 1
		b.give(t, 910, bravePotionID, 1, "")
		b.wild(t, mobID, wolfID, point{b.at.x - 1, b.at.y})
		b.engage(mobID, false)
	}
	if used(knight.boost(now)) != 910 {
		t.Error("騎士練功時應該喝勇敢藥水")
	}
	if got := used(archer.boost(now)); got != 0 {
		t.Error("妖精喝勇敢藥水沒有用，不該浪費")
	}
}

func TestMageDrinksBluePotion(t *testing.T) {
	knight, _ := squadOf(t)
	mage := growingCompanion(t, classWizard, 15)
	mage.crew, mage.mode, mage.mapID, mage.at = knight.crew, modeFree, 4, rally.at
	now := time.Now()
	for _, b := range []*companion{knight, mage} {
		b.give(t, 910, bluePotionID, 2, " (2)")
		b.mp, b.maxMP = 20, 140
	}
	if used(mage.replenish(now)) != 910 {
		t.Fatal("法師魔力不夠，應該喝藍色藥水")
	}
	if mage.replenish(now.Add(time.Minute)) != nil {
		t.Error("效果還在，不該再喝一瓶")
	}
	for _, class := range []int{classIllusionist, classElf} { // 效果過了再喝，換職業也一樣
		if mage.class = class; used(mage.replenish(now.Add(time.Hour))) != 910 {
			t.Errorf("職業 %d 魔力不夠，也應該喝藍色藥水", class)
		}
		clear(mage.buffed)
	}
	if knight.replenish(now) != nil {
		t.Error("騎士用不到魔力，不該喝")
	}
}

func TestReadsSpellBooks(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		class int
		level byte
		reads bool
	}{{classWizard, 16, true}, {classWizard, 15, false}, {classKnight, 40, false}} {
		b := growingCompanion(t, c.class, c.level)
		b.give(t, 910, energyBookID, 1, "")
		if got := used(b.readUp(now)) == 910; got != c.reads {
			t.Errorf("職業 %d、%d 級讀魔法書＝%v，應該是 %v", c.class, c.level, got, c.reads)
		}
		b.teach(26)
		if b.readUp(now.Add(retryEvery+time.Second)) != nil {
			t.Error("已經會的不用再讀")
		}
	}
}

func TestHandsOverWhatOnlyTeammatesCanUse(t *testing.T) {
	knight, mage := squadOf(t)
	mage.class, mage.at = classWizard, knight.at
	mage.bag = nil
	now := time.Now()
	refresh := func() {
		knight.report(now)
		mage.report(now)
		mage.march(now)
	}
	refresh()
	knight.give(t, 910, bravePotionID, 1, "")
	if id, _ := knight.present(mage.charName, knight.crew.posts[mage.charName]); id != 0 {
		t.Errorf("勇敢藥水騎士自己要喝，不該給 %d", id)
	}
	knight.give(t, 911, bluePotionID, 2, " (2)")
	if id, count := knight.present(mage.charName, knight.crew.posts[mage.charName]); id != 911 || count != 2 {
		t.Errorf("藍色藥水應該都給法師，卻給了 %d×%d", id, count)
	}
	knight.bag = knight.bag[:len(knight.bag)-1]
	knight.give(t, 912, energyBookID, 1, "")
	if id, _ := knight.present(mage.charName, knight.crew.posts[mage.charName]); id != 912 {
		t.Errorf("法師快學得會的魔法書應該給他，卻給了 %d", id)
	}
	knight.bag = knight.bag[:len(knight.bag)-1]
	knight.give(t, 913, longHasteID, 5, " (5)")
	if id, count := knight.present(mage.charName, knight.crew.posts[mage.charName]); id != 913 || count != keepHaste {
		t.Errorf("加速藥水很多，應該分兩瓶給沒有的隊友，卻給了 %d×%d", id, count)
	}
}

func TestSellsSpareHasteWhenPoor(t *testing.T) {
	b, _ := squadOf(t)
	b.give(t, 910, longHasteID, 6, " (6)")
	b.give(t, 911, adenaID, 300, "")
	it := b.bag[len(b.bag)-2]
	price := b.crew.book.pawn[b.camp][longHasteID]
	if price < 100 {
		t.Fatalf("村裡的收購價是 %d", price)
	}
	enough := (potionBagGold - 300 + price - 1) / price // 賣到買得起魔法袋就好
	if got := b.excess(it); got != enough || b.purse() != 300+price*enough {
		t.Errorf("應該賣掉 %d 瓶，卻是 %d；身上的錢算成 %d", enough, got, b.purse())
	}
	b.give(t, 912, potionBagID, 1, "")
	if got := b.excess(it); got != 6-keepHaste {
		t.Errorf("有魔法袋了，沒錢時應該賣掉 %d 瓶，卻是 %d", 6-keepHaste, got)
	}
	b.bag = b.bag[:len(b.bag)-1]
	b.bag[len(b.bag)-1].count = 5000
	if got := b.excess(it); got != 0 {
		t.Errorf("有錢時留著自己喝，不該賣 %d 瓶", got)
	}
}

func TestRoyalInspiresTheTeam(t *testing.T) {
	knight, royal := squadOf(t)
	royal.class, royal.mp, royal.maxMP = classRoyal, 30, 39
	royal.teach(114, 117)
	now := time.Now()
	refresh := func(partied bool) {
		for _, b := range []*companion{knight, royal} {
			b.partyAt = time.Time{}
			if partied {
				b.partyAt = now
			}
			b.report(now)
		}
		royal.march(now)
	}
	refresh(false)
	if royal.inspire(now) != nil {
		t.Error("還沒同隊，放了別人也沒有")
	}
	refresh(true)
	if skill, _ := casting(royal.inspire(now)); skill != 117 {
		t.Fatalf("應該先放加傷害的衝擊士氣，卻放了 %d", skill)
	}
	royal.mp = 0
	if royal.inspire(now.Add(time.Minute)) != nil {
		t.Error("沒有魔力了")
	}
	royal.mp = 30
	if skill, _ := casting(royal.inspire(now.Add(time.Minute))); skill != 114 {
		t.Errorf("衝擊士氣還有效，應該補激勵士氣，卻放了 %d", skill)
	}
	later := now.Add(30 * time.Minute)
	royal.clan = "甲盟"
	royal.teach(callClanID)
	royal.crew.hails.attend(royal.clan, later)
	royal.crew.hails.wait("困在大洞穴的人", royal.clan, later)
	if royal.inspire(later) != nil {
		t.Error("有盟友等著被叫，魔力要留著")
	}
	knight.at = point{royal.at.x + 60, royal.at.y}
	refresh(true)
	if royal.inspire(now.Add(time.Hour)) != nil {
		t.Error("隊友不在旁邊，應該省下魔力")
	}
}

func TestMageBlessesFighters(t *testing.T) {
	const knightID, archerID = 601, 602
	knight, archer := squadOf(t)
	mage := growingCompanion(t, classWizard, 14)
	mage.crew, mage.charName, mage.mode, mage.exp, mage.mapID, mage.at = knight.crew, "法師", modeFree, 40000, 4, knight.at
	mage.hp, mage.maxHP, mage.mp, mage.maxMP = 160, 160, 5, 140
	mage.teach(4, 8)
	knight.crew.members["法師"] = mage
	now := time.Now()
	for range 2 {
		for _, b := range []*companion{knight, archer, mage} {
			b.report(now)
			b.nextEnlist = time.Time{}
			b.march(now)
		}
	}
	mage.see(knightID, knight)
	mage.see(archerID, archer)
	if mage.bless(now) != nil || mage.pledge == 0 {
		t.Error("魔力不夠時應該先存著")
	}
	mage.mp = 12
	if mage.affordable(mage.crew.book.skills.Get(4)) {
		t.Error("留給隊友的魔力不該拿去打怪")
	}
	if skill, target := casting(mage.bless(now)); skill != 8 || target != knightID {
		t.Errorf("應該替騎士放神聖武器，卻對 %d 放了 %d", target, skill)
	}
	if w := mage.bless(now.Add(time.Minute)); w != nil || mage.pledge != 0 {
		t.Error("騎士已經有了，妖精用弓不需要")
	}
}

// 幻術師 15 級以後自己去希培莉亞買「幻覺：歐吉」，學會之後開打前先放。
func TestIllusionistLearnsOgre(t *testing.T) {
	const knightID, crystal = 601, 905
	knight, _ := squadOf(t)
	b := growingCompanion(t, classIllusionist, 15)
	b.crew, b.charName, b.mode, b.mapID, b.at = knight.crew, "幻術", modeFree, 4, point{32615, 32760}
	b.str, b.dex, b.intel, b.wis, b.sp, b.hp, b.maxHP, b.mp, b.maxMP = 11, 10, 17, 17, 9, 150, 150, 120, 120
	b.crew.members[b.charName], knight.at = b, b.at
	b.give(t, 900, 147, 1, " ($9)")
	b.give(t, 901, healPotionID, 40, " (40)")
	b.give(t, 902, adenaID, 6000, "")
	now := time.Now()
	b.nextFarShop = time.Time{}
	for _, mate := range []*companion{knight, b} {
		mate.report(now)
		mate.march(now)
	}

	const smash, ogreCrystalID = 49119, 49120 // 粉碎能量：遠遠就能打，一次五點魔力
	b.level = 14
	if b.aspire(now); b.desire.item == smash {
		t.Error("水晶要 15 級才能讀，先不用買")
	}
	b.level = 15
	if b.aspire(now); b.desire.item != smash {
		t.Fatalf("還不會攻擊魔法，應該先學粉碎能量，卻想要 %d", b.desire.item)
	}
	b.teach(203)
	book := *b.crew.book
	b.crew.book = &book
	book.wares = slices.DeleteFunc(slices.Clone(b.crew.book.wares), func(w ware) bool { return w.info.ItemID != ogreCrystalID })
	b.nextOffers = time.Time{}
	b.aspire(now)
	b.give(t, 903, homeScrollID, 1, "")
	m, trip, ok := b.planShopping(shopRange, now)
	if !ok || !sells(m.shop, ogreCrystalID) || !trip.apart {
		t.Fatalf("應該自己去買記憶水晶：%v %v %v", ok, m.place, trip.apart)
	}
	r := packet.NewReader(b.deal(m.shop, 77).RawBytes())
	if npc, kind, n := r.ReadD(), r.ReadC(), r.ReadH(); npc != 77 || kind != 0 || n != 1 || m.shop.SellingItems[r.ReadD()].ItemID != ogreCrystalID {
		t.Error("到了店裡應該買水晶")
	}

	b.give(t, crystal, ogreCrystalID, 1, "")
	if b.merit(b.crew.book.items.Get(ogreCrystalID)) != 0 || b.useless(b.bag[len(b.bag)-1]) {
		t.Error("買到一顆就夠了，而且不可以賣掉")
	}
	b.level = 14
	if b.readUp(now) != nil {
		t.Error("等級不夠時讀了也沒有用")
	}
	b.level = 15
	if got := used(b.readUp(now)); got != crystal {
		t.Errorf("應該讀水晶，卻用了 %d", got)
	}

	foe := b.crew.book.foeNames["骷髏"][0]
	average := func() (total float64) { // 一次只擲兩百次骰子，多算幾次才不會剛好偏高或偏低
		const times = 50
		for range times {
			b.crew.rates = shelf[batterKey, float64]{}
			total += b.hitDamage(foe) / times
		}
		return total
	}
	before := average()
	b.teach(ogreID)
	if after := average(); after < before*1.2 {
		t.Errorf("放了之後每下平均傷害只從 %.1f 變成 %.1f", before, after)
	}
	enemy := actor{foe: foe, hp: 100}
	if b.embolden(actor{foe: foe, hp: 5}, now) != nil {
		t.Error("怪物快倒下了，留給下一隻")
	}
	if skill, target := casting(b.embolden(enemy, now)); skill != ogreID || target != b.id {
		t.Errorf("應該先替自己放，卻對 %d 放了 %d", target, skill)
	}
	b.see(knightID, knight)
	knight.target = mobID
	knight.report(now)
	b.mp = b.maxMP/2 - 1
	if b.embolden(enemy, now) != nil {
		t.Error("魔力不到一半，留給自己")
	}
	b.mp = b.maxMP
	if skill, target := casting(b.embolden(enemy, now)); skill != ogreID || target != knightID {
		t.Errorf("魔力多時應該也替騎士放，卻對 %d 放了 %d", target, skill)
	}
	if b.embolden(enemy, now) != nil {
		t.Error("兩個人都有了，不用再放")
	}
	b.mp = 0
	if b.embolden(enemy, now.Add(time.Hour)) != nil {
		t.Error("沒有魔力了")
	}
}

// 奇古獸的傷害看智力與魔攻，和力量無關；用一般武器的公式算會低估好幾倍。
func TestChantsWithIntellect(t *testing.T) {
	const kiringku, axe = 270, 147
	b := growingCompanion(t, classIllusionist, 50)
	b.str, b.dex, b.intel, b.sp = 11, 10, 40, 60
	b.give(t, 900, kiringku, 1, " ($9)")
	foe := b.crew.book.foeNames["骷髏"][0]
	if got := b.hitDamage(foe); got < 150 || got > 260 {
		t.Errorf("智力 40、魔攻 60 時一下應該打兩百左右，卻算成 %.0f", got)
	}
	items := b.crew.book.items
	if b.gain(items.Get(axe), 0) > 0 || b.force(items.Get(kiringku), 0) <= b.force(items.Get(axe), 0) {
		t.Error("智力高的應該拿奇古獸，不是斧頭")
	}
	b.intel, b.sp = 11, 0
	if weak := b.hitDamage(foe); weak > 30 {
		t.Errorf("智力低時一下只打得出二十幾，卻算成 %.0f", weak)
	}
}

func TestUsesHighTierSkills(t *testing.T) {
	const darkGem, cookie = 40321, 40068
	now := time.Now()
	mage := func(class int, spells ...int32) *companion {
		b := growingCompanion(t, class, 60)
		b.crew.cfg.goal, b.hp, b.maxHP, b.mp, b.maxMP = 70, 2000, 2000, 600, 600
		b.teach(spells...)
		return b
	}
	cast := func(b *companion) (skill, target int32) { return casting(b.buff(now, b.id, b.at)) }

	dark := mage(classDarkElf, 102, 107)
	dark.give(t, 900, 60, 1, " ($9)")
	if skill, _ := cast(dark); skill != 102 {
		t.Errorf("黑暗妖精應該先放燃燒鬥志，卻放了 %d", skill)
	}
	if skill, _ := cast(dark); skill != 0 {
		t.Errorf("沒有黑魔石，不該放 %d", skill)
	}
	dark.give(t, 901, darkGem, 20, " (20)")
	if skill, target := cast(dark); skill != 107 || target != 900 {
		t.Errorf("暗影之牙要放在武器上，卻是 %d 放在 %d", skill, target)
	}
	if dark.useless(dark.bag[len(dark.bag)-1]) {
		t.Error("放暗影之牙要用的黑魔石不能賣掉")
	}
	if knight := mage(classKnight, 88); !knight.useless(dark.bag[len(dark.bag)-1]) {
		t.Error("騎士用不到黑魔石")
	}

	elf := mage(classElf, 149, 166, 150)
	elf.give(t, 900, 191, 1, " ($9)")
	if skill, _ := cast(elf); skill != 166 {
		t.Errorf("拿弓時應該放暴風神射，卻放了 %d", skill)
	}
	elf.give(t, 901, cookie, 3, " (3)")
	if skill, _ := cast(elf); skill != 0 {
		t.Errorf("有精靈餅乾可以吃，不該放 %d", skill)
	}
	swordsman := mage(classElf, 166)
	swordsman.give(t, 900, 35, 1, " ($9)")
	if skill, _ := cast(swordsman); skill != 0 {
		t.Error("沒有拿弓，放暴風神射沒有用")
	}

	b := mage(classIllusionist, 209, ogreID, avatarID)
	b.give(t, 900, 270, 1, " ($9)")
	enemy := actor{foe: b.template(t, 45398), hp: 100}
	seen := []int32{}
	for range 4 {
		skill, _ := casting(b.embolden(enemy, now))
		seen = append(seen, skill)
	}
	if !slices.Equal(seen, []int32{avatarID, ogreID, 209, 0}) {
		t.Errorf("開打前應該放化身、歐吉、巫妖，卻放了 %v", seen)
	}
	b.mp = b.maxMP / 3
	if skill, _ := casting(b.embolden(enemy, now.Add(time.Hour))); skill != ogreID {
		t.Errorf("魔力不多時只放歐吉，卻放了 %d", skill)
	}
}

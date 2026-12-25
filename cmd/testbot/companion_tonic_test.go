package main

import (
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

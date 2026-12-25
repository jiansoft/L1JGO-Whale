package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

const longSwordID = 27 // 每個職業的測試都用這把武器打怪

// guided 是站在奇岩、看得到主人的一隊，每個人都有武器與錢。
func guidedSquad(t *testing.T, names ...string) []*companion {
	t.Helper()
	gaps := make([]int32, len(names)-1)
	for i := range gaps {
		gaps[i] = int32(i + 1)
	}
	team := squad(t, names, gaps...)
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	terrain, err := testTerrain()
	if err != nil {
		t.Fatal(err)
	}
	team[0].crew.book, team[0].crew.maps = book, terrain
	for i, b := range team {
		b.level, b.mapID, b.at = 16, 4, point{33426 + int32(i), 32823}
		b.hp, b.maxHP, b.str, b.dex, b.con, b.ac = 150, 160, 18, 14, 14, 0
		clear(b.actors)
		b.observe(objectPacket(objectSpec{id: ownerID, at: point{33427, 32825}, name: "主人"}))
		b.give(t, 1, adenaID, 20000, " (20000)")
		b.give(t, 2, longSwordID, 1, " ($9)")
		b.tasks = nil
		b.report(time.Now())
	}
	clear(team[0].crew.claims)
	return team
}

// tellAll 讓主人對大家說一句話，回傳所有人的回答；之前說過什麼都當成很久以前的事。
func tellAll(team []*companion, line string) string {
	clear(team[0].crew.claims)
	clear(team[0].crew.choices)
	for _, b := range team {
		b.tasks = nil
	}
	for _, b := range team {
		b.observe(chatFrom(channelNormal, "主人: "+line))
	}
	var said []string
	for _, b := range team {
		said = append(said, b.spoken()...)
	}
	return strings.Join(said, "／")
}

func TestLearnsAboutOwner(t *testing.T) {
	for text, want := range map[string]byte{
		"我 15 級": 15, "我現在15級了": 15, "我升到二十級了": 20, "我才 5 級": 5, "我 15 級適合打什麼": 15,
		"我打 15 級的怪": 0, "你幾級": 0, "我幾級": 0, "打 15 級的": 0,
	} {
		if got, ok := selfLevel(text); got != want || ok != (want > 0) {
			t.Errorf("%q 聽成 %d 級", text, got)
		}
	}
	team := guidedSquad(t, "甲", "乙")
	if who := team[0].crew.about(); !who.classKnown || who.class != classKnight {
		t.Errorf("看不出主人是騎士：%+v", who)
	}
	if line := tellAll(team, "我是什麼職業"); !strings.Contains(line, "騎士") {
		t.Errorf("回答「%s」", line)
	}
	if line := tellAll(team, "我現在 12 級"); !strings.Contains(line, "12 級喔") || team[1].crew.about().level != 12 {
		t.Errorf("主人說了自己幾級，回答「%s」", line)
	}
	if line := tellAll(team, "我升級了"); !strings.Contains(line, "13") {
		t.Errorf("升級之後回答「%s」", line)
	}
}

func TestTakesOwnerHunting(t *testing.T) {
	team := guidedSquad(t, "甲", "乙")
	line := tellAll(team, "帶我去練功")
	leaders := 0
	for _, b := range team {
		if b.leading {
			leaders++
			if b.trip.foe == "" || b.trip.why != whyOrder {
				t.Errorf("帶路的目的地不對：%+v", b.trip)
			}
		} else if b.mode != modeFollow {
			t.Error("不帶路的應該跟著主人")
		}
	}
	if leaders != 1 || !strings.Contains(line, "跟我來") {
		t.Fatalf("應該只有一個帶路，有 %d 個，回答「%s」", leaders, line)
	}

	team = guidedSquad(t, "甲", "乙")
	if line := tellAll(team, "哪裡比較好賺錢"); !strings.Contains(line, "平均賺") || !strings.Contains(line, "帶路") {
		t.Errorf("問賺錢回答「%s」", line)
	}
	tellAll(team, "好 帶路")
	if !team[0].leading && !team[1].leading {
		t.Error("主人答應了卻沒有人帶路")
	}
}

func TestKnowsWhereThingsAre(t *testing.T) {
	team := guidedSquad(t, "甲", "乙")
	for text, want := range map[string]string{
		"倉庫在哪": "倉庫在奇岩", "最近的村莊在哪": "奇岩村莊", "傳送師在哪裡": "傳送師在奇岩", "我想買武器": "騎士可以買", "哪裡可以補給": "雜貨店在奇岩",
	} {
		if line := tellAll(team, text); !strings.Contains(line, want) {
			t.Errorf("問「%s」回答「%s」", text, line)
		}
	}
	if line := tellAll(team, "帶我去倉庫"); !strings.Contains(line, "旁邊") {
		t.Errorf("倉庫就在旁邊，回答「%s」", line)
	}
	team = guidedSquad(t, "甲", "乙")
	line := tellAll(team, "帶我去武器店")
	i := slices.IndexFunc(team, func(b *companion) bool { return b.leading })
	if i < 0 || team[i].trip.label != smithy {
		t.Errorf("應該有人帶主人去武器店，回答「%s」", line)
	}
}

func TestOffersSpareGear(t *testing.T) {
	team := guidedSquad(t, "甲", "乙")
	a := team[0]
	if line := tellAll(team, "你們有多的武器嗎"); !strings.Contains(line, "沒有多的武器") {
		t.Errorf("沒有多的時候回答「%s」", line)
	}
	info := a.crew.book.items.Get(longSwordID)
	a.give(t, 9, longSwordID, 1, "") // 和手上那把一樣，用不到
	a.report(time.Now())
	if !slices.Contains(a.spares(), longSwordID) {
		t.Fatalf("%s 應該是用不到的", info.Name)
	}
	if line := tellAll(team, "你們有多的武器嗎"); !strings.Contains(line, "有多的"+info.Name) {
		t.Errorf("有多的時候回答「%s」", line)
	}
	tellAll(team, "要")
	if a.errand.item != longSwordID {
		t.Error("主人說要，應該拿給他")
	}
}

func TestCuresPoison(t *testing.T) {
	b := growingCompanion(t, classWizard, 20)
	b.mp, b.maxMP = 60, 60
	b.observe(objectPacket(objectSpec{id: ownerID, at: point{b.at.x + 2, b.at.y}, name: "主人"}))
	poisoned := func(id int32, on byte) {
		w := packet.NewWriterWithOpcode(packet.S_OPCODE_POISON)
		w.WriteD(id)
		w.WriteC(on)
		w.WriteC(0)
		b.observe(w.Bytes())
	}
	poisoned(ownerID, 1)
	if b.cure(time.Now()) != nil {
		t.Error("不會解毒")
	}
	s := b.crew.book.skills.Get(cureSpells[0])
	b.spells[s.SkillLevel-1] |= byte(s.IDBitmask)
	if pkt := b.cure(time.Now()); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_USE_SPELL {
		t.Error("主人中毒了，應該替他解毒")
	}
	poisoned(ownerID, 0)
	if later := time.Now().Add(time.Minute); b.cure(later) != nil {
		t.Error("毒已經解了")
	}
	b.spells = spellbook{}
	b.give(t, 5, curePotionID, 3, " (3)")
	poisoned(b.id, 1)
	if pkt := b.cure(time.Now().Add(time.Minute)); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_USE_ITEM {
		t.Error("自己中毒而且有藥水，應該喝")
	}
}

func TestLeavesOwnersMonsterAlone(t *testing.T) {
	b := fighter(t, 12, 200)
	b.mode = modeFollow
	b.observe(objectPacket(objectSpec{id: ownerID, at: point{b.at.x + 1, b.at.y}, name: "主人"}))
	b.wild(t, mobID, goblinID, point{b.at.x + 2, b.at.y})
	b.observe(attackPacket(ownerID, mobID))
	if b.target != mobID {
		t.Fatal("平常應該幫主人打")
	}
	b.obey(request{order: orderYield, said: "這隻讓給我"}, false, time.Now())
	b.observe(attackPacket(ownerID, mobID))
	b.observe(attackPacket(mobID, ownerID))
	if _, found := b.nextFoe(time.Now()); b.target != 0 || found {
		t.Error("主人要自己打，不該幫忙")
	}
	b.ownerHP = 20
	if _, found := b.nextFoe(time.Now()); !found {
		t.Error("主人快倒了，還是要幫忙")
	}
	b.ownerHP = 100
	b.obey(request{order: orderAttack}, false, time.Now())
	if b.target != mobID {
		t.Error("主人叫大家打了")
	}
}

func TestAttacksTheNamedMonster(t *testing.T) {
	b := fighter(t, 12, 200)
	b.observe(objectPacket(objectSpec{id: ownerID, at: point{b.at.x + 1, b.at.y}, name: "主人"}))
	near := b.wild(t, mobID, goblinID, point{b.at.x + 2, b.at.y})
	far := b.wild(t, mobID+1, b.crew.book.foeNames["狼人"][0].NpcID, point{b.at.x + 6, b.at.y})
	if req, ok := b.singled("先打弓箭手"); !ok || len(req.foes) > 0 {
		t.Errorf("眼前沒有弓箭手，聽成 %v %v", ok, req.foes)
	}
	req, ok := b.singled("先打" + far.Name)
	if !ok || len(req.foes) == 0 {
		t.Fatal("眼前就有這種怪物")
	}
	b.obey(req, false, time.Now())
	if b.target != mobID+1 {
		t.Errorf("該打%s，不是最近的%s", far.Name, near.Name)
	}
	if line := b.obey(request{order: orderAttack, name: "弓箭手"}, false, time.Now()); !strings.Contains(line, "沒看到") {
		t.Errorf("沒有弓箭手時回答「%s」", line)
	}
}

func TestExplainsWhy(t *testing.T) {
	b := fighter(t, 12, 200)
	now := time.Now()
	b.serving = true
	b.observe(objectPacket(objectSpec{id: ownerID, at: point{b.at.x + 1, b.at.y}, name: "主人"}))
	why := func(text, want string) {
		t.Helper()
		if line := b.explain(text, now); !strings.Contains(line, want) {
			t.Errorf("問「%s」回答「%s」，應該提到「%s」", text, line, want)
		}
	}
	b.mode = modeStay
	why("你怎麼不動了", "你叫我在這裡等")
	b.mode, b.peaceTill = modeFollow, now.Add(time.Minute)
	why("為什麼不打", "你叫我先別打")
	b.peaceTill = time.Time{}
	why("為什麼不打", "附近沒看到怪")
	b.wild(t, mobID, b.crew.book.foeNames["狼人"][0].NpcID, point{b.at.x + 5, b.at.y})
	b.level, b.hp, b.maxHP = 5, 40, 40
	why("怎麼不打", "打不贏")
	b.mode = modeFree
	why("為什麼不跟我", "自由活動")
	b.fledWhy, b.fledAt = "剛剛被 3 隻怪打到剩 20% 的血", now
	why("你幹嘛跑掉 為什麼", "3 隻怪")
	why("你為什麼死掉", "還沒死過")
	if line := b.explain("為什麼天空是藍的", now); line != "" {
		t.Errorf("不懂的事不要亂說：「%s」", line)
	}
}

func TestSharesLoot(t *testing.T) {
	team := guidedSquad(t, "甲", "乙")
	a := team[0]
	var loot *data.ItemInfo
	for id := range int32(20000) { // 找一件騎士能用、值錢、又比身上差的武器
		info := a.crew.book.items.Get(id)
		if info != nil && slotOf(info) == world.SlotWeapon && fits(info, classKnight) && a.crew.book.price[id] >= 300 && a.gain(info, 0) <= 0 {
			loot = info
			break
		}
	}
	if loot == nil {
		t.Skip("沒有合適的裝備")
	}
	if !a.share(bagItem{id: 50, name: loot.Name, info: loot}, time.Now()) {
		t.Fatalf("打到用不到的%s，應該問主人要不要", loot.Name)
	}
	if o := a.crew.offer; o.req.item != loot.ItemID || o.req.order != orderGive {
		t.Errorf("提議不對：%+v", o)
	}
}

func TestBeQuiet(t *testing.T) {
	team := guidedSquad(t, "甲", "乙")
	tellAll(team, "好吵喔 安靜一點")
	if !team[0].crew.hushed(time.Now()) {
		t.Error("主人要大家安靜")
	}
	if line := tellAll(team, "你們幾級"); line == "" {
		t.Error("問話還是要回答")
	}
}

package main

import (
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// helper 讓某種幫忙新手的 NPC 出現在他平常站的地方，並讓機器人站到旁邊。
func (b *companion) helper(t *testing.T, npc int32) stand {
	t.Helper()
	for _, s := range b.crew.book.helpers[npc] {
		if s.mapID == b.mapID {
			b.at = point{s.at.x + 1, s.at.y + 1}
			b.observe(objectPacket(objectSpec{id: mobID, at: s.at, name: s.nameID + "#1:2"}))
			return s
		}
	}
	t.Fatalf("地圖 %d 沒有 NPC %d", b.mapID, npc)
	return stand{}
}

// scarecrow 讓一個木人出現在 at。
func (b *companion) scarecrow(id int32, at point) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_PUT_OBJECT)
	w.WriteH(uint16(at.x))
	w.WriteH(uint16(at.y))
	w.WriteD(id)
	w.WriteH(114)
	w.WriteD(0)
	w.WriteD(2) // 經驗
	w.WriteH(0)
	w.WriteS("")
	w.WriteS("")
	w.WriteC(0)
	w.WriteD(0)
	w.WriteS("")
	w.WriteS("")
	for _, v := range []byte{0, 0xff, 0, 1} {
		w.WriteC(v)
	}
	b.observe(w.Bytes())
}

func TestNoviceLearnsThenDrills(t *testing.T) {
	now := time.Now()
	b := fighter(t, 1, 19)
	b.helper(t, tutorNPC)
	pkt, _, ok := b.school(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DIALOG {
		t.Fatal("1 級應該先找新手導師說話")
	}
	b.level = 2
	b.scarecrow(mobID+1, point{b.at.x + 1, b.at.y})
	b.wild(t, mobID+2, goblinID, point{b.at.x - 1, b.at.y})
	if a := b.actors[mobID+1]; a.monster || !a.dummy {
		t.Fatal("把木人當成怪物")
	}
	pkt, _, ok = b.school(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_ATTACK || packet.NewReader(pkt.RawBytes()).ReadD() != mobID+1 {
		t.Fatal("騎士應該打木人升級")
	}
	if line := b.curriculum(now); !strings.Contains(line, "木人") || !strings.Contains(line, "分鐘") {
		t.Errorf("沒有說清楚在做什麼、還要多久：%q", line)
	}
	b.observe(attackPacket(mobID+2, b.id))
	if _, _, _ = b.school(now.Add(3 * time.Second)); b.target != mobID+2 {
		t.Error("被怪物打了還在打木人")
	}
}

// 旁邊站滿人的木人擠不進去，要挑別的；有空位時還是挑近的。
func TestSkipsCrowdedDummy(t *testing.T) {
	now := time.Now()
	b := fighter(t, 2, 19)
	b.onTerrain(t)
	near, far := point{b.at.x + 4, b.at.y}, point{b.at.x - 6, b.at.y}
	b.scarecrow(mobID+1, near)
	b.scarecrow(mobID+2, far)
	for h := range byte(7) {
		b.actors[int32(500+int(h))] = actor{at: near.step(h), player: true, name: "新手"}
	}
	b.actors[600] = actor{at: far, player: true}
	if b.besieged(near, b.occupied()) {
		t.Fatal("還有一個空位，不算站滿")
	}
	b.actors[507] = actor{at: near.step(7), player: true, name: "新手"}
	if id := b.pickDummy(now); id != mobID+2 {
		t.Errorf("近的木人旁邊站滿了，應該挑遠的，結果是 %d", id)
	}
	if !now.Before(b.skip[mobID+1]) {
		t.Error("站滿的木人一分鐘內不用再看")
	}
}

func TestNoviceTakesGifts(t *testing.T) {
	now := time.Now()
	b := fighter(t, 4, 60)
	b.tutored = 1
	b.helper(t, trainerNPC)
	if pkt, _, ok := b.school(now); !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DIALOG || len(b.tasks) != 0 {
		t.Fatal("4 級應該找修練場管理員送最後一級")
	}
	b.level = 5
	for range 2 {
		if pkt, _, ok := b.school(now); !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DIALOG {
			t.Fatal("5 級應該去領裝備")
		}
	}
	if got := opcodes(b); len(got) != 2 || got[0] != packet.C_OPCODE_HACTION {
		t.Fatalf("沒有按領裝備的按鈕：%v", got)
	}
	for i, id := range uniform {
		b.give(t, 910+int32(i), id, 1, "")
	}
	if _, _, ok := b.school(now); ok {
		t.Error("領到裝備了還在找修練場管理員")
	}
	b.level, b.bag = 13, nil
	if _, _, ok := b.school(now); ok {
		t.Error("13 級以上他不幫忙了")
	}
}

func TestCastersHuntInsteadOfDrilling(t *testing.T) {
	now := time.Now()
	b := growingCompanion(t, classWizard, 2)
	b.onTerrain(t)
	b.str, b.dex, b.wis, b.hp, b.maxHP, b.mp, b.maxMP, b.weapon = 8, 10, 17, 30, 30, 0, 20, 40
	b.give(t, 900, 224, 1, " ($9)") // 象牙塔魔杖
	b.tutored = 1
	b.scarecrow(mobID+1, point{b.at.x + 1, b.at.y})
	if _, _, ok := b.school(now); ok {
		t.Error("法師打木人太慢，應該去打怪")
	}
	for _, s := range b.crew.book.lessons {
		if s.Name == "光箭" {
			b.spells[s.SkillLevel-1] |= byte(s.IDBitmask)
		}
	}
	if !b.casts() {
		t.Fatal("沒有學會光箭")
	}
	b.helper(t, tutorNPC)
	pkt, _, ok := b.treat(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DIALOG {
		t.Error("沒魔力了應該回新手導師那裡補滿")
	}
	b.mp = 20
	if _, _, ok := b.treat(now); ok {
		t.Error("血和魔力都夠了還回去補")
	}
}

func TestNoviceAnswersCallFromElsewhere(t *testing.T) {
	b := fighter(t, 3, 40)
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_TELL)
	w.WriteS("主人")
	w.WriteS("我在奇岩 過來")
	b.observe(w.Bytes())
	if b.mode == modeFollow || b.trip.why != "" {
		t.Error("3 級就跑去奇岩")
	}
	if at, known := b.crew.whereabouts(time.Now()); !known || at.mapID != 4 {
		t.Error("沒有記下主人在哪裡")
	}
	if lines := strings.Join(b.spoken(), " "); !strings.Contains(lines, "3 級") {
		t.Errorf("沒有說明為什麼不過去：%q", lines)
	}
	b.level, b.tasks = 6, nil
	b.outfits = uniformTries
	if _, _, ok := b.reunite(time.Now()); !ok || b.mode != modeFollow {
		t.Error("練完了應該去找主人")
	}
}

func TestLooksForOwnerInTowns(t *testing.T) {
	now := time.Now()
	a := fighter(t, 8, 100)
	a.onTerrain(t)
	b := fighter(t, 8, 100)
	b.crew, b.charName = a.crew, "乙"
	a.crew.join(b)
	team := []*companion{a, b}
	for _, m := range team {
		m.mapID, m.at = 4, point{33426, 32823} // 奇岩
		m.give(t, 1, adenaID, 20000, "")
		if _, _, ok := m.reunite(now); ok {
			t.Fatal("不知道主人在不在線上，不該到處找")
		}
	}
	a.crew.online = true
	a.crew.asked(now)
	if _, _, ok := a.reunite(now.Add(askPatience / 2)); ok {
		t.Error("才剛問主人在哪，應該等他回答")
	}
	later := now.Add(askPatience * 2)
	for _, m := range team {
		if _, _, ok := m.reunite(later); !ok || m.trip.why != whyLook {
			t.Fatalf("%s 沒有去找主人", m.charName)
		}
	}
	if a.trip.at.distance(b.trip.at) < 100 {
		t.Errorf("兩個人都去同一個村莊找：%v、%v", a.trip.place, b.trip.place)
	}
	a.crew.sighted(place{4, point{33059, 32768}}, later)
	if b.reunite(later); b.mode != modeFollow || b.trip.why != whyOwner {
		t.Error("隊友看到主人了，應該過去")
	}
	a.dropPlans()
	a.crew.dismiss(true)
	a.mode = modeFree
	if _, _, ok := a.reunite(later); ok {
		t.Error("主人要大家自由活動，不該跑去找他")
	}
}

func TestCornersCoverTown(t *testing.T) {
	b := fighter(t, 8, 100)
	for _, town := range b.crew.book.towns {
		stops := town.corners(town.place().at)
		if len(stops) == 0 {
			t.Errorf("%s 沒有地方可以找", town.Name)
		}
		for i, p := range stops {
			for _, q := range stops[:i] {
				if p.at.distance(q.at) < lookSpread {
					t.Errorf("%s 的 %v 與 %v 太近", town.Name, p.at, q.at)
				}
			}
		}
	}
}

func TestTakesFreeSupplies(t *testing.T) {
	now := time.Now()
	b := fighter(t, 8, 100)
	b.mapID, b.con, b.load = 0, 14, 20
	b.helper(t, guideNPC)
	pkt, _, ok := b.welfare(shopRange, now)
	if !ok || pkt == nil {
		t.Fatal("沒有找旅人諮詢員領防具")
	}
	if r := packet.NewReader(pkt.RawBytes()); r.ReadD() != mobID || r.ReadS() != "2" {
		t.Error("按錯按鈕")
	}
	if _, _, ok := b.welfare(shopRange, now); ok {
		t.Error("才剛領過又去領")
	}
	b.give(t, 1, potionCaseID, 1, "")
	if pkt := b.unpack(now); pkt == nil || packet.NewReader(pkt.RawBytes()).ReadD() != 1 {
		t.Error("沒水了卻不打開補給品")
	}
	b.give(t, 2, healPotionID, 50, " (50)")
	if pkt := b.unpack(now.Add(time.Minute)); pkt != nil {
		t.Error("水還很多，不用打開")
	}
}

func TestRejoinsOwnerInBeginnerValley(t *testing.T) {
	now := time.Now()
	b := fighter(t, 8, 100)
	b.onTerrain(t)
	b.mapID, b.at, b.mode = 0, point{32593, 32922}, modeFollow
	b.crew.sighted(place{beginnerMap, point{32689, 32842}}, now)
	b.give(t, 1, valleyScrollID, 1, "")
	if pkt, _ := b.search(now); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_USE_ITEM {
		t.Error("主人在新手村，應該用卷軸進去找他")
	}
}

// 沒有加速時走路與攻擊都慢三分之一，血是滿的也要去找新手導師要。
func TestVisitsTutorForHaste(t *testing.T) {
	b := growingCompanion(t, classKnight, 9)
	b.onTerrain(t)
	b.crew.cfg.goal = 20
	b.hp, b.maxHP = 150, 150
	b.mode, b.mapID, b.at = modeFree, beginnerMap, point{32660, 32880}
	now := time.Now()
	if _, _, ok := b.treat(now); !ok || b.trip.why != whyTreat {
		t.Fatalf("應該去找新手導師加速，卻是 %q", b.trip.why)
	}
	b.haste = 1
	if _, _, ok := b.treat(now); ok || b.trip.why == whyTreat {
		t.Error("已經加速又沒受傷，不用去")
	}
	b.haste, b.nextTonic = 0, now.Add(time.Minute)
	if _, _, ok := b.treat(now); ok {
		t.Error("剛去過，不要一直往返")
	}
}

// 離開新手村以後存夠錢就買魔法袋：兩千元兩百瓶水，比店裡便宜得多。
func TestBuysPotionBag(t *testing.T) {
	b, _ := squadOf(t)
	b.onTerrain(t)
	now := time.Now()
	b.helper(t, guideNPC)
	b.give(t, 905, adenaID, potionBagGold-1, "")
	if b.affordsBag(now) || !b.saving() {
		t.Fatal("錢還不夠，應該繼續存")
	}
	if b.afford(100, 3) {
		t.Error("存錢時不買不急的東西")
	}
	b.bag[len(b.bag)-1].count = potionBagGold
	if !b.affordsBag(now) {
		t.Fatal("錢夠了，應該去買")
	}
	b.nextGift = now.Add(giftEvery) // 才剛領過免費的防具
	pkt, _, ok := b.welfare(b.errandReach(now), now)
	if !ok || pkt == nil {
		t.Fatal("沒有找旅人諮詢員買魔法袋")
	}
	if r := packet.NewReader(pkt.RawBytes()); r.ReadD() != mobID || r.ReadS() != "6" {
		t.Error("按錯按鈕")
	}
	if b.affordsBag(now) {
		t.Error("剛買過，等背包更新再說")
	}
	b.give(t, 906, potionBagID, 2, " (2)")
	if b.saving() || b.affordsBag(now.Add(time.Hour)) {
		t.Error("手上還有魔法袋，不用再買")
	}
	if pkt := b.unpack(now); pkt == nil || packet.NewReader(pkt.RawBytes()).ReadD() != 906 {
		t.Error("沒水了，應該打開魔法袋")
	}
}

// 靠魔法的職業背太重就不會回魔，不買整袋的。
func TestCastersSkipPotionBag(t *testing.T) {
	b, _ := squadOf(t)
	b.class, b.level, b.con, b.str = classWizard, 15, 12, 8
	b.teach(4)
	b.load = 80
	if !b.casts() {
		t.Fatal("法師應該會攻擊魔法")
	}
	if b.wantsBag() {
		t.Error("一箱水會讓法師重到不能回魔")
	}
	b.class, b.str, b.con = classRoyal, 16, 14
	if !b.wantsBag() {
		t.Error("靠武器的職業背得動")
	}
	b.load = 90
	if b.wantsBag() {
		t.Error("再背一箱就超過一半，不能自己回血，不要買")
	}
	b.give(t, 910, healPotionID, 30, " (30)")
	if !b.wantsBag() {
		t.Error("重的是水，打開之前就喝完了，可以先買")
	}
}

// 魔法袋打開是一張卷軸，要再開一次才有水，中間不用等。
func TestOpensBagThenCase(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	b.give(t, 906, potionBagID, 2, " (2)")
	if pkt := b.unpack(now); pkt == nil || packet.NewReader(pkt.RawBytes()).ReadD() != 906 {
		t.Fatal("沒水了，應該打開魔法袋")
	}
	later := now.Add(5 * time.Second)
	if pkt := b.unpack(later); pkt != nil {
		t.Error("魔法袋一小時只能開一個，不要一直試")
	}
	b.give(t, 907, potionCaseID, 1, "")
	if pkt := b.unpack(later.Add(5 * time.Second)); pkt == nil || packet.NewReader(pkt.RawBytes()).ReadD() != 907 {
		t.Error("拿到卷軸就該馬上打開")
	}
	b.lose(906)
	b.give(t, 908, healPotionID, 50, " (50)")
	later = later.Add(time.Minute)
	if pkt := b.unpack(later); used(pkt) != 907 {
		t.Error("沒有回家的卷軸，水還多也先打開，裡面有兩張")
	}
	b.load = loadNoRegen - loadSlack
	if b.unpack(later.Add(10*time.Second)) != nil {
		t.Error("已經背到快一半了，打開就不能自己回血")
	}
	b.load = 0
	b.give(t, 909, homeScrollID, 1, "")
	if pkt := b.unpack(later.Add(time.Minute)); pkt != nil {
		t.Error("水和卷軸都有，先不用打開")
	}
}

// 幻術師打木人很慢，平常去打怪；怪都被別人打光時改打木人，總比空轉好。
func TestSlowClassDrillsWhenNothingToHunt(t *testing.T) {
	now := time.Now()
	b := growingCompanion(t, classIllusionist, 2)
	b.onTerrain(t)
	stats := companionStats(classIllusionist)
	b.str, b.dex, b.wis, b.hp, b.maxHP, b.mp, b.maxMP = int(stats[0]), int(stats[1]), 17, 30, 30, 20, 20
	b.give(t, 900, 147, 1, " ($9)") // 象牙塔斧頭；不加速，擲骰估的打靶速度才不會超過門檻
	b.tutored, b.earnedAt = 1, now
	if pace := b.pace(); pace < barely || pace >= fastEnough {
		t.Fatalf("每秒打中木人 %.2f 下，和這個測試要看的情形不一樣", pace)
	}
	b.scarecrow(mobID+1, point{b.at.x + 1, b.at.y})
	if b.school(now); b.drilling {
		t.Fatal("剛剛還有經驗，應該繼續打怪")
	}
	if b.school(now.Add(famine + time.Second)); !b.drilling {
		t.Fatal("很久沒有經驗了，應該去打木人")
	}
	b.earnedAt = now.Add(famine + plodFor/2) // 打木人也有經驗
	if b.school(now.Add(famine + plodFor/2)); !b.drilling {
		t.Error("打沒多久又跑去空轉")
	}
	b.earnedAt = now.Add(famine + plodFor)
	if b.school(now.Add(famine + plodFor + 2*time.Second)); b.drilling {
		t.Error("過一陣子應該再出去看看有沒有怪")
	}
}

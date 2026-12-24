package main

import (
	"os"
	"sync"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

var testBook = sync.OnceValues(func() (*handbook, error) {
	if err := os.Chdir("../.."); err != nil {
		return nil, err
	}
	defer func() { _ = os.Chdir("cmd/testbot") }()
	return loadHandbook()
})

// growingCompanion 是帶著遊戲資料、站在新手村商人佛朗旁邊的機器人。
func growingCompanion(t *testing.T, class int, level byte) *companion {
	t.Helper()
	b := testCompanion(t, "甲", nil)
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	b.crew.book = book
	b.class, b.level, b.mapID, b.at = class, level, 2005, point{32677, 32843}
	return b
}

// give 讓機器人收到一件道具。
func (b *companion) give(t *testing.T, id, itemID, count int32, suffix string) {
	t.Helper()
	info := b.crew.book.items.Get(itemID)
	if info == nil {
		t.Fatalf("沒有道具 %d", itemID)
	}
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ADD_ITEM)
	w.WriteD(id)
	w.WriteH(0)
	w.WriteC(1)
	w.WriteC(0)
	w.WriteH(uint16(info.InvGfx))
	w.WriteC(1)
	w.WriteD(count)
	w.WriteC(0)
	w.WriteS(info.Name + suffix)
	b.observe(w.Bytes())
}

func (b *companion) seeMerchant(t *testing.T, at point) int32 {
	t.Helper()
	for _, m := range b.crew.book.merchants {
		if m.mapID == b.mapID && m.at == at {
			b.observe(objectPacket(objectSpec{id: mobID, at: at, name: m.nameID + "#70008:1513"}))
			return mobID
		}
	}
	t.Fatalf("%v 沒有商人", at)
	return 0
}

func TestIdentifyItems(t *testing.T) {
	b := growingCompanion(t, 1, 5)
	potion := b.crew.book.items.Get(healPotionID)
	for _, name := range []string{"治癒藥水", "治癒藥水 (20)", "+3 治癒藥水 (2)"} {
		if got := b.crew.book.identify(name, uint16(potion.InvGfx)); got == nil || got.Name != potion.Name {
			t.Errorf("%q 認成 %v", name, got)
		}
	}
	if got := b.crew.book.identify("沒有這種東西", 1); got != nil {
		t.Errorf("認出不存在的道具 %v", got)
	}
	if level, rest := splitEnchant("-1 長劍"); level != -1 || rest != "長劍" {
		t.Errorf("拆成 %d %q", level, rest)
	}
	for _, m := range b.crew.book.merchants {
		if m.shop.NpcID == 81003 {
			t.Error("不該去測試用的古代商人買東西")
		}
	}
}

func TestBuysPotionsThenGear(t *testing.T) {
	b := growingCompanion(t, 1, 5)
	b.give(t, 1, adenaID, 20000, " (20000)")
	b.seeMerchant(t, point{32675, 32841})
	now := time.Now()

	pkt, _, ok := b.shopping(now, shopRange)
	if !ok || pkt == nil {
		t.Fatal("沒有開始買東西")
	}
	r := packet.NewReader(pkt.RawBytes())
	npc, kind, lines, index, count := r.ReadD(), r.ReadC(), r.ReadH(), r.ReadD(), r.ReadD()
	if npc != mobID || kind != 0 || lines != 1 || count != potionsFull || b.store.shop.SellingItems[index].ItemID != healPotionID {
		t.Fatalf("第一筆應該買 %d 瓶水：npc %d 種類 %d 筆數 %d 商品 %d 數量 %d", potionsFull, npc, kind, lines, index, count)
	}
	b.give(t, 2, healPotionID, potionsFull, " (20)")
	pkt, _, ok = b.shopping(now, shopRange)
	if !ok || pkt == nil {
		t.Fatal("有錢卻沒有買裝備")
	}
	r = packet.NewReader(pkt.RawBytes())
	_, _, _ = r.ReadD(), r.ReadC(), r.ReadH()
	info := b.crew.book.items.Get(b.store.shop.SellingItems[r.ReadD()].ItemID)
	if !usable(info, b.class, b.level) || b.gain(info, 0) <= 0 {
		t.Errorf("買了用不到的 %s", info.Name)
	}
}

func TestDoesNotShopWithoutMoney(t *testing.T) {
	b := growingCompanion(t, 1, 5)
	b.give(t, 1, adenaID, 10, " (10)")
	if _, _, ok := b.shopping(time.Now(), shopRange); ok {
		t.Error("沒錢還去逛街")
	}
}

func TestWearsBetterArmorOnce(t *testing.T) {
	b := growingCompanion(t, 1, 5)
	helm := int32(0)
	for _, m := range b.crew.book.merchants {
		for _, item := range m.shop.SellingItems {
			if info := b.crew.book.items.Get(item.ItemID); info != nil && info.Type == "helm" && usable(info, 1, 5) && score(info, 0) > 0 {
				helm = info.ItemID
			}
		}
	}
	b.give(t, 9, helm, 1, "")
	now := time.Now()
	pkt := b.wear(now)
	if pkt == nil || packet.NewReader(pkt.RawBytes()).ReadD() != 9 {
		t.Fatal("沒有穿上頭盔")
	}
	if b.wear(now) != nil {
		t.Error("伺服器還沒回應就又用了一次，會脫下來")
	}
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CHANGE_ITEM_DESC)
	w.WriteD(9)
	w.WriteS(b.bag[0].name + " ($117)")
	b.observe(w.Bytes())
	if !b.bag[0].equipped || b.wear(now.Add(retryEvery*2)) != nil {
		t.Error("穿好了還在換")
	}
	b.give(t, 10, helm, 1, "")
	b.bag[0].gift, b.bag[1].enchant = true, 5
	if b.wear(now.Add(retryEvery*2)) != nil {
		t.Error("把主人給的裝備換掉了")
	}
}

func TestLearnsAndCastsSpells(t *testing.T) {
	b := growingCompanion(t, classWizard, 10)
	b.mp, b.maxMP = 60, 60
	b.give(t, 1, adenaID, 20000, " (20000)")
	now := time.Now()
	learned := map[int32]bool{}
	for {
		s := b.nextLesson(now)
		if s == nil {
			break
		}
		if b.study(now) == nil || learned[s.SkillID] {
			t.Fatalf("魔法 %d 買不起或重複買", s.SkillID)
		}
		learned[s.SkillID] = true
		w := packet.NewWriterWithOpcode(packet.S_OPCODE_ADD_SPELL)
		w.WriteC(32)
		for level := range 28 {
			bit := byte(0)
			if level == s.SkillLevel-1 {
				bit = byte(s.IDBitmask)
			}
			w.WriteC(bit)
		}
		b.observe(w.Bytes())
	}
	if !learned[1] || !learned[6] || learned[19] {
		t.Errorf("10 級法師學了 %v", learned)
	}

	if s := b.bestAttack(); s == nil || s.SkillID == 4 {
		t.Errorf("有更強的魔法卻選了 %v", s)
	}
	if pkt := b.support(now); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_USE_SPELL {
		t.Error("沒有替自己放輔助魔法")
	}
	b.hp = 10
	pkt := b.support(now)
	if pkt == nil {
		t.Fatal("血少沒有補")
	}
	if r := packet.NewReader(pkt.RawBytes()); r.ReadC() != 0 || r.ReadC() != 0 || r.ReadD() != b.id {
		t.Error("應該對自己放初級治癒術")
	}
	b.mp = 0
	if b.support(now) != nil || b.bestAttack() != nil {
		t.Error("沒有魔力還放魔法")
	}
}

func TestBuffTargets(t *testing.T) {
	b := growingCompanion(t, classWizard, 12)
	b.mp, b.maxMP, b.mode = 60, 60, modeFollow
	b.observe(objectPacket(objectSpec{id: ownerID, at: point{32678, 32843}, name: "主人"}))
	target := func(skill int32) int32 {
		clear(b.spells[:])
		s := b.crew.book.skills.Get(skill)
		b.spells[s.SkillLevel-1] = byte(s.IDBitmask)
		b.support(time.Now()) // 先給自己
		pkt := b.support(time.Now())
		if pkt == nil {
			return 0
		}
		r := packet.NewReader(pkt.RawBytes())
		_, _ = r.ReadC(), r.ReadC()
		return r.ReadD()
	}
	if got := target(26); got != ownerID {
		t.Errorf("通暢氣脈術第二次放給 %d，應該是主人", got)
	}
	if got := target(3); got != 0 {
		t.Errorf("保護罩只能對自己放，卻又放給 %d", got)
	}
	b.give(t, 77, 35, 1, " ($9)")
	clear(b.spells[:])
	b.spells[1] = byte(b.crew.book.skills.Get(12).IDBitmask)
	pkt := b.support(time.Now())
	if pkt == nil {
		t.Fatal("沒有替武器附魔")
	}
	r := packet.NewReader(pkt.RawBytes())
	if _, _ = r.ReadC(), r.ReadC(); r.ReadD() != 77 {
		t.Error("擬似魔法武器的目標應該是手上的武器")
	}
}

func TestEnchantsOnlyToSafeLevel(t *testing.T) {
	b := growingCompanion(t, 1, 5)
	sword := int32(0)
	for id := int32(1); id < 200 && sword == 0; id++ {
		if info := b.crew.book.items.Get(id); info != nil && info.Category == data.CategoryWeapon && info.SafeEnchant == 6 {
			sword = id
		}
	}
	b.give(t, 5, sword, 1, " ($9)")
	b.give(t, 6, weaponScrollID, 1, "")
	now := time.Now()
	pkt := b.enchant(now)
	if pkt == nil {
		t.Fatal("有卷軸卻沒有強化")
	}
	if r := packet.NewReader(pkt.RawBytes()); r.ReadD() != 6 || r.ReadD() != 5 {
		t.Error("卷軸或目標不對")
	}
	b.bag[0].enchant = 6
	if b.enchant(now.Add(time.Minute)) != nil {
		t.Error("超過安全值還在強化")
	}
}

func TestHuntsFarAwayMonsters(t *testing.T) {
	b := growingCompanion(t, 1, 1)
	start := b.at
	b.goal = b.huntGoal()
	if d := start.distance(b.goal); d <= walkRange || d > huntTravel {
		t.Fatalf("新手村的練功點在 40 格外，卻挑了 %v（距離 %d）", b.goal, d)
	}
	if got := waypoint(point{100, 100}, point{200, 0}); got != (point{135, 65}) {
		t.Errorf("往 100 格外走時先到 %v", got)
	}
	if got := waypoint(point{100, 100}, point{110, 100}); got != (point{110, 100}) {
		t.Errorf("近的地方應該直接走過去，卻是 %v", got)
	}
}

func TestBeginnerHuntsWeakMonsters(t *testing.T) {
	b := testCompanion(t, "甲", nil)
	b.level = 1
	b.observe(objectPacket(objectSpec{id: mobID, at: point{102, 100}, exp: 5, level: 2}))
	if _, ok := b.prey(time.Now()); !ok {
		t.Error("1 級應該敢打 2 級的怪")
	}
	b.hp = 30
	if _, ok := b.prey(time.Now()); ok {
		t.Error("血少時不該找比自己強的怪")
	}
}

package main

import (
	"fmt"
	"os"
	"slices"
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

// testTerrain 是真的地形。讀取要一點時間，只有測試走路與挑練功點時才用。
var testTerrain = sync.OnceValues(func() (*data.MapDataTable, error) {
	return data.LoadMapData("../../data/yaml/map_list.yaml", "../../map")
})

// testMainland 是大陸的陸地與窄路。兩百多萬格算一次要好幾秒，地形又不會變，所有測試共用一份。
var testMainland = sync.OnceValues(func() (*land, *lane) {
	maps, err := testTerrain()
	if err != nil {
		return nil, nil
	}
	return new(lands).of(maps, rally.mapID), new(lanes).of(maps, rally.mapID)
})

func (b *companion) onTerrain(t *testing.T) {
	t.Helper()
	maps, err := testTerrain()
	if err != nil {
		t.Fatal(err)
	}
	b.crew.maps = maps
	ground, narrows := testMainland()
	b.crew.lands.maps.Store(rally.mapID, ground)
	b.crew.lanes.maps.Store(rally.mapID, narrows)
}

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
	w.WriteC(byte(info.Bless))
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
		if got := b.crew.book.identify(name, uint16(potion.InvGfx), 1); got == nil || got.Name != potion.Name {
			t.Errorf("%q 認成 %v", name, got)
		}
	}
	if got := b.crew.book.identify("沒有這種東西", 1, 1); got != nil {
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
	b.give(t, 900, 147, 1, " ($9)")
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
	for id := int32(3); id < 10; id++ { // 補給品買齊之後才買裝備
		pkt, _, ok = b.shopping(now, shopRange)
		if !ok || pkt == nil {
			t.Fatal("有錢卻沒有買裝備")
		}
		r = packet.NewReader(pkt.RawBytes())
		_, _, _ = r.ReadD(), r.ReadC(), r.ReadH()
		info := b.crew.book.items.Get(b.store.shop.SellingItems[r.ReadD()].ItemID)
		if info.Category != data.CategoryEtcItem {
			if !usable(info, b.class, b.level) || b.gain(info, 0) <= 0 {
				t.Errorf("買了用不到的 %s", info.Name)
			}
			return
		}
		b.give(t, id, info.ItemID, r.ReadD(), "")
	}
	t.Error("一直買補給品，沒有買裝備")
}

// 錢很多的人也只帶幾瓶加速藥水。以前照金幣算，一百萬就要買四百瓶，背不動，伺服器一直不賣，
// 排在後面的回家卷軸就永遠輪不到；水喝完了回不了村，血快沒了也走不掉。
func TestRichStillBuysScrolls(t *testing.T) {
	b := growingCompanion(t, classWizard, 50)
	b.mode, b.str, b.con, b.crew.cfg.goal = modeFree, 8, 17, 60
	b.give(t, 1, adenaID, 1700000, " (1700000)")
	b.give(t, 2, healPotionID, 60, " (60)")
	at := point{33455, 32820}
	b.mapID, b.at = 4, at
	b.seeMerchant(t, at)
	i := slices.IndexFunc(b.crew.book.merchants, func(m merchant) bool { return m.mapID == 4 && m.at == at })
	b.store, b.dealsLeft = b.crew.book.merchants[i], 12
	if !b.squadding() || !sells(b.store.shop, homeScrollID) {
		t.Fatal("前提不對：要會編隊，而且這家店有賣卷軸")
	}
	bought := map[int32]int32{}
	for b.dealsLeft > 0 {
		pkt, _, ok := b.trade()
		if !ok {
			break
		}
		r := packet.NewReader(pkt.RawBytes())
		_, _, _ = r.ReadD(), r.ReadC(), r.ReadH()
		item := b.store.shop.SellingItems[r.ReadD()].ItemID
		bought[item] += r.ReadD()
		if item == hastePotionID && bought[item] > bravesMost {
			t.Fatalf("要買 %d 瓶加速藥水", bought[item])
		}
		if item != hastePotionID { // 伺服器不賣加速藥水
			b.give(t, 100+item, item, bought[item], "")
		}
	}
	if bought[homeScrollID] != 4 {
		t.Errorf("加速藥水買不成，也要買到 4 張回家的卷軸：%v", bought)
	}
	b.lose(100 + homeScrollID)
	b.give(t, 100+homeScrollID, homeScrollID, 1, "")
	if n := b.wanted(homeScrollID, b.store.shop); n != 3 {
		t.Errorf("剩一張就要補滿：還要買 %d 張", n)
	}
}

// 鋼爪與雙刀的特殊效果要算進去，黑暗妖精才不會一直拿新手的單手劍。
func TestDarkElfPrefersHisOwnWeapons(t *testing.T) {
	const sword, claw, twin = 35, 156, 73
	b := growingCompanion(t, classDarkElf, 9)
	b.str, b.dex = 16, 15
	b.give(t, 1, sword, 1, " ($9)")
	for _, id := range []int32{claw, twin} {
		if info := b.crew.book.items.Get(id); b.gain(info, 0) <= 0 {
			t.Errorf("%s 每秒 %.1f，單手劍 %.1f，應該要換", info.Name, b.force(info, 0), b.force(b.crew.book.items.Get(sword), 0))
		}
	}
	if b.gain(b.crew.book.items.Get(147), 0) > 0 {
		t.Error("黑暗妖精不能拿象牙塔斧頭")
	}
}

// 去買水的路上先去治療或打怪，忙完要接著去買，不能當作已經逛過了。
func TestResumesShoppingAfterDetour(t *testing.T) {
	b := growingCompanion(t, classKnight, 8)
	b.onTerrain(t)
	b.at = point{32640, 32900}
	b.give(t, 1, adenaID, 5000, " (5000)")
	now := time.Now()
	if _, _, ok := b.shopping(now, shopRange); !ok || b.trip.why != whyShop {
		t.Fatalf("沒水了應該去買，卻在 %q", b.trip.why)
	}
	b.trip = journey{why: whyTreat}
	b.shopping(now, shopRange)
	b.trip = journey{}
	if _, _, ok := b.shopping(now.Add(10*time.Second), shopRange); !ok || b.trip.why != whyShop {
		t.Errorf("治療完應該接著去買水，卻在 %q，下次要等 %v", b.trip.why, b.nextShop.Sub(now))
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
	if !learned[1] || !learned[15] && !learned[16] || learned[4] || learned[10] || learned[19] {
		t.Errorf("10 級法師應該學補血與 2 級的攻擊魔法，不買比較弱的，卻學了 %v", learned)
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

// 商人不一定站在資料寫的那一格，要走到他本人旁邊才買得到；人不在就換別家。
func TestWalksUpToTheShopkeeper(t *testing.T) {
	visit := func(present bool) (b *companion, shopkeeper point, bought bool) {
		b = growingCompanion(t, classKnight, 8)
		b.onTerrain(t)
		b.at = point{32640, 32900}
		b.give(t, 1, adenaID, 5000, " (5000)")
		now := time.Now()
		b.shopping(now, shopRange)
		first := b.store.place
		shopkeeper = first.at
		for d := int32(5); present && d > 0; d-- { // 站在幾格外走得到的地方
			if at := (point{first.at.x + d, first.at.y}); b.crew.maps.IsPassablePoint(b.mapID, at.x, at.y) {
				shopkeeper = at
				break
			}
		}
		if present {
			b.actors[300] = actor{name: b.store.nameID + "#70000", at: shopkeeper}
		}
		for range 300 {
			pkt, _, ok := b.shopping(now, shopRange)
			if !ok {
				break
			}
			if pkt != nil && pkt.RawBytes()[0] == packet.C_OPCODE_BUY_SELL {
				return b, shopkeeper, true
			}
		}
		if !present && !b.noWay[first].After(now) {
			t.Error("沒看到商人，應該先換別家")
		}
		return b, shopkeeper, false
	}
	if b, shopkeeper, bought := visit(true); !bought || b.at.distance(shopkeeper) > dealRange {
		t.Errorf("商人在 %v，機器人停在 %v，買到 %v", shopkeeper, b.at, bought)
	}
	if _, _, bought := visit(false); bought {
		t.Error("商人不在還買得到東西")
	}
}

// 祝福、普通、詛咒的道具名稱與圖示都一樣，要看祝福狀態才分得出來。
func TestTellsBlessedItemsApart(t *testing.T) {
	b := growingCompanion(t, classKnight, 15)
	scroll := b.crew.book.items.Get(weaponScrollID)
	const holy, cursed = 140087, 240087
	for bless, want := range map[byte]int32{0: holy, 1: weaponScrollID, 2: cursed, 3: weaponScrollID, 128: holy, 129: weaponScrollID} {
		if got := b.crew.book.identify(scroll.Name, uint16(scroll.InvGfx), bless); got == nil || got.ItemID != want {
			t.Errorf("祝福狀態 %d 認成 %v，應該是 %d", bless, got, want)
		}
	}
	b.give(t, 900, holy, 2, " (2)")
	b.give(t, 901, cursed, 1, "")
	if n := b.count(weaponScrollID); n != 2 || b.find(weaponScrollID) != 900 {
		t.Errorf("祝福的可以當普通的用，詛咒的不行：算成 %d 張，找到 %d", n, b.find(weaponScrollID))
	}
}

// 有些裝備的名稱本身就以「+9」開頭。認不出來的話會以為那個部位沒穿，另外買普通的換上。
func TestKnowsGearNamedWithPlus(t *testing.T) {
	const dragonMail, glove, plainMail = 600384, 400051, 20096
	b := growingCompanion(t, classKnight, 50)
	b.give(t, 900, dragonMail, 1, " ($117)")
	mail := b.bag[0]
	if mail.info == nil || mail.info.ItemID != dragonMail || mail.enchant != 0 || !mail.equipped {
		t.Fatalf("「%s」認成 %v，強化 %d", mail.name, mail.info, mail.enchant)
	}
	if b.gain(b.crew.book.items.Get(plainMail), 0) > 0 {
		t.Error("已經穿著更好的，不該換成普通的盔甲")
	}
	b.give(t, 901, glove, 1, "")
	if b.renameItem(901, "+10 "+b.bag[1].name+" ($117)"); b.bag[1].enchant != 10 || !b.bag[1].equipped {
		t.Errorf("一般裝備的強化值要照算，卻是 %d", b.bag[1].enchant)
	}
	if b.renameItem(900, mail.info.Name); b.bag[0].enchant != 0 || b.bag[0].equipped {
		t.Error("脫下來之後名稱裡的 +9 還是不算強化")
	}
}

// 祝福的強化卷軸沒有商人收購，再窮也留到有好裝備時自己用；詛咒的會讓裝備變差，不能用。
func TestUsesBlessedScrollItself(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	b.level, b.crew.cfg.goal = 30, 45
	b.bag = nil
	b.give(t, 900, goodWeapon(t, b), 1, " ($9)")
	b.give(t, 901, 240087, 1, "")
	if b.enchant(now) != nil {
		t.Fatal("詛咒的強化卷軸不能用")
	}
	b.give(t, 902, 140087, 1, "")
	if !b.pawns() || b.treasure(time.Now()) != 0 {
		t.Errorf("沒有人收購，不用特地去賣：窮 %v，要賣 %d", b.pawns(), b.treasure(time.Now()))
	}
	pkt := b.enchant(now.Add(time.Minute))
	if pkt == nil {
		t.Fatal("賣不掉的祝福卷軸應該自己用")
	}
	if r := packet.NewReader(pkt.RawBytes()); r.ReadD() != 902 || r.ReadD() != 900 {
		t.Error("應該用祝福的卷軸強化手上的武器")
	}
}

// 編隊時身上一定要有回家的卷軸：走散了才回得了村，也才不會害整隊用走的。
func TestCarriesHomeScroll(t *testing.T) {
	b, _ := squadOf(t)
	b.give(t, 1, adenaID, 1000, "")
	if n := b.wanted(homeScrollID, nil); n != 2 {
		t.Errorf("沒有卷軸，應該買 2 張，卻是 %d", n)
	}
	b.give(t, 2, ivoryHomeID, 1, "")
	if n := b.wanted(homeScrollID, nil); n != 0 {
		t.Errorf("象牙塔的也能用，不必再買，卻要買 %d 張", n)
	}
	b.crew.cfg.goal = 0 // 陪著主人時，錢夠多才買
	b.bag = b.bag[:len(b.bag)-1]
	if n := b.wanted(homeScrollID, nil); n != 0 {
		t.Errorf("沒有編隊又沒什麼錢，先不買，卻要買 %d 張", n)
	}
}

// 一個人快沒水、每條路都要經過打不贏的怪物時，用卷軸回最近的村莊買水，就算不是自己的基地。
func TestScrollsForWaterWhenCutOff(t *testing.T) {
	now := time.Now()
	for name, c := range map[string]struct {
		spoil func(b *companion)
		want  bool
	}{
		"沒有安全的路": {func(*companion) {}, true},
		"肯特附近":   {func(b *companion) { b.at = point{33236, 32652} }, true},
		"還有水":    {func(b *companion) { b.give(t, 905, healPotionID, fewWater+1, fmt.Sprintf(" (%d)", fewWater+1)) }, false},
		"沒有卷軸":   {func(b *companion) { b.bag = b.bag[:1] }, false},
		"錢不夠買":   {func(b *companion) { b.bag[0].count = stockGold - 1 }, false},
		"太重背不動":  {func(b *companion) { b.load = loadNoRegen }, false},
		"剛用過卷軸":  {func(b *companion) { b.nextHome = now.Add(time.Minute) }, false},
		"已經在村莊裡": {func(b *companion) { b.at = b.nearestTown().at }, false},
	} {
		b := fighter(t, 41, 800)
		b.onTerrain(t)
		b.mode, b.crew.cfg.goal, b.camp, b.load, b.bag = modeFree, 45, 50, 56, nil
		b.mapID, b.at = 4, point{34036, 32930} // 正式伺服器上有人在這裡沒水練了四十幾分鐘
		b.give(t, 901, adenaID, 17547, " (17547)")
		b.give(t, 902, homeScrollID, 6, " (6)")
		if b.homeScroll() != 0 {
			t.Fatal("這裡的卷軸不會送回自己的基地")
		}
		c.spoil(b)
		if pkt := b.waterRun(now); (pkt != nil) != c.want {
			t.Errorf("%s：用卷軸是 %v", name, pkt != nil)
		}
	}
}

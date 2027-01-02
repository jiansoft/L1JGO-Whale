package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

const giftArrowID = 49310 // 象牙塔的箭

// 45 級以後，整隊比較快的職業繼續編隊，自己練比較快的妖精與黑暗妖精自己去。
func TestStrongElvesTrainAlone(t *testing.T) {
	for _, tt := range []struct {
		class  int
		level  byte
		grows  bool
		reason string
	}{
		{classKnight, strongFrom, true, "騎士要繼續編隊"},
		{classDragonKnight, strongFrom, true, "龍騎士要繼續編隊"},
		{classElf, strongFrom - 1, true, "還不到等級的妖精要編隊"},
		{classElf, strongFrom, false, "妖精自己練"},
		{classDarkElf, strongFrom, false, "黑暗妖精自己練"},
	} {
		b := growingCompanion(t, tt.class, tt.level)
		b.crew.cfg.goal = 60
		if b.growing() != tt.grows || b.orphaned() == tt.grows {
			t.Errorf("%s：編隊 %v、自己練 %v", tt.reason, b.growing(), b.orphaned())
		}
		if b.seceder = true; !b.growing() {
			t.Error("自創血盟的要帶自己的人，不受職業影響")
		}
	}
}

func TestGrowsBeforeJoiningOwner(t *testing.T) {
	b := fighter(t, 8, 100)
	b.crew.cfg.goal = 20
	b.crew.expect(place{4, point{33426, 32823}}, time.Now())
	if _, _, ok := b.reunite(time.Now()); ok {
		t.Error("還沒練到指定的等級，不該去找主人")
	}
	b.observe(objectPacket(objectSpec{id: ownerID, at: point{b.at.x + 2, b.at.y}, name: "主人"}))
	if b.mode != modeFree {
		t.Error("看到主人也不用跟著")
	}
	b.observe(chatFrom(channelNormal, "主人: 跟我來"))
	if b.mode != modeFollow || b.growing() {
		t.Error("主人叫了就要聽他的")
	}
	b.mode, b.level = modeFree, 20
	if b.growing() {
		t.Error("已經練到了")
	}
	b.crew.ownerSeen, b.crew.toldBy = time.Time{}, time.Time{}
	b.give(t, 990, adenaID, 50000, " (50000)")
	if b.growing() || b.stockUpTo() != stockFull || b.thirstyBelow() != stockLow {
		t.Error("主人不在，不用編隊，但是水要照練功的量帶")
	}
	b.crew.cfg.goal = 0
	if b.stockUpTo() != potionsFull || b.thirstyBelow() != potionsLow {
		t.Error("沒有指定等級的照舊")
	}
}

func TestStaysInValleyUntilThirteen(t *testing.T) {
	b := growingCompanion(t, classKnight, 7)
	b.onTerrain(t)
	b.crew.cfg.goal = 20
	out, cave := gate{mapID: beginnerMap, toMap: 4}, gate{mapID: beginnerMap, toMap: valleyCave}
	if !b.nestling() || b.suitable(out) || b.suitable(cave) {
		t.Error("7 級應該留在隱藏之谷，還不能進地監")
	}
	b.level = caveLevel
	b.give(t, 700, healPotionID, 20, " (20)")
	b.give(t, 701, valleyScrollID, caveScrolls, " (2)")
	if !b.suitable(cave) {
		t.Error("水和卷軸都夠，可以進地監了")
	}
	b.mapID = valleyCave
	if b.homesick() {
		t.Error("水還很多，不用回來")
	}
	b.bag = b.bag[1:]
	if pkt := b.resupply(time.Now()); !b.homesick() || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_USE_ITEM {
		t.Error("水喝完了應該用卷軸回來")
	}
	b.mapID, b.level = beginnerMap, 13
	if b.nestling() || !b.suitable(out) {
		t.Error("13 級該去大陸了")
	}
}

func TestSavesSecondLessonForLevelTwelve(t *testing.T) {
	b := growingCompanion(t, classKnight, 6)
	b.tutored, b.coached = 1, 1
	if !b.unequipped() {
		t.Error("平常 5 級就去領裝備")
	}
	b.crew.cfg.goal = 20
	if b.unequipped() {
		t.Error("要自己練上去的，12 級再領送得比較多")
	}
	b.level, b.exp = 12, 21000
	if b.unequipped() {
		t.Error("還能在隱藏之谷練很久，不急著領")
	}
	b.exp = 28400
	if !b.unequipped() {
		t.Error("快 13 級了，該去領了")
	}
	b.mode, b.weaned, b.mapID, b.at = modeFree, true, rally.mapID, rally.at
	if !b.squadding() {
		t.Error("沒有卷軸可以回隱藏之谷，應該繼續跟隊伍練功")
	}
	b.give(t, 980, valleyScrollID, 1, "")
	if b.squadding() {
		t.Error("有卷軸就該回去領了")
	}
	b.mapID, b.outfits = beginnerMap, uniformTries
	if b.unequipped() {
		t.Error("去過了")
	}
}

func TestDropsDeadWeight(t *testing.T) {
	const crossbowID, clawID = 174, 156 // 鋼爪只有黑暗妖精能拿
	b := growingCompanion(t, classKnight, 8)
	now := time.Now()
	b.give(t, 700, longSwordID, 1, " ($9)")
	b.give(t, 701, clawID, 1, "")
	b.give(t, 702, healPotionID, 90, " (90)")
	b.give(t, 703, giftArrowID, 1000, " (1000)")
	b.load = loadComfort
	if b.unburden(now) != nil {
		t.Error("還背得動，不用丟")
	}
	b.load = loadComfort + 1
	dropped := map[int32]bool{}
	for i := range 5 {
		if pkt := b.unburden(now.Add(time.Duration(i) * 2 * time.Second)); pkt != nil {
			r := packet.NewReader(pkt.RawBytes())
			if pkt.RawBytes()[0] != packet.C_OPCODE_DESTROY_ITEM {
				t.Fatal("應該是丟棄道具")
			}
			dropped[r.ReadD()] = true
		}
	}
	if !dropped[701] || !dropped[703] || dropped[700] || dropped[702] {
		t.Errorf("該丟鋼爪與箭，留下手上的劍與藥水，丟了 %v", dropped)
	}
	elf := growingCompanion(t, classElf, 8)
	elf.give(t, 700, crossbowID, 1, " ($9)")
	elf.give(t, 701, longSwordID, 1, "")
	elf.give(t, 703, giftArrowID, 1000, " (1000)")
	elf.load = 200
	if elf.unburden(now) != nil {
		t.Error("妖精要留著箭，也要留一把劍")
	}
}

func TestDrinksInsteadOfWalkingBack(t *testing.T) {
	b := growingCompanion(t, classKnight, 8)
	b.onTerrain(t)
	b.at = point{32580, 32880} // 離新手導師很遠
	b.hp, b.maxHP = 50, 100
	b.give(t, 700, healPotionID, 40, " (40)")
	b.crew.cfg.goal = 20
	if _, _, ok := b.treat(time.Now()); ok {
		t.Error("水很多，不用走回去補")
	}
	b.hp = 65
	if b.drink(time.Now()) == nil {
		t.Error("沒有怪的時候先把血喝回來")
	}
	b.at = point{32677, 32846}
	if b.selfHealing() {
		t.Error("新手導師就在旁邊，不用喝水")
	}
}

func TestCarefulWhenDeathCostsExp(t *testing.T) {
	b := fighter(t, 10, 100)
	b.crew.cfg.goal = 20
	b.exp = 20000
	if b.caution() != 1 {
		t.Error("10 級以下倒下不扣經驗")
	}
	b.level = 13
	if b.caution() <= 1 {
		t.Error("倒下會扣經驗，要更小心")
	}
	b.crew.cfg.goal = 0
	if b.caution() != 1 {
		t.Error("陪主人的時候照平常判斷")
	}
}

func TestGivesUpEndlessChase(t *testing.T) {
	b := fighter(t, 13, 250)
	b.onTerrain(t)
	b.crew.cfg.goal = 20
	b.mode = modeFree
	now := time.Now()
	b.wild(t, mobID, goblinID, point{b.at.x + 14, b.at.y})
	if _, ok := b.prey(now); ok {
		t.Error("13 級不用特地跑十幾格去打哥布林")
	}
	b.wild(t, mobID, wolfID, point{b.at.x + 4, b.at.y})
	b.engage(mobID, false)
	if _, _, ok := b.fight(now.Add(5 * time.Second)); !ok {
		t.Fatal("應該追過去")
	}
	if _, _, ok := b.fight(now.Add(chaseFor + time.Second)); ok || b.target != 0 {
		t.Error("追了很久都碰不到，應該放棄")
	}
}

func TestSkipsPoorPreyForAWhile(t *testing.T) {
	b := fighter(t, 9, 150)
	b.crew.cfg.goal = 20
	now := time.Now()
	b.wild(t, mobID, wolfID, point{b.at.x + 3, b.at.y})
	if id, _ := b.prey(now); id != mobID {
		t.Fatal("應該打狼人")
	}
	delete(b.actors, mobID)
	b.wild(t, mobID+1, 97000, point{b.at.x + 12, b.at.y})
	if _, ok := b.prey(now.Add(time.Second)); ok {
		t.Error("剛打完狼人，不用特地走過去打哥布林")
	}
	if _, ok := b.prey(now.Add(3 * time.Minute)); !ok {
		t.Error("一直沒有好的，哥布林也可以打")
	}
	b.crew.cfg.goal = 0
	if _, ok := b.prey(now.Add(time.Second)); !ok {
		t.Error("平常陪主人時不用這麼挑")
	}
}

// 伺服器不會告訴射箭的人怪物倒下了。
func TestKnowsWhenShotKills(t *testing.T) {
	b := growingCompanion(t, classElf, 8)
	b.give(t, 700, 174, 1, " ($9)")
	wolf := b.wild(t, mobID, wolfID, point{b.at.x + 5, b.at.y})
	b.exp, b.expSince = 5000, time.Now()
	b.engage(mobID, true)
	b.observe(hitPacket(b.id, mobID, uint16(wolf.HP/2)))
	b.gainExp(5010)
	if _, ok := b.actors[mobID]; !ok {
		t.Fatal("才射掉一半的血，還沒死")
	}
	b.observe(hitPacket(b.id, mobID, uint16(wolf.HP/2)))
	if _, ok := b.actors[mobID]; !ok {
		t.Fatal("還沒拿到經驗，不一定死了")
	}
	b.gainExp(5092)
	if _, ok := b.actors[mobID]; ok || b.kills != 1 {
		t.Error("射死了就該換下一隻")
	}
}

func TestReportsProgress(t *testing.T) {
	b := fighter(t, 8, 100)
	b.exp, b.expSince = 5000, time.Now()
	seen, now := map[string]*progress{}, time.Now()
	if line := b.bulletin(seen, true, time.Minute, now); !strings.Contains(line, "8級 經5000") {
		t.Errorf("回報「%s」", line)
	}
	b.exp, b.level, b.deaths = 7000, 9, 1
	line := b.bulletin(seen, false, time.Minute, now.Add(30*time.Second))
	if !strings.Contains(line, "8 → 9 級") || !strings.Contains(line, "第 1 次倒下") {
		t.Errorf("回報「%s」", line)
	}
	if line = b.bulletin(seen, false, time.Minute, now.Add(time.Hour)); !strings.Contains(line, "沒有經驗") {
		t.Errorf("很久沒進展卻回報「%s」", line)
	}
}

// 沒錢沒水時，掉的東西抵不過受的傷的怪不划算；跑不還手的怪不受影響。
func TestCountsTheCostOfWounds(t *testing.T) {
	b := fighter(t, 13, 260)
	b.crew.cfg.goal = 20
	b.con = 16
	if poor, rich := b.mend(150, 6, 0), b.mend(150, 6, 480); rich != 0 || poor < 60 {
		t.Errorf("沒掉錢要坐 %.0f 秒、掉的錢夠買水要坐 %.0f 秒", poor, rich)
	}
	broke := b.mend(150, 6, 0)
	b.give(t, 1, adenaID, 50000, "")
	if saved := b.mend(150, 6, 0); saved >= broke {
		t.Errorf("有存款可以買水，應該恢復得比較快：%.0f 秒、沒錢 %.0f 秒", saved, broke)
	}
	b.load = loadNoRegen
	if b.regen() != 0 {
		t.Error("背太重時不會自然回血")
	}
}

func TestSellsScrollsWhilePoor(t *testing.T) {
	b := growingCompanion(t, classKnight, 14)
	b.onTerrain(t)
	b.mode, b.mapID, b.at, b.crew.cfg.goal = modeFree, 4, rally.at, 30
	b.give(t, 701, weaponScrollID, 1, "")
	b.give(t, 704, homeScrollID, 1, "")
	b.give(t, 702, adenaID, 500, "")
	b.give(t, 703, healPotionID, 20, " (20)")
	if b.treasure(time.Now()) != weaponScrollID {
		t.Fatal("窮的時候，武器卷軸應該拿去賣")
	}
	now := time.Now()
	if b.enchant(now) != nil {
		t.Error("要賣的卷軸不該用掉")
	}
	m, _, ok := b.planShopping(shopRange, now)
	if !ok || !buys(m.shop, weaponScrollID) {
		t.Errorf("應該去收購卷軸的店：%v %v", ok, m.place)
	}
	b.bag = b.bag[:len(b.bag)-1] // 水喝完了
	if m, _, ok = b.planShopping(shopRange, now); !ok || !sells(m.shop, healPotionID) {
		t.Errorf("身上有卷軸要賣，也要先買水：%v %v", ok, m.place)
	}
	b.give(t, 702, adenaID, pawnBelow, "")
	if b.count(adenaID) >= pawnBelow && b.treasure(now) != 0 {
		t.Error("有錢了，卷軸留著自己用")
	}
}

// 變形、復活、解除咀咒的卷軸自己用不到，商店收的價錢卻不低：各留幾個，其他的賣掉。
func TestSellsIdleScrolls(t *testing.T) {
	b, now := trainee(t, classKnight, 20), time.Now()
	for id, keep := range idle {
		b.give(t, 960, id, 7, " (7)")
		if got := b.excess(b.bag[len(b.bag)-1]); got != 7-keep {
			t.Errorf("%d 要留 %d 個，卻賣 %d 個", id, keep, got)
		}
		b.bag[len(b.bag)-1].count = keep
		if got := b.excess(b.bag[len(b.bag)-1]); got != 0 {
			t.Errorf("%d 只剩 %d 個，卻還要賣 %d 個", id, keep, got)
		}
		if b.crew.book.price[id] < 50 {
			t.Errorf("沒有商店收購 %d", id)
		}
		b.lose(960)
	}
	b.give(t, 960, morphScrollID, 7, " (7)")
	b.bag[len(b.bag)-1].gift = true
	if b.excess(b.bag[len(b.bag)-1]) != 0 {
		t.Error("主人給的不能賣")
	}
	b.bag[len(b.bag)-1].gift, b.mode = false, modeFollow
	if b.excess(b.bag[len(b.bag)-1]) != 0 {
		t.Error("跟著主人時留著，他可能會要")
	}
	b.mode, b.load = modeFree, loadNoRegen
	if !b.laden() {
		t.Error("太重了，賣掉卷軸又有錢拿，該去賣")
	}
	b.lose(960)
	b.give(t, 960, reviveScrollID, 1, "")
	if b.laden() || b.treasure(now) != 0 {
		t.Error("只有一張要留著的，不用特地去賣")
	}
}

// 用不到的一整疊值不少錢時，一個人練功的走遠一點也去賣；有隊伍的等回村再說。去不了就晚一點再看。
func TestTravelsToSellAHaul(t *testing.T) {
	const shopNearby = 10 // 平常只在這附近逛
	start := func(t *testing.T, scrolls int32) (*companion, time.Time) {
		b, now := trainee(t, classKnight, 20), time.Now()
		b.onTerrain(t)
		b.nextFarShop, b.str, b.con = now.Add(time.Hour), 18, 18
		b.give(t, 950, adenaID, 2000, " (2000)")
		b.give(t, 951, healPotionID, 20, " (20)")
		b.give(t, 952, homeScrollID, 2, " (2)")
		b.give(t, 960, morphScrollID, scrolls, " (9)")
		return b, now
	}
	price := (func() int32 { b, _ := start(t, 1); return b.crew.book.price[morphScrollID] })()
	enough := (haul + price - 1) / price
	b, now := start(t, enough)
	b.give(t, 961, uncurseID, 4, " (4)")
	m, trip, ok := b.planShopping(shopNearby, now)
	if !ok || !buys(m.shop, morphScrollID) || !trip.apart || b.nextHaul.Sub(now) != retryEvery {
		t.Fatalf("要去收變形卷軸的店，卻是 %v：%v", m.place, ok)
	}
	if b.treasure(now.Add(retryEvery-time.Second)) != 0 || b.treasure(now.Add(retryEvery)) != morphScrollID {
		t.Error("賣不掉的話，過一陣子才再去")
	}
	if b, now = start(t, enough-1); b.treasure(now) != 0 {
		t.Error("值不了多少錢，不要特地去")
	}
	if b, now = start(t, enough); b.teamed() || b.treasure(now) != morphScrollID {
		t.Error("一個人練功時該去")
	}
	if b.captain = "隊長"; b.treasure(now) != 0 {
		t.Error("有隊伍的不要離開")
	}
	b, now = start(t, enough)
	b.give(t, 961, weaponScrollID, 1, "")
	if b.treasure(now) != weaponScrollID {
		t.Error("先去賣最值錢的")
	}
	b, now = start(t, enough)
	b.lose(950) // 沒有錢搭傳送師，附近又沒有店收
	for _, m := range b.crew.book.merchants {
		b.noWay[m.place] = now.Add(time.Hour)
	}
	if _, _, ok := b.planShopping(shopNearby, now); ok || b.nextHaul.Sub(now) != retryEvery {
		t.Error("去不了，晚一點再看")
	}
}

func TestBuysOnlyWhatItCanCarry(t *testing.T) {
	b := growingCompanion(t, classKnight, 14)
	b.load = 60
	if b.canCarry() < potionsFull {
		t.Errorf("還很輕，卻只背得動 %d 瓶", b.canCarry())
	}
	light := b.canCarry()
	b.load = 111
	if n := b.canCarry(); n <= 0 || n >= light {
		t.Errorf("負重 111 應該還能背幾瓶，卻是 %d", n)
	}
	b.load = loadNoRegen
	if b.canCarry() != 0 {
		t.Error("再重就不會自然回血了")
	}
}

func TestDropsSurplusFreebiesWhenHeavy(t *testing.T) {
	b := growingCompanion(t, classIllusionist, 12)
	b.kept = map[int32]time.Time{}
	b.give(t, 700, ivoryHasteID, 30, " (30)")
	b.load = loadComfort
	if b.unburden(time.Now()) != nil {
		t.Error("還背得動，不必丟")
	}
	b.load = loadNoRegen + 5
	w := b.unburden(time.Now())
	if w == nil {
		t.Fatal("背著一大疊新手藥水超重，應該丟掉一些")
	}
	r := packet.NewReader(w.RawBytes())
	if id, n := r.ReadD(), r.ReadD(); id != 700 || n != 22 {
		t.Errorf("應該丟掉 22 瓶、留 8 瓶，卻丟了 %d 的 %d 個", id, n)
	}
}

func TestDropsBulkyJunkToCarryWater(t *testing.T) {
	const bigShieldID = 20242
	b := growingCompanion(t, classElf, 14)
	b.onTerrain(t)
	b.mode, b.mapID, b.at, b.crew.cfg.goal = modeFree, 4, rally.at, 30
	b.kept = map[int32]time.Time{}
	b.give(t, 700, 174, 1, " ($9)") // 拿弓就不能拿盾
	b.give(t, 701, bigShieldID, 1, "")
	b.load = loadNoRegen + 5
	if b.unburden(time.Now()) == nil {
		t.Error("用不到又重的盾牌應該丟掉，換成背水")
	}
}

// 只有到不了的地方才收購的東西等於不值錢；編隊練功時早一點丟，才背得動水。
func TestDropsWhatNobodyBuys(t *testing.T) {
	const bigShieldID = 20242
	b, _ := squadOf(t)
	if price := b.crew.book.price[bigShieldID]; price != 0 {
		t.Fatalf("大盾牌只有海賊島的商人收，走不到，卻算成 %d 元", price)
	}
	b.give(t, 920, 172, 1, "") // 騎士用不到的弓
	b.give(t, 921, blindPotionID, 2, " (2)")
	b.load = loadTidy
	if b.unburden(time.Now()) != nil {
		t.Error("還很輕，不急著丟")
	}
	b.load = loadTidy + 10
	dropped := map[int32]bool{}
	for i := range 4 {
		if pkt := b.unburden(time.Now().Add(time.Duration(i) * 2 * time.Second)); pkt != nil {
			dropped[packet.NewReader(pkt.RawBytes()).ReadD()] = true
		}
	}
	if !dropped[920] || dropped[921] {
		t.Errorf("賣不掉的弓應該丟掉，賣得掉的藥水要留著賣，實際丟了 %v", dropped)
	}
}

// 打開整袋藥水之後超過負重的一半，馬上丟掉多的。
func TestShedsWaterWhenTooHeavy(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	b.bag = nil
	b.give(t, 900, ivoryWaterID, 100, " (100)")
	b.load = loadNoRegen - 1
	if b.unburden(now) != nil {
		t.Error("還會自己回血，水不要丟")
	}
	b.load = loadNoRegen + 20
	pkt := b.unburden(now.Add(2 * time.Second))
	if pkt == nil {
		t.Fatal("超過一半了，應該丟掉多的水")
	}
	if r := packet.NewReader(pkt.RawBytes()); r.ReadD() != 900 || r.ReadD() != b.surplus(b.bag[0]) {
		t.Error("應該一次丟到能回血")
	}
}

// 箭太多時重到不能攻擊，要丟到剩一千支；不重的時候留著。
func TestElfShedsExtraArrows(t *testing.T) {
	const ivoryArrow, orichalcum = 49310, 40748
	_, elf := squadOf(t)
	now := time.Now()
	elf.bag = nil
	elf.give(t, 900, ivoryArrow, 1000, " (1000)")
	elf.give(t, 901, orichalcum, 3000, " (3000)")
	elf.load = loadNoRegen - 1
	if pkt := elf.unburden(now); pkt != nil {
		t.Error("不重就不用丟箭")
	}
	for i := range 4 {
		elf.load = loadNoHit + 10
		pkt := elf.unburden(now.Add(time.Duration(i+1) * 2 * time.Second))
		if pkt == nil {
			break
		}
		r := packet.NewReader(pkt.RawBytes())
		id, count := r.ReadD(), r.ReadD()
		for k := range elf.bag {
			if elf.bag[k].id == id {
				elf.bag[k].count -= count
			}
		}
	}
	if elf.arrows() != arrowsMost {
		t.Errorf("還剩 %d 支箭，應該剩 %d", elf.arrows(), arrowsMost)
	}
}

// 40 級起替自己設稱號，已經有稱號就不再改。
func TestClaimsTitleOnce(t *testing.T) {
	b, _ := squadOf(t)
	now := time.Now()
	b.id, b.honor, b.level = 77, "圓桌之王", titleLevel-1
	if b.style(now) != nil {
		t.Error("等級不夠，不能設稱號")
	}
	b.level = titleLevel
	pkt := b.style(now)
	if pkt == nil {
		t.Fatal("應該設稱號")
	}
	r := packet.NewReader(pkt.RawBytes())
	if who, title := r.ReadS(), r.ReadS(); who != b.charName || title != "圓桌之王" {
		t.Errorf("替 %q 設了 %q", who, title)
	}
	if b.style(now.Add(time.Second)) != nil {
		t.Error("還沒收到回應，不要一直送")
	}
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CHARTITLE)
	w.WriteD(b.id)
	w.WriteS("圓桌之王")
	b.observe(w.Bytes())
	if b.title != "圓桌之王" || b.style(now.Add(time.Hour)) != nil {
		t.Errorf("稱號是 %q，設好以後不該再設", b.title)
	}
}

// 四百瓶自我加速藥水佔了六成的重量，太重時只留五十瓶。
func TestShedsExtraHastePotions(t *testing.T) {
	b, _ := squadOf(t)
	b.bag = nil
	b.give(t, 900, hastePotionID, 403, " (403)")
	b.load = loadNoRegen
	pkt := b.unburden(time.Now())
	if pkt == nil {
		t.Fatal("重到不會自然回血，應該丟掉多的加速藥水")
	}
	if r := packet.NewReader(pkt.RawBytes()); r.ReadD() != 900 || r.ReadD() != 403-hastesMost {
		t.Error("應該只留五十瓶")
	}
}

func TestElfDropsWeaponsAndBooksSheCannotUse(t *testing.T) {
	now := time.Now()
	b := fighter(t, 21, 281)
	b.onTerrain(t)
	b.class, b.crew.cfg.goal, b.mode, b.mapID, b.at, b.load = classElf, 45, modeFree, rally.mapID, rally.at, 130
	b.give(t, 501, 156, 1, "")   // 鋼爪：妖精不能拿
	b.give(t, 502, 40265, 1, "") // 黑暗精靈水晶(暗隱術)：妖精學不會
	b.give(t, 504, 40173, 1, "") // 魔法書(吸血鬼之吻)：以後學得會
	b.give(t, 505, 40173, 1, "") // 但不用留兩本
	b.give(t, 503, 40005, 1, "") // 蠟燭
	dropped := map[int32]bool{}
	for i := range 6 {
		if pkt := b.unburden(now.Add(time.Duration(i) * 2 * time.Second)); pkt != nil {
			r := packet.NewReader(pkt.Bytes())
			dropped[r.ReadD()] = true
		}
	}
	if !dropped[501] || !dropped[502] || !dropped[503] || !dropped[505] || dropped[504] {
		t.Errorf("背太重時應該只丟用不到的東西，卻丟了 %v", dropped)
	}
	swords := []int32{}
	for _, it := range b.bag {
		if it.info != nil && it.info.Category == data.CategoryWeapon && b.sidearm(it) {
			swords = append(swords, it.info.ItemID)
		}
	}
	if len(swords) != 1 {
		t.Errorf("備用武器只留一把，現在留了 %v", swords)
	}
}

// 備用武器挑輕的；只有重的時，背太重就不留。喝了沒有用的勇敢藥水，背太重時也不留。
func TestElfCarriesALightSidearm(t *testing.T) {
	b := fighter(t, 45, 580)
	b.onTerrain(t)
	b.class, b.crew.cfg.goal, b.mode, b.load, b.bag = classElf, 60, modeFree, 90, nil
	b.give(t, 501, 143, 1, "") // 戰斧：一百二十
	b.give(t, 502, bravePotionID, 10, "")
	kept := func(id int32) bool {
		i := slices.IndexFunc(b.bag, func(it bagItem) bool { return it.id == id })
		return !b.useless(b.bag[i])
	}
	if it := b.bag[0]; !b.sidearm(it) || !kept(502) {
		t.Error("背得動時，重的也留著")
	}
	b.load = 121
	if it := b.bag[0]; b.sidearm(it) || kept(502) {
		t.Error("背太重時不要留著戰斧和喝不了的勇敢藥水，要空出來背水")
	}
	b.load = 90
	b.give(t, 503, 4, 1, "") // 匕首
	if b.sidearm(b.bag[0]) || !b.sidearm(b.bag[2]) {
		t.Error("有輕的就留輕的")
	}
	b.class = classKnight
	b.load = 121
	if !kept(502) {
		t.Error("騎士喝得了，要留著")
	}
}

// 快沒水又背不動很久時，強化過但是用不到的重裝備也丟；還有水就照舊留著給血盟的人。
func TestDropsJunkToMakeRoomForWater(t *testing.T) {
	now := time.Now()
	b := fighter(t, 46, 600)
	b.onTerrain(t)
	b.class, b.crew.cfg.goal, b.mode, b.load, b.bag = classElf, 45, modeFree, 117, nil // 練到指定的等級了，主人不在
	b.mapID, b.at = rally.mapID, rally.at
	b.give(t, 500, 169, 1, " ($9)") // 獵人之弓
	b.give(t, 501, 143, 1, "")      // 戰斧
	b.give(t, 503, giftArrowID, 500, "")
	b.str, b.dex = 12, 35
	b.bag[1].enchant = 6
	if b.unburden(now) != nil {
		t.Error("先等一陣子，看血盟裡有沒有人要")
	}
	now = now.Add(chokeFor)
	pkt := b.unburden(now)
	if pkt == nil {
		t.Fatal("沒有水又背不動，要丟掉戰斧")
	}
	if r := packet.NewReader(pkt.Bytes()); r.ReadD() != 501 {
		t.Error("丟的應該是戰斧")
	}
	b.kept = map[int32]time.Time{}
	b.load = 105
	if b.unburden(now.Add(time.Minute)) != nil {
		t.Error("還背得動水，留著")
	}
	b.load = 117
	b.give(t, 502, healPotionID, 30, "")
	if b.unburden(now.Add(chokeFor*2)) != nil {
		t.Error("還有水，留著")
	}
}

func TestStrongOnesStillFight(t *testing.T) {
	now := time.Now()
	b := fighter(t, 60, 2300) // 升一級要三千多萬經驗，照兩個小時算的話什麼怪物都看不上
	b.give(t, 901, 60, 1, " ($9)")
	b.crew.cfg.goal, b.str, b.dex, b.ac = 70, 33, 17, -119
	b.wild(t, mobID, int32(45398), point{32681, 32843})
	if id, _ := b.prey(now); id != mobID {
		t.Errorf("60 級旁邊有打得贏的怪物，應該去打，標準是每秒 %.0f 點經驗", b.standard(now))
	}
	b.level = 20
	if least := b.standard(now); least < 1 {
		t.Errorf("20 級還是要挑，標準卻只有 %.1f", least)
	}
}

func TestDropsExtraConsumablesWhenHeavy(t *testing.T) {
	b := growingCompanion(t, classElf, 50)
	b.crew.cfg.goal = 70
	b.give(t, 900, strongPotionID, 106, " (106)")
	b.give(t, 902, adenaID, pawnBelow, "") // 夠有錢，強化卷軸留著自己用
	for _, one := range []struct{ item, have, drop int32 }{
		{healPotionID, 106, 106}, // 有夠多強力治癒藥水了
		{strongPotionID, 106, 4}, // 丟到能自己回血就好
		{40088, 63, 53},          // 變形卷軸
		{weaponScrollID, 12, 0},
		{40007, 1, 1}, // 烏木魔杖不會用
	} {
		b.give(t, 901, one.item, one.have, fmt.Sprintf(" (%d)", one.have))
		it := b.bag[len(b.bag)-1]
		b.load = loadNoRegen
		if n := b.surplus(it); n != one.drop {
			t.Errorf("太重時，%d 個 %s 應該丟 %d 個，卻是 %d", one.have, it.name, one.drop, n)
		}
		b.load = loadComfort
		if n := b.surplus(it); n != 0 && one.item != 40007 {
			t.Errorf("還背得動，%s 卻要丟 %d 個", it.name, n)
		}
		b.bag = b.bag[:len(b.bag)-1]
	}
}

// 負重超過一半就完全不會自然回血回魔，水再多也抵不過：每個職業都一次丟到剛好能回，但是要留幾瓶。
func TestDropsWaterToRegen(t *testing.T) {
	for _, class := range []int{classElf, classKnight} {
		b := growingCompanion(t, class, 25)
		b.crew.cfg.goal = 45
		b.give(t, 900, ivoryWaterID, 90, " (90)")
		b.str, b.con, b.load = 11, 12, loadNoRegen+10
		n := b.surplus(b.bag[0])
		if left := int32(b.load) - b.loadOf(n*b.bag[0].info.Weight/1000); left >= loadNoRegen || left < loadNoRegen-2*loadSlack {
			t.Errorf("太重了，應該一次丟到能回血，卻只丟 %d 瓶，負重剩 %d", n, left)
		}
		b.load = loadNoRegen - 1
		if n := b.surplus(b.bag[0]); n != 0 {
			t.Errorf("已經會回血了，不必丟 %d 瓶水", n)
		}
		b.load, b.bag[0].count = loadNoHit, potionsFull+2
		if n := b.surplus(b.bag[0]); n != 2 {
			t.Errorf("至少留 %d 瓶水，卻要丟 %d 瓶", potionsFull, n)
		}
	}
}

func TestElfGoesToBuyArrows(t *testing.T) {
	now := time.Now()
	b := growingCompanion(t, classElf, 50)
	b.onTerrain(t)
	b.mode, b.mapID, b.at, b.crew.cfg.goal = modeFree, 4, camps[4].at, 70
	b.hp, b.maxHP, b.nextFarShop = 1900, 1900, now.Add(time.Hour)
	b.give(t, 900, 35, 1, " ($9)") // 沒箭時先拿劍
	b.give(t, 901, 189, 1, "")
	b.give(t, 902, healPotionID, 100, " (100)")
	b.give(t, 903, adenaID, 50000, "")
	b.give(t, 905, homeScrollID, 2, " (2)")
	m, _, ok := b.planShopping(shopRange, now)
	if !ok || !sells(m.shop, arrowID) {
		t.Fatalf("沒有箭了應該去買，卻是 %v %v", ok, m.place)
	}
	if n := b.wanted(arrowID, m.shop); n != arrowsMost {
		t.Errorf("有錢時應該一次買 %d 支，卻是 %d", arrowsMost, n)
	}
	b.give(t, 904, arrowID, 500, " (500)")
	if m, _, ok := b.planShopping(shopRange, now); ok && b.wanted(arrowID, m.shop) != 0 {
		t.Error("還有五百支箭，不用再買")
	}
}

// 新手區太擠、已經去說話之島練功的人，重新上線時不要先用卷軸回去，到了才發現沒有位子。
func TestStaysOnIslandAfterLogin(t *testing.T) {
	now := time.Now()
	b, _ := squadOf(t)
	b.mode, b.level, b.exp, b.mapID, b.at = modeFree, 6, 1500, camps[islandCamp].mapID, camps[islandCamp].at
	b.weaned, b.captain = false, ""
	b.give(t, 930, valleyScrollID, 3, " (3)")
	b.give(t, 931, healPotionID, 30, " (30)")
	for range 20 {
		now = now.Add(time.Second)
		if pkt, _ := b.decide(now); used(pkt) == 930 {
			t.Fatal("一上線就用卷軸回隱藏之谷")
		}
	}
	if !b.weaned || !b.squadding() {
		t.Error("應該留在說話之島編隊練功")
	}

	// 13 級以前還有卷軸，新手區的地監也有位子時，決定好了才回去
	b.level, b.exp, b.nextHome = caveLevel+1, 9000, time.Time{}
	b.bag[len(b.bag)-1].count, b.bag[len(b.bag)-2].count = caveWater+10, cavePasses
	back := false
	for range 20 {
		now = now.Add(time.Second)
		pkt, _ := b.decide(now)
		back = back || used(pkt) == 930
	}
	if !back {
		t.Error("地監有空位，應該用卷軸回去")
	}
}

// 賣得掉的雜物不丟：重到不能回血時跑一趟去賣；全部賣不到多少錢，或重到快不能攻擊時才丟。
func TestSellsJunkInsteadOfDestroying(t *testing.T) {
	const junk = 172
	for name, tt := range map[string]struct {
		load         byte
		price        int32
		laden, throw bool
	}{
		"還不重":     {loadTidy + 10, worthSelling, false, false},
		"太重就去賣":   {loadNoRegen, worthSelling, true, false},
		"太重又不值錢":  {loadNoRegen, worthSelling - 1, false, true},
		"快不能攻擊了":  {loadNoFight, worthSelling, true, true},
		"商店不收就丟掉": {loadTidy + 10, 0, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			b, _ := squadOf(t)
			prices := maps.Clone(b.crew.book.price)
			prices[junk] = tt.price
			old := b.crew.book.price
			b.crew.book.price = prices
			defer func() { b.crew.book.price = old }()
			b.bag = nil
			b.give(t, 920, junk, 1, "")
			b.load = tt.load
			if b.laden() != tt.laden {
				t.Errorf("要特地去賣是 %v", !tt.laden)
			}
			if (b.unburden(time.Now()) != nil) != tt.throw {
				t.Errorf("丟掉是 %v", !tt.throw)
			}
		})
	}
}

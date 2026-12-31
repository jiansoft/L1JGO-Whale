package main

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

const (
	ivoryAxe, bigAxe, greatShield = 147, 148, 20242 // 象牙塔斧頭、巨斧、大盾牌
	oakStaff, manaStaff           = 128, 122        // 橡木魔法杖、每次多回 8 點魔力的拉斯塔巴德魔杖
)

// trainee 是離開新手區、正在練功的人；沒有隊伍。
func trainee(t *testing.T, class int, level byte) *companion {
	t.Helper()
	b := growingCompanion(t, class, level)
	b.crew.cfg.goal, b.mode, b.mapID, b.at = 45, modeFree, rally.mapID, rally.at
	b.hp, b.maxHP, b.mp, b.maxMP, b.expSince = 300, 300, 60, 60, time.Now()
	b.crew.members[b.charName] = b
	return b
}

func mage(t *testing.T, level byte) *companion {
	t.Helper()
	b := trainee(t, classWizard, level)
	b.str, b.dex, b.con, b.intel, b.wis, b.sp, b.mp, b.maxMP = 8, 7, 14, 18, 17, 12, 200, 200
	b.teach(4, 6, 10)
	return b
}

func (b *companion) gainOf(id int32) int { return b.gain(b.crew.book.items.Get(id), 0) }

// 鋼爪只有沉默洞穴賣得便宜：錢還不多時也要知道去得了，不然會去存別家貴三倍的，一直存不到。
func TestDarkElfSavesForAffordableClaw(t *testing.T) {
	const novice, claw, cheap = 156, 161, 40000 // 象牙塔鋼爪、大馬士革 鋼爪
	b := trainee(t, classDarkElf, 22)
	b.onTerrain(t)
	b.str, b.dex, b.con, b.ac = 18, 14, 12, -7
	b.give(t, 900, novice, 1, " ($9)")
	b.give(t, 950, adenaID, 1000, " (1000)") // 還付不起去那裡的車資
	now := time.Now()
	i := slices.IndexFunc(b.offers(now), func(w ware) bool { return w.info.ItemID == claw })
	if i < 0 || b.offered[i].price != cheap {
		t.Fatalf("應該知道哪裡買得到 %d 元的大馬士革鋼爪", cheap)
	}
	b.desire = ambition{claw, cheap}
	b.give(t, 951, healPotionID, 40, " (40)")
	b.give(t, 950, adenaID, 57000, " (58000)")
	b.give(t, 952, homeScrollID, 1, "")
	if m, trip, ok := b.planShopping(shopRange, now); !ok || m.mapID != silentMap || len(trip.legs) == 0 {
		t.Errorf("錢夠了，應該去沉默洞穴買，實際去 %v", m.place)
	}
	if b.desire = (ambition{}); b.suitable(gate{action: "teleport", mapID: 4, toMap: silentMap}) {
		t.Error("沒有要買東西時不用去")
	}
}

// 雙手武器打得比較痛，但要放下盾牌，兩件事一起算；法師靠魔法打怪，魔力回得快的法杖比打得痛的斧頭好。
func TestWeighsWholeOutfit(t *testing.T) {
	const oldTwoHander = 143 // 戰斧：比新手的斧頭還弱
	b := trainee(t, classRoyal, 30)
	b.str, b.dex = 17, 10
	b.give(t, 1, ivoryAxe, 1, " ($9)")
	b.give(t, 2, greatShield, 1, " ($117)")
	open := trainee(t, classRoyal, 30)
	open.str, open.dex = 17, 10
	open.give(t, 1, ivoryAxe, 1, " ($9)")
	if with, without := b.gainOf(bigAxe), open.gainOf(bigAxe); with <= 0 || without <= with {
		t.Errorf("30 級的王族應該想換巨斧，而且沒有盾牌可以失去時更想換：有盾 %d、沒盾 %d", with, without)
	}
	if g := b.gainOf(oldTwoHander); g > 0 {
		t.Errorf("比較弱又要放下盾牌的不該換，卻說強 %d", g)
	}

	for _, set := range b.refits(b.crew.book.items.Get(bigAxe), 0) {
		if slices.ContainsFunc(set, func(it bagItem) bool { return slotOf(it.info) == world.SlotShield }) {
			t.Error("拿雙手武器時盾牌會被收起來，不能算進去")
		}
	}

	m := mage(t, 20)
	m.give(t, 1, oakStaff, 1, " ($9)")
	if g := m.gainOf(manaStaff); g < 100 {
		t.Errorf("魔力是法師的命脈，多回魔的法杖應該強很多，只算出千分之 %d", g)
	}
	if g := m.gainOf(31); g > 0 { // 長劍
		t.Errorf("法師不該想拿長劍，卻說強 %d", g)
	}
}

// 本來拿雙手武器時盾牌沒有用；換成單手武器要連收在背包裡的盾牌一起算。
func TestShieldComesBackWithOneHandedWeapon(t *testing.T) {
	b := trainee(t, classKnight, 20)
	b.str, b.dex = 18, 12
	b.give(t, 1, 143, 1, " ($9)")
	b.give(t, 2, greatShield, 1, "")
	if b.gainOf(greatShield) != 0 {
		t.Error("拿著雙手武器，不能單獨拿盾牌")
	}
	sets := b.refits(b.crew.book.items.Get(ivoryAxe), 0)
	if len(sets) != 1 || !slices.ContainsFunc(sets[0], func(it bagItem) bool { return slotOf(it.info) == world.SlotShield }) {
		t.Fatalf("改拿單手武器時應該把盾牌也拿起來：%v", sets)
	}
	b.give(t, 3, ivoryAxe, 1, "")
	if got := used(b.wear(time.Now())); got != 3 {
		t.Errorf("應該換成單手斧，卻用了 %d", got)
	}
}

// 手上沒有武器時什麼都打不倒：在存魔法袋的錢也要先買一把，而且比買水還急。
func TestUnarmedBuysWeaponFirst(t *testing.T) {
	b := trainee(t, classKnight, 14)
	b.str, b.dex, b.con = 18, 12, 16
	b.give(t, 1, adenaID, 1059, " (1059)")
	if !b.saving() {
		t.Fatal("前提是正在存錢買魔法袋")
	}
	if b.aspire(time.Now()); !b.ready() {
		t.Fatalf("一千元買得起武器，卻不買（想要 %d）", b.desire.item)
	}
	i := slices.IndexFunc(b.crew.book.merchants, func(m merchant) bool { return sells(m.shop, longSwordID) && sells(m.shop, healPotionID) })
	shop := b.crew.book.merchants[max(i, 0)].shop
	r := packet.NewReader(b.deal(shop, 77).RawBytes())
	_, _, _ = r.ReadD(), r.ReadC(), r.ReadH()
	if info := b.crew.book.items.Get(shop.SellingItems[r.ReadD()].ItemID); slotOf(info) != world.SlotWeapon {
		t.Errorf("應該先買武器，卻買了%s", info.Name)
	}
}

// 法師倒下時掉了法杖：有錢就先買一把，不管正在存什麼錢；匕首對法師沒有幫助，不用買。
func TestMageReplacesLostStaff(t *testing.T) {
	const dagger = 4
	b := mage(t, 10)
	b.give(t, 1, adenaID, 420, " (420)")
	b.desire = ambition{manaStaff, 10000}
	items := b.crew.book.items
	if !b.sensible(items.Get(oakStaff), 300) {
		t.Error("空手時三百元的法杖應該馬上買")
	}
	if b.sensible(items.Get(dagger), 5) {
		t.Error("法師拿匕首不比空手好")
	}
	b.give(t, 2, dagger, 1, " ($9)")
	if b.gainOf(oakStaff) <= 0 {
		t.Error("有法杖時應該換成法杖")
	}
}

// 有了目標就存錢，不把錢花在差一點點的東西上；存夠了就去買。買不到時換別的目標。
func TestSavesForBetterGear(t *testing.T) {
	now := time.Now()
	b := trainee(t, classKnight, 24)
	b.charName = "乙" // 不偏好武士刀
	b.str, b.dex = 16, 11
	b.give(t, 1, ivoryAxe, 1, " ($9)")
	b.give(t, 2, potionBagID, 1, "")
	b.give(t, 3, adenaID, 9000, " (9000)")
	book := *b.crew.book // 只看武器，盔甲也一樣划算
	b.crew.book = &book
	book.wares = slices.DeleteFunc(slices.Clone(book.wares), func(w ware) bool { return w.info.Category != data.CategoryWeapon })
	b.desire = ambition{bigAxe, 12000}
	if b.ready() || b.sensible(b.crew.book.items.Get(20110), 5000) {
		t.Error("還差一點就存夠了，不該先花五千元買盔甲")
	}
	if !b.sensible(b.crew.book.items.Get(greatShield), 1200) {
		t.Error("很便宜又有用的可以先買")
	}
	b.renameItem(3, "金幣")
	b.bag[2].count = 17000
	if b.aspire(now); b.desire.item != bigAxe || !b.ready() {
		t.Fatalf("錢夠了，應該去買最值得的巨斧，卻想要 %d", b.desire.item)
	}
	if b.giveUp(bigAxe, now); b.desire.item != 0 {
		t.Error("去不了就先放棄")
	}
	if b.aspire(now); b.desire.item == bigAxe || b.desire.item == 0 {
		t.Errorf("放棄之後應該先想別的，卻想要 %d", b.desire.item)
	}
	if b.aspire(now.Add(shunFor + time.Second)); b.desire.item != bigAxe {
		t.Error("過一陣子可以再試")
	}
}

// 賺得快的人願意等比較久，賺得慢的先買眼前買得起的。
func TestIncomeDecidesPatience(t *testing.T) {
	now := time.Now()
	b := trainee(t, classKnight, 24)
	b.give(t, 1, adenaID, 1000, " (1000)")
	b.expSince = now.Add(-10 * time.Minute)
	poor := b.income(now)
	b.bag[0].count = 21000
	if rich := b.income(now); rich < poor*5 {
		t.Errorf("十分鐘賺了兩萬，每分鐘卻只從 %.0f 變成 %.0f", poor, rich)
	}
	b.bag[0].count = 500
	before := b.income(now)
	if b.bag[0].count = 500; b.income(now) != before {
		t.Error("花掉的錢不算賺的")
	}
}

// 自己用不到、隊友換上去更好的裝備，讓給隊友。
func TestHandsDownGear(t *testing.T) {
	now := time.Now()
	knight, buddy := squadOf(t)
	for _, b := range []*companion{knight, buddy} {
		b.crew.cfg.goal = 45
		b.str, b.dex = 18, 12
	}
	knight.give(t, 1, bigAxe, 1, " ($9)")
	knight.give(t, 2, greatShield, 1, "")
	buddy.class, buddy.bag = classKnight, nil
	buddy.give(t, 3, ivoryAxe, 1, " ($9)")
	for range 2 { // 第二次才看得到對方的近況
		for _, b := range []*companion{knight, buddy} {
			b.nextCovet = time.Time{}
			b.report(now)
			b.march(now)
		}
	}
	if !slices.Contains(buddy.coveted, greatShield) {
		t.Fatalf("拿單手武器的隊友應該想要大盾牌，卻想要 %v", buddy.coveted)
	}
	if id, n := knight.present(buddy.charName, knight.crew.roll()[buddy.charName]); id != 2 || n != 1 {
		t.Errorf("應該把大盾牌讓給他，卻給了 %d 共 %d 個", id, n)
	}
}

// 隊長升得比自己快很多時換一隊，不要跟去打不動的地方。
func TestLeavesCaptainWhoOutgrewHim(t *testing.T) {
	now := time.Now()
	knight, buddy := squadOf(t)
	knight.crew.cfg.goal = 45
	knight.report(now)
	buddy.report(now)
	if captain, _ := buddy.crew.enlist(buddy.charName, now); captain != knight.charName {
		t.Fatalf("前提是跟著%s，現在跟著 %q", knight.charName, captain)
	}
	knight.level = buddy.level + squadGap + 1
	knight.report(now)
	if captain, _ := buddy.crew.enlist(buddy.charName, now); captain != "" {
		t.Errorf("隊長高太多級了，不該再跟著 %q", captain)
	}
}

// 只存錢買去得了的店賣的東西：到不了、或路上的怪物太強的不算，價格也不能用那裡的。
func TestWantsOnlyWhatIsInReach(t *testing.T) {
	const steelClaw, swampBow = 161, 176 // 大馬士革鋼爪在沉默洞穴比較便宜；拉斯塔巴德弓只有狄亞得要塞賣
	now := time.Now()
	b := trainee(t, classDarkElf, 20)
	b.give(t, 1, adenaID, 60000, " (60000)")
	at := map[int32]int32{}
	for _, w := range b.offers(now) {
		at[w.info.ItemID] = w.price
	}
	if _, ok := at[swampBow]; ok {
		t.Error("狄亞得要塞去不了，不該想買那裡的弓")
	}
	if at[steelClaw] != 125000 {
		t.Errorf("路上安全的只有賣 125000 的那家，卻當成 %d", at[steelClaw])
	}
	if at[bigAxe] != 12000 {
		t.Errorf("巨斧在大陸就買得到，價格卻是 %d", at[bigAxe])
	}
	if b.offers(now.Add(time.Minute)); !b.nextOffers.Equal(now.Add(offersEvery)) {
		t.Error("不用每次都重新算路線")
	}
}

// 錢夠了就專程去買，不會因為剛跑遠買過水就一直等。
func TestQuestDoesNotWaitForErrands(t *testing.T) {
	now := time.Now()
	b := trainee(t, classDragonKnight, 24)
	b.str, b.dex = 16, 11
	b.give(t, 1, ivoryAxe, 1, " ($9)")
	b.give(t, 2, potionBagID, 1, "")
	b.give(t, 3, adenaID, 17000, " (17000)")
	b.give(t, 4, healPotionID, 60, " (60)")
	b.nextFarShop = now.Add(farShopEvery)
	b.desire = ambition{bigAxe, 12000}
	b.give(t, 5, homeScrollID, 1, "") // 沒有卷軸時會先就近買一張
	m, _, ok := b.planShopping(shopRange, now)
	if !ok || !sells(m.shop, bigAxe) {
		t.Fatalf("應該去買巨斧：%v %v", ok, m.place)
	}
	b.at = point{33084, 33300}
	if m, _, ok := b.planShopping(shopRange, now.Add(time.Second)); ok && sells(m.shop, bigAxe) {
		t.Error("剛出發過，路上被打斷要等一下再去")
	}
	if m, _, ok := b.planShopping(shopRange, now.Add(questEvery+time.Second)); !ok || !sells(m.shop, bigAxe) {
		t.Error("過一陣子要再去")
	}
}

// 一半的騎士習慣武士刀配盾牌：手上有強化過的巨斧也會換；其他騎士照傷害挑。
func TestSomeKnightsPreferKatana(t *testing.T) {
	const axe, katana, shield = 148, 41, 20231
	some := 0
	for i := range 200 {
		if b := growingCompanion(t, classKnight, 25); i >= 0 {
			if b.charName = fmt.Sprint("騎士", i); b.swordsman() {
				some++
			}
		}
	}
	if some < 70 || some > 130 {
		t.Errorf("兩百個騎士裡有 %d 個拿武士刀，應該大約一半", some)
	}
	for name, likes := range map[string]bool{"甲": true, "乙": false} {
		b := growingCompanion(t, classKnight, 25)
		b.charName, b.str, b.dex, b.con = name, 18, 12, 18
		if b.swordsman() != likes {
			t.Fatalf("%s 的喜好應該是 %v", name, likes)
		}
		b.give(t, 1, axe, 1, " ($9)")
		b.bag[len(b.bag)-1].enchant = 6
		if got := b.gain(b.crew.book.items.Get(katana), 0) > 0; got != likes {
			t.Errorf("%s 拿著 +6 巨斧，要不要換武士刀：%v", name, got)
		}
		b.bag[len(b.bag)-1].equipped = false
		b.give(t, 2, katana, 1, " ($9)")
		if got := b.gain(b.crew.book.items.Get(axe), 6) > 0; got == likes {
			t.Errorf("%s 拿著武士刀，要不要換回巨斧：%v", name, got)
		}
		if likes && b.gain(b.crew.book.items.Get(shield), 0) <= 0 {
			t.Errorf("拿武士刀的要想買盾牌")
		}
	}
	if b := growingCompanion(t, classRoyal, 25); b.swordsman() {
		t.Error("只有騎士才這樣")
	}
}

// 龍騎士一半用鎖鏈劍、一半用雙手劍：手上有強化過的巨斧也會換。
func TestDragonKnightsDropAxes(t *testing.T) {
	const axe, greatsword, chain = 148, 52, 273
	for name, whips := range map[string]bool{"甲": true, "乙": false} {
		b := growingCompanion(t, classDragonKnight, 25)
		b.charName, b.str, b.dex, b.con = name, 18, 12, 18
		if b.half() != whips {
			t.Fatalf("%s 的喜好應該是 %v", name, whips)
		}
		b.give(t, 1, axe, 1, " ($9)")
		b.bag[len(b.bag)-1].enchant = 6
		liked, other := int32(greatsword), int32(chain)
		if whips {
			liked, other = other, liked
		}
		if b.gain(b.crew.book.items.Get(liked), 0) <= 0 {
			t.Errorf("%s 拿著 +6 巨斧，應該想換成喜歡的武器", name)
		}
		if b.gain(b.crew.book.items.Get(other), 0) > 0 {
			t.Errorf("%s 不該把 +6 巨斧換成另一半的武器", name)
		}
		if !slices.ContainsFunc(b.crew.book.wares, func(w ware) bool { return w.info.ItemID == liked }) {
			t.Errorf("%s 喜歡的武器沒有地方買", name)
		}
	}
}

// 強化卷軸很貴、每張只強一點：就算買得起，也先買便宜又有用的頭盔。
func TestBuysArmorBeforeScroll(t *testing.T) {
	const axe = 148
	b := growingCompanion(t, classKnight, 32)
	b.charName, b.str, b.dex, b.con = "乙", 18, 12, 18
	b.mode, b.exp, b.crew.cfg.goal, b.mapID, b.at = modeFree, 4_000_000, 45, 4, rally.at
	b.expSince, b.goldMade = time.Now().Add(-time.Hour), 20_000
	b.give(t, 1, axe, 1, " ($9)")
	b.bag[len(b.bag)-1].enchant = 4
	b.give(t, 2, adenaID, 200_000, " (200000)")
	for range 8 { // 買到不想買裝備為止
		b.nextOffers = time.Time{}
		b.aspire(time.Now())
		info := b.crew.book.items.Get(b.desire.item)
		if info == nil {
			t.Fatal("裝備買齊之後應該想買強化卷軸")
		}
		if !enchants(info.ItemID) {
			for i := range b.bag {
				if b.bag[i].info != nil && slotOf(b.bag[i].info) == slotOf(info) {
					b.bag[i].equipped = false
				}
			}
			b.give(t, 100+info.ItemID, info.ItemID, 1, " ($117)")
			b.bag[len(b.bag)-1].equipped = true
			continue
		}
		if b.wearing(world.SlotHelm) < 0 || b.wearing(world.SlotBoots) < 0 || b.wearing(world.SlotArmor) < 0 {
			t.Error("還有空著的部位就想買卷軸了")
		}
		return
	}
	t.Error("一直在買裝備")
}

package main

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

func TestRichShareWithPoorTeammate(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	captain.give(t, 905, adenaID, 40000, "")
	captain.report(now)
	archer.report(now)
	archer.march(now)
	w := captain.donate(now)
	if w == nil || w.Bytes()[0] != packet.C_OPCODE_DROP {
		t.Fatal("旁邊的隊友沒錢，應該分給他")
	}
	if captain.donate(now.Add(almsEvery+time.Second)) != nil {
		t.Error("他還沒撿走，不要一直丟")
	}
	// 錢出現在隊長腳邊：給誰的就誰撿
	const pile = firstGroundID + 1
	for _, b := range []*companion{captain, archer} {
		b.litter = map[int32]leftover{pile: {at: captain.at}}
	}
	if _, _, ok := captain.collect(now); ok {
		t.Error("自己丟的不該自己撿回來")
	}
	if _, _, ok := archer.collect(now); !ok {
		t.Error("留給他的錢應該去撿")
	}
}

func TestSharesWaterWithCaptain(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	archer.give(t, 905, healPotionID, 20, " (20)")
	captain.report(now)
	archer.report(now)
	archer.march(now)
	if archer.donate(now) == nil {
		t.Error("隊長沒水了，應該分一半給他")
	}
	captain.give(t, 906, healPotionID, 10, " (10)")
	captain.report(now)
	if archer.donate(now.Add(almsExpire+time.Second)) != nil {
		t.Error("隊長還有水，不用給")
	}
}

// 錢不多也會分給沒水又沒錢的隊友；他還有水或買得起時就不分。
func TestSharesMoneyForWater(t *testing.T) {
	captain, archer := squadOf(t)
	captain.give(t, 905, adenaID, 3900, "")
	thirsty := post{hp: 100, room: 30, stock: map[int32]int32{adenaID: 55}}
	if id, n := captain.present(archer.charName, thirsty); id != 905 || n != (3900-potionBagGold)/3 {
		t.Errorf("留下買魔法袋的錢，剩下的應該分三分之一給他：%d ×%d", id, n)
	}
	for why, p := range map[string]post{
		"還有水":   {hp: 100, room: 30, water: 12, stock: map[int32]int32{adenaID: 55}},
		"自己買得起": {hp: 100, room: 30, stock: map[int32]int32{adenaID: 900}},
	} {
		if id, n := captain.present(archer.charName, p); id != 0 {
			t.Errorf("他%s，不用給 %d ×%d", why, id, n)
		}
	}
	archer.captain = captain.charName
	archer.give(t, 906, healPotionID, 20, " (20)")
	if _, n := archer.present(captain.charName, post{water: 4, room: 3}); n != 3 {
		t.Errorf("隊長只背得動 3 瓶，卻給了 %d 瓶", n)
	}
	if _, n := archer.present("別的隊友", post{water: 4, room: 30}); n != 8 {
		t.Errorf("應該分到兩個人差不多多，卻給了 %d 瓶", n)
	}
}

// pool 讓兩個人在集合的村莊裡回報近況：隊長有 captainGold 元、隊員有 archerGold 元。
func pool(t *testing.T, captainGold, archerGold int32) (captain, archer *companion, now time.Time) {
	t.Helper()
	captain, archer = squadOf(t)
	now = time.Now()
	captain.give(t, 905, adenaID, captainGold, "")
	archer.give(t, 906, adenaID, archerGold, "")
	for range 2 {
		captain.report(now)
		archer.report(now)
		archer.march(now)
	}
	return captain, archer, now
}

// 兩個人的錢都不夠買魔法袋，湊起來就夠了：先給擋在前面的隊長買。
func TestPoolsMoneyForPotionBag(t *testing.T) {
	captain, archer, now := pool(t, 900, 1600)
	if name, _, lack := captain.crew.nextBuyer(0, now); name != captain.charName || lack != potionBagGold-900 {
		t.Fatalf("應該先湊給隊長 %d 元，卻是 %q %d 元", potionBagGold-900, name, lack)
	}
	if _, _, ok := captain.sponsor(now); ok {
		t.Error("輪到自己買，不該把錢給別人")
	}
	if archer.donate(now) != nil {
		t.Error("隊長不缺水也不缺錢，不是用分的")
	}
	pkt, _, ok := archer.sponsor(now)
	if !ok || pkt == nil || pkt.Bytes()[0] != packet.C_OPCODE_DROP {
		t.Fatal("隊員應該把錢放在隊長旁邊")
	}
	r := packet.NewReader(pkt.RawBytes())
	r.ReadH()
	r.ReadH()
	if id, gold := r.ReadD(), r.ReadD(); id != 906 || gold != potionBagGold-900 {
		t.Errorf("應該給 %d 元，卻是道具 %d ×%d", potionBagGold-900, id, gold)
	}
	if captain.wanted(healPotionID, nil) != 0 {
		t.Error("馬上就有魔法袋了，不用先在店裡買水")
	}
	if archer.wanted(healPotionID, nil) != savingWater {
		t.Error("還沒輪到的人先買幾瓶應急的水")
	}
}

func TestDoesNotPoolTooLittle(t *testing.T) {
	captain, archer, now := pool(t, 500, 900)
	if name, _, _ := captain.crew.nextBuyer(0, now); name != "" {
		t.Errorf("湊起來也不夠，不該湊給 %q", name)
	}
	if _, _, ok := archer.sponsor(now); ok {
		t.Error("湊不到一份，錢先留著")
	}
	if captain.pooling(captain.band()) {
		t.Error("湊不到一份，不用留在村裡等")
	}
}

// 已經有魔法袋的，把多的錢給還沒有的；自己留夠買一趟水的錢。
func TestSupplierHelpsOthers(t *testing.T) {
	captain, archer, now := pool(t, 2500, 100)
	captain.give(t, 907, potionBagID, 1, "")
	captain.report(now)
	if captain.saving() {
		t.Fatal("已經有魔法袋，不用再存")
	}
	if name, _, _ := captain.crew.nextBuyer(0, now); name != "" {
		t.Errorf("隊長要留 %d 元買水，湊不到一份，卻輪到 %q", captain.pocket(), name)
	}
	captain.give(t, 908, healPotionID, 30, " (30)")
	captain.report(now)
	if name, _, lack := captain.crew.nextBuyer(0, now); name != archer.charName || lack != potionBagGold-100 {
		t.Errorf("隊長的水夠多了，應該湊給隊員，卻是 %q %d 元", name, lack)
	}
	if _, _, ok := captain.sponsor(now); !ok {
		t.Error("隊長應該把錢給隊員")
	}
}

// 錢撿走以後，別人馬上可以再給同一個人。
func TestSeveralPeopleChipIn(t *testing.T) {
	captain, archer, now := pool(t, 900, 1600)
	if !captain.crew.leaveFor(captain.charName, place{archer.mapID, archer.at}, now) {
		t.Fatal("還沒有人給過")
	}
	const pile = firstGroundID + 1
	captain.litter = map[int32]leftover{pile: {at: archer.at}}
	if _, _, ok := captain.collect(now); !ok {
		t.Fatal("應該去撿")
	}
	clear(captain.litter)
	now = now.Add(almsTaken + time.Second)
	if _, _, ok := captain.collect(now); ok {
		t.Error("已經撿走了")
	}
	if !captain.crew.leaveFor(captain.charName, place{archer.mapID, archer.at}, now) {
		t.Error("前一份已經撿走，應該可以再給")
	}
}

// 魔法袋裡的水不能轉手：有很多時把店裡買的都分給沒水的人。
func TestSharesShopWaterFirst(t *testing.T) {
	captain, archer := squadOf(t)
	captain.give(t, 905, ivoryWaterID, 80, " (80)")
	captain.give(t, 906, healPotionID, 6, " (6)")
	dry := post{hp: 100, room: 30, stock: map[int32]int32{adenaID: 500}}
	if id, n := captain.present(archer.charName, dry); id != 906 || n != 6 {
		t.Errorf("應該把店裡買的水分給他，卻是 %d ×%d", id, n)
	}
	captain.hp = captain.maxHP / 3
	if pkt := captain.drink(time.Now()); pkt == nil || packet.NewReader(pkt.RawBytes()).ReadD() != 905 {
		t.Error("自己應該先喝不能給人的")
	}
}

// 背不動整袋的法師只能到店裡買水。隊友很有錢時，不用等他喝完就先給。
func TestFundsCasterEarly(t *testing.T) {
	captain, archer := squadOf(t)
	captain.give(t, 904, potionBagID, 1, "") // 自己已經有魔法袋，不用存錢
	captain.give(t, 905, adenaID, 6000, "")
	mage := post{hp: 100, class: classWizard, level: 15, water: 12, room: 90, hastes: 1, stock: map[int32]int32{adenaID: 60}}
	if id, n := captain.present(archer.charName, mage); id != 905 || n != 2000 {
		t.Errorf("應該先分錢給法師買水：%d ×%d", id, n)
	}
}

// 有錢的幫快沒水的隊友湊足買水的錢，在野外就先給，隊長才會判斷回村划算。
func TestTreatsThirstyTeammate(t *testing.T) {
	captain, archer := squadOf(t)
	captain.give(t, 904, potionBagID, 1, "")
	captain.give(t, 905, adenaID, 27000, "")
	knight := post{hp: 100, class: classKnight, level: 15, water: 9, room: 50, hastes: 1, stock: map[int32]int32{adenaID: 900}}
	if id, n := captain.present(archer.charName, knight); id != 905 || n != 50*bottleGold-900 {
		t.Errorf("應該補足他買水不夠的錢：%d ×%d", id, n)
	}
	knight.stock[adenaID] = 50 * bottleGold
	if id, _ := captain.present(archer.charName, knight); id != 0 {
		t.Error("他自己買得起，不用給")
	}
	knight.stock[adenaID], knight.water = 900, 40
	if id, _ := captain.present(archer.charName, knight); id != 0 {
		t.Error("他的水還很多，不用給")
	}
}

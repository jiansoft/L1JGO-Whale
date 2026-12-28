package main

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// squadOf 是一個騎士隊長和一個妖精隊員，都在銀騎士村外自己練功。
func squadOf(t *testing.T) (captain, archer *companion) {
	t.Helper()
	captain = fighter(t, 14, 250)
	archer = growingCompanion(t, classElf, 13)
	archer.crew = captain.crew
	captain.charName, archer.charName = "隊長", "隊員"
	captain.crew.cfg.goal = 20
	captain.crew.members = map[string]*companion{"隊長": captain, "隊員": archer}
	later := time.Now().Add(24 * time.Hour)
	captain.crew.idled = map[string]time.Time{"隊長": later, "隊員": later} // 不去地下練功
	captain.onTerrain(t)
	for i, b := range []*companion{captain, archer} {
		b.mode, b.exp, b.mapID, b.at = modeFree, 40000, 4, point{33084 + int32(i)*2, 33391}
	}
	archer.hp, archer.maxHP, archer.ac = 130, 130, 0
	archer.give(t, 901, 174, 1, " ($9)")
	archer.give(t, 902, arrowID, 500, " (500)")
	return captain, archer
}

func TestSquadFollowsCaptain(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	captain.report(now)
	archer.report(now)
	archer.march(now)
	if archer.captain != "隊長" {
		t.Fatalf("妖精應該跟著騎士，隊長卻是 %q", archer.captain)
	}
	captain.march(now)
	if captain.captain != "" || !now.Before(captain.recruitBy) {
		t.Errorf("隊長不用跟人（%q），而且要邀隊員入隊", captain.captain)
	}

	near := point{captain.at.x - 1, captain.at.y}
	captain.wild(t, mobID, wolfID, near)
	archer.wild(t, mobID, wolfID, near)
	if _, ok := archer.nextFoe(now); ok {
		t.Error("隊長還沒動手，不該搶先")
	}
	captain.engage(mobID, false)
	captain.report(now)
	if id, _ := archer.nextFoe(now); id != mobID {
		t.Errorf("應該幫隊長打 %d，卻選了 %d", mobID, id)
	}

	captain.target, captain.at = 0, point{captain.at.x + 9, captain.at.y}
	captain.report(now)
	before := archer.at.distance(captain.at)
	if _, _, ok := archer.march(now); !ok || archer.at.distance(captain.at) >= before {
		t.Error("隊長走開了，應該跟上去")
	}

	captain.level = tutorBelow - 1 // 倒下後降級，回隱藏之谷了
	captain.report(now)
	if _, _, ok := archer.march(now.Add(3 * time.Second)); ok {
		t.Error("隊長不在時應該自己決定要做什麼")
	}
}

func TestSquadDaresStrongerMonsters(t *testing.T) {
	const snakeID = 45222
	captain, archer := squadOf(t)
	now := time.Now()
	captain.hp, captain.maxHP, captain.ac = 360, 360, 0
	captain.give(t, 903, healPotionID, 30, " (30)")
	captain.wild(t, mobID, snakeID, point{captain.at.x + 1, captain.at.y})
	alone := captain.winnable(mobID, now)
	captain.report(now)
	archer.report(now)
	archer.march(now)
	if help := captain.squadHelp(squadSoon); help <= 0 {
		t.Fatal("隊員在旁邊，應該算成幫手")
	}
	if alone || !captain.winnable(mobID, now) {
		t.Errorf("蛇女：一個人 %v、有隊員 %v，應該有隊員才敢打", alone, captain.winnable(mobID, now))
	}
}

func TestNoSquadInValley(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	archer.mapID, archer.level = beginnerMap, 9
	captain.report(now)
	archer.report(now)
	if _, _, ok := archer.march(now); ok || archer.captain != "" {
		t.Error("還在隱藏之谷，各自練功就好")
	}
	archer.crew.cfg.goal = 0
	archer.mapID, archer.level = 4, 13
	archer.report(now)
	if _, _, ok := archer.march(now.Add(3 * time.Second)); ok {
		t.Error("沒有指定目標等級時，照平常陪主人")
	}
}

func TestSquadPicksOneCaptain(t *testing.T) {
	captain, archer := squadOf(t)
	other := fighter(t, 13, 240) // 另一個騎士，等級比較低
	other.crew, other.charName = captain.crew, "副手"
	other.mode, other.exp, other.mapID, other.at = modeFree, 30000, 4, captain.at
	captain.crew.members["副手"] = other
	now := time.Now()
	everyone := []*companion{captain, archer, other}
	for _, b := range everyone {
		b.report(now)
	}
	for _, b := range []*companion{other, archer, captain} {
		b.march(now)
	}
	if captain.captain != "" || other.captain != "隊長" || archer.captain != "隊長" {
		t.Errorf("三個人應該編成一隊，隊長卻是 %q、%q、%q", captain.captain, other.captain, archer.captain)
	}
	if n := len(captain.band()); n != 2 {
		t.Errorf("隊長帶了 %d 個人", n)
	}
}

func TestCaptainGathersAndRestsTheSquad(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	archer.at = point{rally.at.x + 100, rally.at.y} // 隊員還在遠方
	captain.at = point{rally.at.x + 20, rally.at.y}
	refresh := func() {
		captain.report(now)
		archer.report(now)
	}
	refresh()
	archer.march(now)
	if captain.march(now); captain.trip.why != whyRally {
		t.Fatalf("人沒到齊，應該回村裡集合，卻在 %q", captain.trip.why)
	}
	archer.at, captain.at = rally.at, rally.at
	refresh()
	if _, _, ok := captain.regroup(now); !ok {
		t.Error("剛到村裡，應該先等大家買東西")
	}
	now = now.Add(squadWait)
	refresh()
	if _, _, ok := captain.regroup(now); ok {
		t.Error("人到齊了，可以出發")
	}
	archer.hp, captain.hp = archer.maxHP/5, captain.maxHP/2
	refresh()
	if _, _, ok := captain.regroup(now); !ok {
		t.Error("大家血都不夠，應該先休息")
	}
	archer.hp, captain.hp = archer.maxHP, captain.maxHP
	refresh()
	if _, _, ok := captain.regroup(now); ok {
		t.Error("血滿了，可以繼續")
	}
}

// 隊員落後時隊長停下來等，狀態寫「等人」；等久了先走，就不要再寫等人。
func TestShowsWaitingOnlyWhileStandingStill(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	captain.nextGift, captain.nextBag, captain.nextShop, captain.food = now.Add(time.Hour), now.Add(time.Hour), now.Add(time.Hour), 225
	captain.noReturn = now.Add(time.Hour)                        // 不回村集合
	captain.at = point{33400, 32600}                             // 離村莊很遠
	archer.at = point{captain.at.x + squadLag + 5, captain.at.y} // 落後
	for range 2 {
		captain.report(now)
		archer.report(now)
		archer.march(now)
	}
	if !captain.scattered() {
		t.Fatal("前提是隊員落後")
	}
	captain.waitTill = now.Add(-2 * squadWait)
	if captain.roam(now); captain.pastime(now) != "等人" {
		t.Fatalf("應該停下來等人，卻是%s", captain.pastime(now))
	}
	now = now.Add(squadWait + time.Second)
	captain.report(now)
	archer.report(now)
	if captain.roam(now); !captain.scattered() || captain.pastime(now) == "等人" {
		t.Error("等了十五秒，先往前走一段")
	}
	captain.onTerrain(t)
	captain.at, captain.waiting = rally.at, true
	trip, ok := captain.tripTo(place{4, point{33120, 33366}}, 3, whyOrder, now) // 村裡的另一頭
	if captain.trip = trip; !ok {
		t.Fatal("走得到村裡的另一頭")
	}
	if captain.roam(now); captain.pastime(now) != "辦事" {
		t.Errorf("去辦主人交代的事，卻是%s", captain.pastime(now))
	}
}

func TestCaptainAvoidsPaidTeleports(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	captain.give(t, 905, adenaID, 90000, "")
	captain.report(now)
	archer.report(now)
	archer.march(now)
	pays := func() bool {
		return slices.ContainsFunc(captain.outings(farthest, now), func(r arrival) bool {
			return r.gate >= 0 && captain.crew.book.gates[r.gate].price > 0
		})
	}
	if pays() {
		t.Error("帶著隊伍時不該搭要錢的傳送")
	}
	captain.at = point{33612, 33287} // 自己去海音賣東西，隊友還在銀騎士村
	if !pays() {
		t.Error("一個人在外面，應該搭傳送回來找隊伍")
	}
}

func TestSquadAvoidsCastersInNumbers(t *testing.T) {
	const hellHound = 45241 // 地獄犬：魔法會打到旁邊所有人
	captain, archer := squadOf(t)
	now := time.Now()
	for range 2 {
		for _, b := range []*companion{captain, archer} {
			b.report(now)
			b.march(now)
		}
	}
	hound := foeOf(captain.crew.book, hellHound)
	if hound == nil || captain.scorch(hound) < 30 {
		t.Fatal("地獄犬的範圍魔法應該很痛")
	}
	if captain.blown([]actor{{foe: hound}}) {
		t.Error("只有一隻時集火就好")
	}
	if !captain.blown([]actor{{foe: hound}, {foe: hound}}) {
		t.Error("兩隻一起放，妖精撐不住")
	}
}

func TestSquadRestocksTogether(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	for _, b := range []*companion{captain, archer} {
		b.at = point{b.at.x - 120, b.at.y + 60} // 在野外
		b.give(t, 950, adenaID, 600, "")
	}
	captain.give(t, 951, healPotionID, 20, " (20)")
	refresh := func() {
		captain.report(now)
		archer.report(now)
	}
	refresh()
	archer.march(now)
	if _, trip, ok := archer.planShopping(shopRange, now); ok {
		t.Errorf("隊員不該自己跑回村裡買水：%v", trip.place)
	}
	captain.nextRally = time.Time{}
	if captain.march(now); captain.trip.why == whyRally {
		t.Error("隊長還有水可以分，一個人缺水不用整隊回去")
	}
	captain.bag = captain.bag[:len(captain.bag)-1] // 全隊的水都喝完了
	refresh()
	if captain.march(now.Add(3 * time.Second)); captain.trip.why != whyRally {
		t.Errorf("大家都沒水了，應該一起回村買，卻在 %q", captain.trip.why)
	}
}

func TestCaptainCountsStragglers(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	for range 2 {
		captain.report(now)
		archer.report(now)
		archer.march(now)
	}
	for _, c := range []struct {
		behind      int32
		fight, plan bool
	}{{3, true, true}, {squadLag, true, true}, {40, false, true}, {squadStray + 5, false, false}} {
		archer.at = point{captain.at.x + c.behind, captain.at.y}
		archer.report(now)
		if fight, plan := captain.squadHelp(squadSoon) > 0, captain.squadHelp(squadStray) > 0; fight != c.fight || plan != c.plan {
			t.Errorf("隊員落後 %d 格：開打算幫手＝%v、選地方算幫手＝%v", c.behind, fight, plan)
		}
	}
}

func TestLonerRunsForwardWhenChased(t *testing.T) {
	b, _ := squadOf(t)
	delete(b.crew.members, "隊員")
	now := time.Now()
	b.at = point{33050, 32330} // 妖精森林旁邊，附近沒有基地
	if !b.seekGround(now) || !b.trip.far {
		t.Fatalf("應該出發回去找隊伍：%v", b.trip)
	}
	b.fleeUntil = now.Add(time.Second) // 路上被追著打
	before := b.trip.place
	if _, _, ok := b.flee(now); !ok || b.trip.place != before || b.trip.why != whyHunt {
		t.Errorf("應該繼續往前跑，卻變成 %v", b.trip)
	}
}

func TestSquadEscapesHome(t *testing.T) {
	captain, _ := squadOf(t)
	captain.give(t, 910, ivoryTeleportID, 5, " (5)")
	captain.give(t, 911, ivoryHomeID, 5, " (5)")
	w := captain.vanish()
	if w == nil {
		t.Fatal("有卷軸應該可以脫身")
	}
	if id := packet.NewReader(w.RawBytes()).ReadD(); id != 911 {
		t.Errorf("編隊時應該傳送回家，卻用了 %d", id)
	}
}

func TestLonersJoinFullSquads(t *testing.T) {
	captain, _ := squadOf(t)
	now := time.Now()
	everyone := []*companion{captain}
	for i := range squadMost + 1 {
		b := fighter(t, 13, 240)
		b.crew, b.charName = captain.crew, fmt.Sprintf("隊員%d", i)
		b.mode, b.exp, b.mapID, b.at = modeFree, 30000, 4, captain.at
		captain.crew.members[b.charName] = b
		everyone = append(everyone, b)
	}
	delete(captain.crew.members, "隊員")
	for _, b := range everyone {
		b.report(now)
	}
	for i := range squadMost {
		if got, _ := captain.crew.enlist(fmt.Sprintf("隊員%d", i), now); got != "隊長" {
			t.Errorf("第 %d 個人跟了 %q", i+1, got)
		}
	}
	if got, _ := captain.crew.enlist(fmt.Sprintf("隊員%d", squadMost), now); got == "隊長" {
		t.Error("隊伍滿了還收人")
	}
}

// 換隊長、讓位與離隊以後，兩份名單要一致，不然隊友會找不到彼此。
func TestSquadIndexStaysInStep(t *testing.T) {
	c, now := &crew{}, time.Now()
	check := func(step string, want map[string]string) {
		t.Helper()
		got, listed := map[string]string{}, map[string]string{}
		for who, m := range c.squads {
			got[who] = m.captain
		}
		for captain, band := range c.bands {
			for who := range band {
				listed[who] = captain
			}
		}
		if !maps.Equal(got, want) || !maps.Equal(listed, want) {
			t.Errorf("%s：隊員→隊長 %v，隊長→隊員 %v，應該是 %v", step, got, listed, want)
		}
	}
	c.part("甲")
	c.follow("甲", "丙", now)
	c.follow("乙", "丙", now)
	c.follow("乙", "丙", now)
	check("加入", map[string]string{"甲": "丙", "乙": "丙"})
	c.follow("乙", "丁", now)
	check("換隊長", map[string]string{"甲": "丙", "乙": "丁"})
	c.part("甲")
	c.part("乙")
	check("離隊", map[string]string{})
	if len(c.bands) != 0 {
		t.Errorf("沒有隊員的隊長還留著：%v", c.bands)
	}
}

// 很強的人兩個一隊練得最快。
func TestElitesPairUp(t *testing.T) {
	captain, _ := squadOf(t)
	now := time.Now()
	delete(captain.crew.members, "隊員")
	captain.maxHP, captain.hp = eliteLife, eliteLife
	captain.report(now)
	for i := range 3 {
		b := fighter(t, 13, 240)
		b.crew, b.charName = captain.crew, fmt.Sprintf("隊員%d", i)
		b.mode, b.exp, b.mapID, b.at = modeFree, 30000, 4, captain.at
		captain.crew.members[b.charName] = b
		b.report(now)
	}
	followers := 0
	for i := range 3 {
		if got, _ := captain.crew.enlist(fmt.Sprintf("隊員%d", i), now); got == "隊長" {
			followers++
		}
	}
	if followers != 1 {
		t.Errorf("強的隊長帶了 %d 個人，應該只帶一個", followers)
	}
}

func TestLonerHeadsBackToRally(t *testing.T) {
	b, _ := squadOf(t)
	delete(b.crew.members, "隊員")
	b.at = point{33050, 32330} // 妖精森林旁邊，離每個基地都很遠
	if !b.seekGround(time.Now()) || b.trip.mapID != rally.mapID || rally.at.distance(b.trip.at) > squadReach+blockSize {
		t.Errorf("落單的人應該回集合的村莊附近，卻要去 %v", b.trip.place)
	}
}

func TestCaptainWaitsForStragglers(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	captain.give(t, 903, healPotionID, 30, " (30)")
	for range 2 {
		captain.report(now)
		archer.report(now)
		archer.march(now)
	}
	for _, c := range []struct {
		behind int32
		rally  bool
	}{{10, false}, {40, false}, {90, true}} {
		captain.trip, captain.rallyBy, captain.nextRally = journey{}, time.Time{}, time.Time{}
		archer.at = point{captain.at.x + c.behind, captain.at.y}
		archer.report(now)
		captain.regroup(now)
		if got := !captain.rallyBy.IsZero(); got != c.rally {
			t.Errorf("隊員落後 %d 格時，回村集合＝%v，應該是 %v", c.behind, got, c.rally)
		}
	}
}

func TestCaptainStaysNearRally(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	captain.give(t, 903, healPotionID, 30, " (30)")
	for range 2 {
		captain.report(now)
		archer.report(now)
		archer.march(now)
	}
	trip, ok := captain.huntTrip(true, now)
	if !ok || trip.place.mapID != rally.mapID || rally.at.distance(trip.place.at) > squadReach+blockSize {
		t.Errorf("帶隊時應該在村莊附近練功：%v %v", ok, trip.place)
	}
}

// foeOf 依編號找怪物資料，沒有時是 nil。
func foeOf(book *handbook, npcID int32) *data.NpcTemplate {
	for _, g := range book.grounds {
		if g.foe.NpcID == npcID {
			return g.foe
		}
	}
	return nil
}

func TestSquadScrollsHomeToRestock(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	field := point{rally.at.x + 120, rally.at.y + 80}
	for i, b := range []*companion{captain, archer} {
		b.at = point{field.x + int32(i)*2, field.y}
		b.give(t, 911, ivoryHomeID, 5, " (5)")
		b.give(t, 912, adenaID, 150, "")
	}
	refresh := func() {
		captain.report(now)
		archer.report(now)
	}
	refresh()
	archer.march(now)
	if captain.march(now); !captain.rallyBy.IsZero() {
		t.Fatal("只買得起幾瓶水，不值得整隊跑一趟")
	}
	for _, b := range []*companion{captain, archer} {
		b.bag[len(b.bag)-1].count = 900
	}
	refresh()
	w, _, _ := captain.march(now)
	if got := used(w); got != 911 {
		t.Fatalf("錢夠買水了，隊長應該用卷軸回村，卻用了 %d", got)
	}
	refresh()
	w, _, _ = archer.march(now)
	if got := used(w); got != 911 {
		t.Errorf("隊員應該跟著用卷軸回村，卻用了 %d", got)
	}
}

func TestArchersPullForTheCaptain(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	for range 2 {
		captain.report(now)
		archer.report(now)
		archer.march(now)
	}
	at := point{captain.at.x - 6, captain.at.y}
	captain.wild(t, mobID, wolfID, at)
	archer.wild(t, mobID, wolfID, at)
	captain.engage(mobID, false)
	captain.report(now)
	if id, _ := archer.captainFoe(now); id != mobID {
		t.Error("拿弓的應該先把隊長看上的怪物引過來")
	}
	archer.bag = nil // 沒有弓，要走過去打
	if id, _ := archer.captainFoe(now); id != 0 {
		t.Error("近戰的要等隊長先靠近")
	}
}

// 帶著隊伍的隊長身上有強化卷軸時，自己搭傳送去賣，不拖著整隊。
func TestCaptainSellsTreasureAlone(t *testing.T) {
	captain, now := onDuty(t)
	captain.give(t, 905, adenaID, 3000, "")
	captain.give(t, 906, healPotionID, 20, " (20)")
	captain.give(t, 907, weaponScrollID, 1, "")
	captain.give(t, 908, homeScrollID, 1, "")
	m, trip, ok := captain.planShopping(shopRange, now)
	if !ok || !buys(m.shop, weaponScrollID) {
		t.Fatalf("應該去賣卷軸：%v %v", ok, m.place)
	}
	if !trip.apart {
		t.Error("去別的村莊賣東西，不該帶著整隊")
	}
	captain.trip = trip
	captain.report(now)
	if p := captain.crew.posts[captain.charName]; p.squad {
		t.Error("去賣東西時不當隊長，隊員才會另外找人跟")
	}
}

// onDuty 讓隊長帶著一個隊員，準備出發練功。
func onDuty(t *testing.T) (captain *companion, now time.Time) {
	t.Helper()
	captain, archer := squadOf(t)
	now = time.Now()
	captain.report(now)
	archer.report(now)
	archer.march(now)
	archer.report(now)
	captain.report(now)
	if len(captain.band()) != 1 {
		t.Fatalf("應該有一個隊員，卻有 %d 個", len(captain.band()))
	}
	return captain, now
}

// 一個人有一整袋水，不代表別人也有：魔法袋裡的水不能分。
func TestOneSupplierIsNotEnough(t *testing.T) {
	captain, now := onDuty(t)
	captain.at = point{33177, 33368}
	archer := captain.crew.members["隊員"]
	archer.at = captain.at
	captain.give(t, 905, adenaID, 200, "")
	captain.give(t, 906, ivoryWaterID, 80, " (80)")
	captain.give(t, 907, potionBagID, 1, "")
	archer.give(t, 908, adenaID, potionBagGold, "")
	archer.give(t, 909, healPotionID, squadDry, " (3)")
	archer.report(now)
	captain.report(now)
	captain.regroup(now)
	if !captain.rallyBy.IsZero() {
		t.Error("平均還有三瓶以上，不急著回去")
	}
	third := growingCompanion(t, classElf, 13)
	third.crew, third.charName = captain.crew, "第三人"
	third.mode, third.exp, third.mapID, third.at, third.hp, third.maxHP = modeFree, 40000, 4, captain.at, 130, 130
	captain.crew.members[third.charName] = third
	third.report(now)
	third.march(now)
	third.report(now)
	captain.report(now)
	captain.regroup(now)
	if captain.rallyBy.IsZero() {
		t.Error("另外兩個人快沒水了，而且買得起魔法袋，應該回村裡")
	}
}

// 在村裡湊得出一份魔法袋時，隊長要等到買好才出發，但不會一直等。
func TestCaptainWaitsForPotionBag(t *testing.T) {
	captain, now := onDuty(t)
	archer := captain.crew.members["隊員"]
	captain.hp, archer.hp = captain.maxHP, archer.maxHP
	captain.give(t, 905, adenaID, 1500, "")
	captain.give(t, 906, healPotionID, 10, " (10)")
	archer.give(t, 907, adenaID, 900, "")
	archer.give(t, 908, healPotionID, 10, " (10)")
	refresh := func(at time.Time) {
		archer.report(at)
		captain.report(at)
	}
	refresh(now)
	for _, after := range []time.Duration{0, 30 * time.Second, 80 * time.Second} {
		refresh(now.Add(after))
		if _, _, ok := captain.regroup(now.Add(after)); !ok {
			t.Fatalf("湊錢 %v 還沒買到，應該在村裡等", after)
		}
	}
	refresh(now.Add(2*rallyStay + time.Second))
	if _, _, ok := captain.regroup(now.Add(2*rallyStay + time.Second)); ok {
		t.Error("等太久了，先出發")
	}
}

// 一個人不敢走的路，整隊一起走就不怕：路上的怪大家打得贏。
func TestSquadDaresTheRoad(t *testing.T) {
	captain, now := onDuty(t)
	lake := point{33140, 33500} // 銀騎士村南邊的湖，有蛇女、蟹人與龍龜
	captain.crowd = 0
	alone := captain.perils(4, rally.at, lake)
	captain.crowd = 4
	together := captain.perils(4, rally.at, lake)
	if alone <= mostPeril || together > alone/2 || together > mostPeril {
		t.Errorf("一個人走的危險 %.1f 應該超過 %d，五個人一起走 %.1f 應該敢去", alone, mostPeril, together)
	}
	captain.report(now)
}

// 走在前面的人受的傷最多。隊長的水喝完、隊員還有一整袋時換人帶頭，袋子裡的水不能給別人，換人才用得到。
func TestTakesTurnsInFront(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	captain.give(t, 905, ivoryWaterID, 40, " (40)")
	archer.give(t, 906, ivoryWaterID, 90, " (90)")
	enlist := func(after time.Duration) {
		at := now.Add(after)
		for _, b := range []*companion{captain, archer} {
			b.report(at)
		}
		for _, b := range []*companion{captain, archer} {
			b.nextEnlist = time.Time{}
			b.march(at)
		}
	}
	enlist(0)
	enlist(time.Second)
	if archer.captain != captain.charName {
		t.Fatalf("隊長還有水，應該由騎士帶頭，卻是 %q", archer.captain)
	}
	captain.bag[len(captain.bag)-1].count = frontDry - 1
	enlist(2 * time.Second)
	enlist(3 * time.Second)
	if captain.captain != archer.charName || archer.captain != "" {
		t.Errorf("隊長快沒水了，應該換隊員帶頭：騎士跟著 %q，妖精跟著 %q", captain.captain, archer.captain)
	}
	captain.bag[len(captain.bag)-1].count = frontWater
	enlist(4 * time.Second)
	enlist(5 * time.Second)
	if archer.captain != captain.charName {
		t.Errorf("騎士補好水了，應該換他帶頭，妖精卻跟著 %q", archer.captain)
	}
}

// 拿弓的隊長不會靠近怪物，隊員不用等，他一動手就幫忙。
func TestHelpsArcherCaptain(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	captain.give(t, 905, ivoryWaterID, 1, "")
	archer.give(t, 906, ivoryWaterID, 90, " (90)")
	for i := range 2 {
		at := now.Add(time.Duration(i) * time.Second)
		captain.report(at)
		archer.report(at)
		captain.nextEnlist, archer.nextEnlist = time.Time{}, time.Time{}
		archer.march(at)
		captain.march(at)
	}
	if captain.captain != archer.charName {
		t.Fatalf("應該由妖精帶頭，騎士卻跟著 %q", captain.captain)
	}
	far := point{archer.at.x + 7, archer.at.y}
	captain.wild(t, mobID, wolfID, far)
	archer.wild(t, mobID, wolfID, far)
	archer.engage(mobID, false)
	archer.report(now.Add(2 * time.Second))
	if id, _ := captain.orders(now.Add(2 * time.Second)); id != mobID {
		t.Error("妖精從遠處射箭，騎士應該上去幫忙")
	}
}

// 隊員的水喝完就自己回村裡補，不拖累整隊：遠的用卷軸，近的走過去。
func TestDryFollowerFetchesWater(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	captain.report(now)
	archer.report(now)
	archer.march(now)
	archer.give(t, 905, adenaID, 1800, "")
	archer.give(t, 906, ivoryHomeID, 3, " (3)")
	archer.at = point{rally.at.x + 60, rally.at.y}
	if archer.resupply(now) != nil {
		t.Error("村莊不遠，走過去就好，不要浪費卷軸")
	}
	m, _, ok := archer.planShopping(shopRange, now)
	if !ok || !sells(m.shop, healPotionID) {
		t.Error("水喝完了，應該自己去買")
	}
	archer.give(t, 907, healPotionID, 3, " (3)")
	if _, _, ok := archer.planShopping(shopRange, now); ok {
		t.Error("還有幾瓶水，跟著隊伍就好")
	}
	archer.bag = archer.bag[:len(archer.bag)-1]
	archer.at = point{33300, 33500}
	if pkt := archer.resupply(now.Add(2 * homeEvery)); pkt == nil || packet.NewReader(pkt.RawBytes()).ReadD() != 906 {
		t.Error("離村莊很遠，應該用象牙塔的卷軸回去")
	}
}

// 隊長沒水時，法師的魔力留著幫他補血：一次初級治癒術抵得過一瓶水。
func TestMageHealsDryCaptain(t *testing.T) {
	captain, mage := squadOf(t)
	now := time.Now()
	mage.class, mage.level = classWizard, 15
	mage.teach(1)
	mage.teach(4)
	mage.hp, mage.maxHP, mage.mp, mage.maxMP, mage.intel, mage.wis = 150, 150, 60, 160, 18, 17
	captain.hp, captain.maxHP = 160, 250 // 64%
	const knightID = 100001
	mage.actors[knightID] = actor{at: captain.at, player: true, name: captain.charName, hp: 64}
	attack := mage.crew.book.skills.Get(4)

	captain.give(t, 905, ivoryWaterID, 40, " (40)")
	captain.report(now)
	mage.report(now)
	mage.march(now)
	if mage.patient() != 0 || !mage.affordable(attack) {
		t.Error("隊長還有水，自己會喝，法師應該先打怪")
	}
	captain.bag[len(captain.bag)-1].count = 3
	captain.report(now)
	if mage.patient() != knightID {
		t.Error("隊長快沒水又受傷，應該幫他補血")
	}
	if mage.affordable(attack) {
		t.Error("魔力要留著補血，不要拿去打怪")
	}
}

// 要出發了才發現隊長水不多：還在村裡時就先換水多的人帶頭。
func TestSwapsCaptainBeforeLeaving(t *testing.T) {
	captain, archer := squadOf(t)
	now := time.Now()
	captain.give(t, 905, ivoryWaterID, frontDry+5, " (15)")
	archer.give(t, 906, ivoryWaterID, 90, " (90)")
	leader := func(at point) string {
		clear(captain.crew.squads)
		clear(captain.crew.bands)
		captain.captain, archer.captain = "", ""
		for i := range 3 {
			now = now.Add(time.Second)
			for _, b := range []*companion{captain, archer} {
				b.at, b.nextEnlist = at, time.Time{}
				b.report(now)
			}
			for _, b := range []*companion{archer, captain} {
				if i > 0 || b == archer { // 妖精先加入騎士的隊伍
					b.march(now)
				}
			}
		}
		if captain.captain != "" {
			return captain.captain
		}
		return captain.charName
	}
	if who := leader(point{rally.at.x + 150, rally.at.y}); who != captain.charName {
		t.Errorf("在野外還有水，不用換人，卻由 %q 帶頭", who)
	}
	if who := leader(rally.at); who != archer.charName {
		t.Errorf("出發前應該換水多的帶頭，卻由 %q 帶頭", who)
	}
}

// 隊長用卷軸帶大家回村了，自己還被怪物纏著打不贏：馬上跟著走，不要一個人撐到倒下。
func TestLeavesWithTheSquad(t *testing.T) {
	captain, follower := squadOf(t)
	now := time.Now()
	far := point{rally.at.x + 180, rally.at.y + 60}
	for _, b := range []*companion{captain, follower} {
		b.at = far
		b.report(now)
	}
	follower.march(now)
	follower.give(t, 905, ivoryHomeID, 3, " (3)")
	follower.give(t, 906, ivoryWaterID, 50, " (50)")
	crab := follower.crew.book.grounds[slices.IndexFunc(follower.crew.book.grounds, func(g ground) bool { return g.foe.Name == "蟹人" })].foe
	for i := range int32(3) {
		follower.wild(t, mobID+i, crab.NpcID, point{far.x + 1, far.y + i})
		follower.observe(attackPacket(mobID+i, follower.id))
	}
	if follower.deserted(now) {
		t.Fatal("隊長就在旁邊，不算落單")
	}
	captain.at = rally.at
	captain.report(now)
	if !follower.deserted(now) || !follower.losing(now) {
		t.Fatalf("大家都走了：落單 %v，打不贏 %v", follower.deserted(now), follower.losing(now))
	}
	pkt, _, ok := follower.flee(now)
	if !ok || pkt == nil {
		t.Fatal("應該馬上用卷軸回村")
	}
	if r := packet.NewReader(pkt.RawBytes()); r.Opcode() != packet.C_OPCODE_USE_ITEM || r.ReadD() != 905 {
		t.Error("應該用傳送回家的卷軸")
	}
}

// 剛逃過一次又被追上，血快沒了的時候還是要逃，不能等冷卻時間過去。
func TestFleesAgainWhenAlmostDead(t *testing.T) {
	b := fighter(t, 5, 60)
	now := time.Now()
	b.wild(t, mobID, wolfID, point{32678, 32843})
	b.observe(attackPacket(mobID, b.id))
	b.give(t, 901, homeScrollID, 1, "")
	b.nextFlee = now.Add(fleeFor)
	b.hp = 40
	if _, _, ok := b.flee(now); ok {
		t.Error("剛逃過，血還夠，先不用再逃")
	}
	b.hp = 15
	if pkt, _, ok := b.flee(now); !ok || pkt == nil {
		t.Error("血快沒了，應該馬上用卷軸脫身")
	}
}

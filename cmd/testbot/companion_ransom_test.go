package main

import (
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// pennedLord 是倒下後在歐姆地監的村莊重生的城主，沒有錢也沒有水。
func pennedLord(t *testing.T, now time.Time) *companion {
	t.Helper()
	lord := army(t, "甲盟", 32, 2)[0]
	lord.keep, lord.nextAudit = diad, now.Add(-time.Second)
	lord.entered, lord.veteran, lord.con = true, true, 18
	lord.mapID, lord.at, lord.hp, lord.maxHP = oumMap, point{32818, 32805}, 78, 371
	lord.lose(901) // army 給的水
	if !lord.penned() {
		t.Fatal("這樣就是困住了")
	}
	return lord
}

// 困在歐姆地監的村莊、沒有錢的人，賣掉卷軸湊到傳送費就離開，不要走出村莊倒下。
func TestSellsScrollsToLeaveOum(t *testing.T) {
	now := time.Now()
	lord := pennedLord(t, now)
	lord.give(t, 940, 40100, 41, " (41)") // 瞬間移動卷軸，一張收 38 元
	lord.give(t, 941, reviveScrollID, 1, "")
	if _, _, ok := lord.ransom(now); !ok || lord.store.shop == nil || lord.store.mapID != oumMap {
		t.Fatalf("要去找村裡的雜貨商，卻是 %q", lord.trip.why)
	}
	keeper := lord.store
	lord.at = point{keeper.at.x + 1, keeper.at.y}
	lord.seeMerchant(t, keeper.at)
	for _, id := range []int32{940, 941} {
		pkt, _, ok := lord.ransom(now)
		if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_BUY_SELL {
			t.Fatalf("要賣掉 %d", id)
		}
		lord.lose(id)
	}
	lord.give(t, 942, adenaID, 2108, " (2108)")
	lord.ransom(now) // 賣完了，離開商店
	if _, _, ok := lord.ransom(now); !ok || lord.trip.why != whyRansom || lord.trip.legs[0].stepped() || !lord.sheltered(lord.trip.legs[0]) {
		t.Fatalf("要請傳送師送走，卻是 %q %v", lord.trip.why, lord.trip.legs)
	}
	if lord.auditing() {
		t.Error("先離開再說，不要走回城")
	}
	to := lord.trip.legs[0]
	lord.mapID, lord.at = to.toMap, to.to
	if _, _, ok := lord.ransom(now); ok || lord.penned() {
		t.Error("出來了就照平常的做")
	}
}

// 城主把稅金存進歐姆地監村莊裡的倉庫時，留一點當旅費。
func TestLordKeepsFareWhenBanking(t *testing.T) {
	zeus, _, _, _, now := temple(t)
	zeus.onTerrain(t)
	zeus.crew.war.crown(diad, templeName, time.Time{})
	zeus.keep, zeus.mapID, zeus.at, zeus.levy = diad, oumMap, zeus.oumVault(t), 100_000
	zeus.holds(t, 100_000)
	pkt, _, _ := zeus.bank(now)
	if _, _, _, qty := zeus.opens(t, pkt, 200); qty != 100_000-oumPurse {
		t.Fatalf("要留 %d 元，卻存了 %d", oumPurse, qty)
	}
	zeus.holds(t, oumPurse)
	if _, _, ok := zeus.bank(now); ok || zeus.levy != 0 || !zeus.openedAt.IsZero() {
		t.Errorf("存好了要讓別人用倉庫，卻還有 %d 要存", zeus.levy)
	}
	if zeus.penned() {
		t.Error("留了旅費就不會困住")
	}
}

// oumVault 是歐姆地監村莊的倉庫管理員旁邊，並讓他出現在畫面上。
func (b *companion) oumVault(t *testing.T) point {
	t.Helper()
	for _, s := range b.crew.book.helpers[vaultKeeper] {
		if s.mapID == oumMap {
			b.actors[900] = actor{at: s.at, name: s.nameID}
			return point{s.at.x + 1, s.at.y + 1}
		}
	}
	t.Fatal("那裡應該有倉庫")
	return point{}
}

// 已經把錢全部存進去、又沒有東西可以賣的人，向血盟倉庫領旅費。
func TestBorrowsFareFromVault(t *testing.T) {
	zeus, _, _, _, now := temple(t)
	zeus.onTerrain(t)
	for _, it := range slices.Clone(zeus.bag) {
		if !it.equipped {
			zeus.lose(it.id)
		}
	}
	zeus.mode, zeus.mapID, zeus.at, zeus.levy = modeFree, oumMap, zeus.oumVault(t), 17_000_000
	zeus.holds(t, 103)
	zeus.crew.fund.see(templeName, 1_000_000)
	if !zeus.penned() {
		t.Fatal("這樣就是困住了")
	}
	pkt, _, _ := zeus.ransom(now)
	if kind, _, _, qty := zeus.opens(t, pkt, 1_000_000); kind != vaultTake || qty != oumPurse {
		t.Fatalf("要領 %d 元，卻是 %d：%d", oumPurse, kind, qty)
	}
	zeus.holds(t, 103-vaultFee+oumPurse)
	if _, _, ok := zeus.ransom(now); ok || zeus.penned() || zeus.advance || zeus.draw != 0 || zeus.levy != 0 || !zeus.openedAt.IsZero() {
		t.Error("領到了就照平常的方式離開")
	}
}

// 只付得起送到野外的，先養好血再走。
func TestHealsBeforeLeavingForTheWild(t *testing.T) {
	now := time.Now()
	lord := pennedLord(t, now)
	lord.give(t, 942, adenaID, 500, " (500)")
	if _, _, ok := lord.ransom(now); !ok || lord.trip.why == whyRansom {
		t.Error("血只剩兩成，先在村裡養血")
	}
	lord.hp = lord.maxHP
	if _, _, ok := lord.ransom(now); !ok || lord.trip.why != whyRansom {
		t.Error("血養好了就走")
	}
}

// 沒有東西可以賣時，血盟裡有人會呼喚盟友就等他；沒有的照舊養血。
func TestPennedWithNothingToSell(t *testing.T) {
	now := time.Now()
	lord := pennedLord(t, now)
	if _, _, ok := lord.ransom(now); ok {
		t.Error("沒有人會叫他，不用等")
	}
	lord.crew.hails.attend(lord.clan, now)
	if _, _, ok := lord.ransom(now); !ok || lord.stayed != now {
		t.Error("要在村裡等王族叫他")
	}
}

// 沒有困住的人不會把卷軸賣掉。
func TestKeepsScrollsWhenNotPenned(t *testing.T) {
	now := time.Now()
	for name, change := range map[string]func(*companion){
		"有水":     func(b *companion) { b.give(t, 950, healPotionID, 40, " (40)") },
		"有錢":     func(b *companion) { b.give(t, 950, adenaID, 300000, " (300000)") },
		"正在攻城":   func(b *companion) { b.sieging = true },
		"在大陸的村莊": func(b *companion) { b.mapID, b.at = rally.mapID, rally.at },
	} {
		t.Run(name, func(t *testing.T) {
			lord := pennedLord(t, now)
			lord.give(t, 940, 40100, 41, " (41)")
			scroll := lord.bag[len(lord.bag)-1]
			if change(lord); lord.penned() || lord.excess(scroll) != 0 {
				t.Errorf("困住 %v，要賣 %d 張", lord.penned(), lord.excess(scroll))
			}
		})
	}
}

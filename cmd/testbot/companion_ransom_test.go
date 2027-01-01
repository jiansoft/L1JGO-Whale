package main

import (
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

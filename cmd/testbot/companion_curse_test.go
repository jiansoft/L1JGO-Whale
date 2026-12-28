package main

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

const (
	cursedMail = 220122 // 受詛咒的鱗甲
	plainMail  = 20122  // 鱗甲
)

// tint 是伺服器更新一件道具祝福狀態的封包。
func tint(id int32, bless byte) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ITEMCOLOR)
	w.WriteD(id)
	w.WriteC(bless)
	return w.RawBytes()
}

func notice(code uint16) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_MESSAGE_CODE)
	w.WriteH(code)
	w.WriteC(0)
	return w.RawBytes()
}

// 穿上去才發現受了詛咒的裝備脫不下來，更好的換不上：買一張解除咀咒的卷軸用掉，再換一次。
func TestLiftsTheCurseOnWornGear(t *testing.T) {
	const worn, scroll = 901, 910
	for name, find := range map[string]func(b *companion){
		"看得出來":     func(b *companion) { b.observe(tint(worn, cursedBless)) },
		"封印的也算":    func(b *companion) { b.observe(tint(worn, sealedBless+cursedBless)) },
		"換不下來才知道":  func(b *companion) { b.observe(notice(cursedNotice)) },
		"盾牌受了詛咒":   func(b *companion) { b.observe(notice(cursedShield)) },
		"雙手武器受了詛咒": func(b *companion) { b.observe(notice(cursedWeapon)) },
	} {
		t.Run(name, func(t *testing.T) {
			b := trainee(t, classKnight, 20)
			now := time.Now()
			b.give(t, worn, plainMail, 1, " ($117)")
			b.observe(tint(worn, unknownBless))
			if b.hexed() || b.wanted(uncurseID, nil) != 0 {
				t.Fatal("還沒鑑定，看不出受了詛咒")
			}
			find(b)
			if !b.hexed() || b.wanted(uncurseID, nil) != 1 {
				t.Fatal("脫不下來，應該去買一張解除的卷軸")
			}
			if b.uncurse(now) != nil {
				t.Error("還沒有卷軸")
			}
			b.give(t, scroll, uncurseID, 1, "")
			b.tried[777] = now.Add(time.Hour)
			if got := used(b.uncurse(now)); got != scroll {
				t.Fatalf("應該用解除咀咒的卷軸，卻用了 %d", got)
			}
			if len(b.tried) != 0 {
				t.Error("解除之後，剛才換不上的裝備要馬上再試")
			}
			b.observe(tint(worn, cursedBless))
			if b.uncurse(now.Add(time.Second)) != nil {
				t.Error("剛用過，等伺服器更新，不要連著用")
			}
			b.observe(tint(worn, 1))
			if b.hexed() || b.uncurse(now.Add(2*uncurseFor)) != nil {
				t.Error("已經解除了，不用再用")
			}
		})
	}
}

// 穿著還沒鑑定的裝備時，身上有卷軸就先解除一次；同一件只試一次，換了別件再試。
func TestLiftsAnUnknownCurseOnce(t *testing.T) {
	const worn, scroll = 901, 910
	b, now := trainee(t, classKnight, 20), time.Now()
	b.give(t, worn, plainMail, 1, " ($117)")
	b.give(t, scroll, uncurseID, 3, " (3)")
	if b.uncurse(now) != nil {
		t.Error("看得出來是普通的，不用解除")
	}
	b.observe(tint(worn, unknownBless))
	if got := used(b.uncurse(now)); got != scroll {
		t.Fatalf("說不定受了詛咒，先解除一次，卻用了 %d", got)
	}
	if now = now.Add(uncurseFor); b.uncurse(now) != nil {
		t.Error("解除過了，不要再用一張")
	}
	b.lose(worn)
	b.give(t, worn+1, plainMail, 1, " ($117)")
	b.observe(tint(worn+1, sealedBless+unknownBless))
	if got := used(b.uncurse(now)); got != scroll {
		t.Errorf("換了一件，再解除一次，卻用了 %d", got)
	}
	b.lose(worn + 1)
	b.give(t, worn+2, plainMail, 1, "")
	b.observe(tint(worn+2, unknownBless))
	if b.uncurse(now.Add(uncurseFor)) != nil {
		t.Error("還沒穿上的不用解除")
	}
}

// 決策的時候真的會用到，不是只有單獨呼叫才會。
func TestLiftsTheCurseWhenIdle(t *testing.T) {
	b := trainee(t, classKnight, 20)
	b.food = foodFull
	b.give(t, 901, plainMail, 1, " ($117)")
	b.give(t, 910, uncurseID, 1, "")
	b.weapon, b.jinxed = 1, true
	if got := used(b.takeCare(time.Now())); got != 910 {
		t.Errorf("應該用解除咀咒的卷軸，卻用了 %d", got)
	}
}

// 打到的裝備先鑑定再穿：普通的馬上穿上，受詛咒的留著賣掉；沒有鑑定卷軸時照舊直接穿。
func TestAppraisesBeforeWearing(t *testing.T) {
	const mail, scroll = 901, 910
	now := time.Now()
	found := func() *companion {
		b := trainee(t, classKnight, 20)
		b.give(t, mail, plainMail, 1, "")
		b.observe(tint(mail, unknownBless))
		return b
	}
	if got := used(found().wear(now)); got != mail {
		t.Errorf("沒有鑑定卷軸，直接穿，卻用了 %d", got)
	}
	for _, id := range []int32{identifyID, appraiseID} {
		b := found()
		b.give(t, scroll, id, 1, "")
		if b.useless(b.bag[1]) {
			t.Errorf("鑑定卷軸 %d 用得到，不要丟掉", id)
		}
		pkt := b.wear(now)
		if used(pkt) != scroll {
			t.Fatalf("應該先鑑定，卻用了 %d", used(pkt))
		}
		if r := packet.NewReader(pkt.RawBytes()); r.ReadD() != scroll || r.ReadD() != mail {
			t.Error("要指定鑑定哪一件")
		}
		if b.wear(now) != nil {
			t.Error("伺服器還沒回答，不要再用一張")
		}
		b.observe(tint(mail, cursedBless))
		if b.bag[0].info.ItemID != cursedMail || b.wear(now.Add(appraiseFor+time.Second)) != nil || !b.useless(b.bag[0]) {
			t.Errorf("受詛咒的 %d 不能穿，拿去賣掉", b.bag[0].info.ItemID)
		}
		if b.hexed() {
			t.Error("沒有穿在身上的，不用解除詛咒")
		}
		b.observe(tint(mail, 1))
		if got := used(b.wear(now.Add(appraiseFor + time.Second))); got != mail {
			t.Errorf("普通的可以穿，卻用了 %d", got)
		}
	}
	b := trainee(t, classKnight, 20)
	b.give(t, 1, adenaID, appraiseGold, "")
	if n := b.wanted(appraiseID, nil); n != 2 {
		t.Errorf("有錢時隨身帶兩張鑑定卷軸，卻要買 %d 張", n)
	}
	b.give(t, 2, identifyID, 1, "")
	if n := b.wanted(appraiseID, nil); n != 0 {
		t.Errorf("已經有新手給的，不用買 %d 張", n)
	}
	b.recolor(12345, 1) // 不在身上的道具，不要出錯
}

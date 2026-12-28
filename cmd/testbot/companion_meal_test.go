package main

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

func fed(food int32) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(eventFood)
	w.WriteC(byte(food))
	return w.RawBytes()
}

// 飽食度倒下後只剩四十，不會自己增加：到商人那裡把肉買齊，一口一口吃到滿。
func TestEatsUntilFull(t *testing.T) {
	const meat = 910
	b := trainee(t, classKnight, 20)
	now := time.Now()
	if b.hungry() {
		t.Error("還不知道飽食度時，當作吃飽了")
	}
	b.observe(fed(40))
	info := b.crew.book.items.Get(meatID)
	if n := b.wanted(meatID, nil); n != 19 || n*filling(info) < foodFull-40 {
		t.Fatalf("從 40 吃到滿要 19 塊肉，卻要買 %d 塊", n)
	}
	if !vital(meatID) {
		t.Error("一塊才一元，存錢時也要買")
	}
	b.give(t, 911, meatID, 9, " (9)")
	if n := b.wanted(meatID, nil); n != 10 {
		t.Errorf("背包裡已經有 9 塊，再買 10 塊就夠，卻要買 %d 塊", n)
	}
	b.lose(911)
	b.give(t, meat, meatID, 19, " (19)")
	if b.useless(b.bag[0]) {
		t.Error("還沒吃飽，肉不是雜物")
	}
	bites := 0
	for at := now; b.hungry() && bites < 30; at = at.Add(biteEvery) {
		if got := used(b.eat(at)); got != meat {
			t.Fatalf("第 %d 口：應該吃肉，卻用了 %d", bites+1, got)
		}
		bites++
		b.observe(fed(min(b.food+10, foodFull)))
		if b.eat(at.Add(biteEvery/2)) != nil {
			t.Fatal("一口一口吃，不要一次吃很多")
		}
	}
	if bites != 19 || b.eat(now.Add(time.Hour)) != nil || b.wanted(meatID, nil) != 0 {
		t.Errorf("吃了 %d 口，吃飽了就不用再吃、再買", bites)
	}
	if !b.useless(b.bag[0]) {
		t.Error("吃飽之後，剩下的肉就用不到了")
	}
}

// 決策時真的會吃；有怪物在打自己、正在逃跑、替主人買的，或吃了沒有用的都不吃。
func TestWhenToEat(t *testing.T) {
	const meat = 910
	hungry := func() *companion {
		b := trainee(t, classKnight, 20)
		b.weapon = 1
		b.observe(fed(40))
		b.give(t, meat, meatID, 5, " (5)")
		return b
	}
	now := time.Now()
	if got := used(hungry().takeCare(now)); got != meat {
		t.Errorf("肚子餓又沒有事，應該吃肉，卻用了 %d", got)
	}
	b := hungry()
	b.actors[500], b.foes[500] = actor{monster: true, at: b.at.step(2)}, foe{seen: now, mine: true}
	if b.eat(now) != nil {
		t.Error("怪物正在打自己，先打完再吃")
	}
	b = hungry()
	b.fleeUntil = now.Add(time.Second)
	if b.eat(now) != nil {
		t.Error("正在逃跑，不要停下來吃")
	}
	b = hungry()
	b.errand.item = meatID
	if b.eat(now) != nil {
		t.Error("替主人買的不能吃掉")
	}
	b = hungry()
	b.eat(now)
	if b.eat(now.Add(2*time.Second)) != nil {
		t.Error("吃了卻沒有變飽，不要一直吃")
	}
	if b.eat(now.Add(pickyFor+time.Second)) == nil {
		t.Error("隔一陣子再試一次")
	}
}

// 買肉不能重到超過負重的一半，不然連自然回血都沒有了，吃了也沒用。
func TestMeatDoesNotWeighTooMuch(t *testing.T) {
	b := trainee(t, classKnight, 20)
	b.str, b.con = 18, 16
	b.observe(fed(40))
	b.load = loadNoRegen - 5
	n, info := b.wanted(meatID, nil), b.crew.book.items.Get(meatID)
	if n == 0 || n >= 19 || int32(b.load)+b.loadOf(n*info.Weight/1000) >= loadNoRegen {
		t.Errorf("負重 %d 時買 %d 塊肉", b.load, n)
	}
	b.load = loadNoRegen
	if n := b.wanted(meatID, nil); n != 0 {
		t.Errorf("已經太重了，不要再買 %d 塊", n)
	}
	if filling(nil) != 0 || filling(b.crew.book.items.Get(healPotionID)) != 0 {
		t.Error("不是食物的不會飽")
	}
}

// 登入時的狀態封包也帶著飽食度。
func TestStatusCarriesFood(t *testing.T) {
	b := trainee(t, classKnight, 20)
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_STATUS)
	w.WriteD(1)
	w.WriteC(20)
	w.WriteD(1000)
	for range 6 {
		w.WriteC(10)
	}
	for range 4 {
		w.WriteD(100)
	}
	w.WriteC(0)
	w.WriteD(0)
	w.WriteC(77)
	w.WriteC(50)
	b.observe(w.RawBytes())
	if b.food != 77 || b.load != 50 {
		t.Errorf("飽食度 %d、負重 %d", b.food, b.load)
	}
}

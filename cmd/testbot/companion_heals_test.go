package main

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/itemcalc"
)

// 怪物掉的體力恢復劑與果汁都要認得，補的血也要和伺服器差不多。
func TestKnowsEveryCommonHeal(t *testing.T) {
	b := growingCompanion(t, classKnight, 50)
	for _, id := range []int32{healPotionID, strongPotionID, 40012, 40019, 40020, 40021, 40022, 40023, 40024, 40026, 40027, 40028} {
		name, want := b.crew.book.items.Get(id).Name, itemcalc.PotionFor(int(id)).Amount
		if got := int(potionPower(name + " (3)")); got < want*2/3 || got > want*3/2 {
			t.Errorf("%s 實際補 %d，卻當成 %d", name, want, got)
		}
	}
	if b.crew.book.items.Get(hastePotionID) == nil || potionPower(b.crew.book.items.Get(hastePotionID).Name) != 0 {
		t.Error("加速藥水不會補血")
	}
}

// 只剩體力恢復劑時也會喝，也算在水裡。
func TestDrinksCondensedHeals(t *testing.T) {
	b := growingCompanion(t, classKnight, 50)
	b.hp, b.maxHP = 200, 1000
	b.give(t, 77, 40020, 8, " (8)")
	if b.potions() != 8 {
		t.Errorf("應該算有 8 瓶水，卻是 %d", b.potions())
	}
	if b.drink(time.Now()) == nil {
		t.Error("血剩兩成，應該要喝")
	}
}

// 太重不能回魔時，多的加速藥水要丟。
func TestDropsExtraHastesWhenTooHeavy(t *testing.T) {
	b := growingCompanion(t, classIllusionist, 60)
	b.give(t, 78, hastePotionID, 38, " (38)")
	b.load = loadNoRegen
	if n := b.surplus(b.bag[len(b.bag)-1]); n != 38-hastesMost {
		t.Errorf("應該丟 %d 瓶，卻是 %d", 38-hastesMost, n)
	}
}

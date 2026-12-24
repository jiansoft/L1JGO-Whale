package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// openBox 用正式流程打開背包裡的寶箱。
func (w *fullWorld) openBox(p *world.PlayerInfo, item *world.InvItem) {
	w.deps.ItemUse.OpenTreasureBox(p.Session, p, item, w.deps.Items.Get(item.ItemID), w.deps.TreasureBoxes.Get(item.ItemID))
	w.drain()
}

// TestEveryTreasureBoxOpens 每種寶箱都能打開並拿到內容物。
func TestEveryTreasureBoxOpens(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for id, box := range w.deps.TreasureBoxes.All() {
		resetPlayer(p, 0)
		p.Str, p.Con = 100, 100
		p.Lawful = 32767 // 致命寶箱會死人，正義值全滿才不會把獎勵掉在地上
		if class, ok := boxClass[id]; ok {
			p.ClassType = class
		}
		item := give(t, w.deps, p, id, 1)
		item.ChargeCount = 30
		w.openBox(p, item)
		got := 0
		for _, it := range box.Items {
			if it.ItemID != id && countOf(p, it.ItemID) >= it.Count {
				got++
			}
		}
		if got == 0 || !box.Random && got != len(box.Items) {
			t.Errorf("寶箱 %d（隨機=%v）只拿到 %d/%d 項", id, box.Random, got, len(box.Items))
		}
		if p.Dead != deadlyBoxes[id] {
			t.Errorf("寶箱 %d：死亡=%v", id, p.Dead)
		}
		p.Dead = false
	}
}

func TestTreasureBoxCooldownAndCharges(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.Str, p.Con = 100, 100

	bag := give(t, w.deps, p, chargedBox, 1)
	bag.ChargeCount = 2
	w.openBox(p, bag)
	size := p.Inv.Size()
	if bag.ChargeCount != 1 || size < 2 || p.Inv.FindByObjectID(bag.ObjectID) == nil {
		t.Fatalf("次數=%d 背包=%d", bag.ChargeCount, size)
	}
	w.openBox(p, bag)
	if bag.ChargeCount != 1 {
		t.Fatal("冷卻中不可再開")
	}
	bag.LastUsedAt = time.Now().Unix() - 86400
	w.openBox(p, bag)
	if p.Inv.FindByObjectID(bag.ObjectID) != nil {
		t.Fatal("次數用完應消失")
	}

	daily := give(t, w.deps, p, 41312, 1)
	w.openBox(p, daily)
	if p.Inv.FindByObjectID(daily.ObjectID) == nil || daily.LastUsedAt == 0 {
		t.Fatal("每日寶箱打開後應保留並開始冷卻")
	}
}

func TestTreasureBoxRefusals(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")

	// 靈魂水晶（白）限妖精
	resetPlayer(p, 1)
	crystal := give(t, w.deps, p, 40576, 1)
	w.openBox(p, crystal)
	if p.Inv.FindByObjectID(crystal.ObjectID) == nil || p.Dead {
		t.Fatal("職業不符不可打開")
	}

	for _, random := range []bool{false, true} {
		resetPlayer(p, 1)
		item := give(t, w.deps, p, 40570, 1)
		box := &data.TreasureBox{BoxID: 40570, Random: random, Items: []data.TreasureItem{{ItemID: 40308, Count: 1, Chance: 999999}, {ItemID: 4, Count: 500, Chance: 1}}}
		w.deps.ItemUse.OpenTreasureBox(p.Session, p, item, w.deps.Items.Get(40570), box)
		w.drain()
		if p.Inv.FindByObjectID(item.ObjectID) == nil || countOf(p, 40308) != 0 {
			t.Fatalf("隨機=%v：放不下時應保留寶箱", random)
		}
	}
}

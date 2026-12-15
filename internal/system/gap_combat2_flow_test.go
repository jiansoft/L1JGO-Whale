package system

// 復活血量、交易 WAL 失敗、回魔邊界、NPC 狀態到期與 GM 發放道具。

import (
	"testing"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

func TestResurrectAlwaysLeavesValidVitals(t *testing.T) {
	w := newFullWorld(t)
	caster, target := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	for skillID := int32(1); skillID < 300; skillID++ {
		skill := w.deps.Skills.Get(skillID)
		if skill == nil || w.deps.Scripting.GetResurrectEffect(int(skillID)) == nil && skillID != 1 {
			continue
		}
		for _, level := range []int16{0, 50, 9000} {
			caster.Level, target.Level = level, level
			target.Dead, target.HP, target.MP, target.MaxHP, target.MaxMP = true, 0, 9999, 500, 100
			w.skill.resurrectPlayer(target, caster, skill)
			if target.Dead || target.HP < 1 || target.HP > target.MaxHP || target.MP > target.MaxMP {
				t.Fatalf("技能 %d 等級 %d：HP=%d MP=%d", skillID, level, target.HP, target.MP)
			}
		}
		w.drain()
	}
}

// WAL 寫入失敗時交易取消，道具與金幣留在原主。
func TestTradeCancelledWhenWALFails(t *testing.T) {
	w := newFullWorld(t)
	a, b := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	w.deps.WALRepo = persist.NewWALRepo(closedDB(t))
	s := NewTradeSystem(w.deps)
	potion := give(t, w.deps, a, 40010, 5)
	give(t, w.deps, a, world.AdenaItemID, 1000)
	s.InitiateTrade(a.Session, a, b)
	s.AddItem(a.Session, a, potion.ObjectID, 3)
	s.AddItem(a.Session, a, a.Inv.FindByItemID(world.AdenaItemID).ObjectID, 400)
	s.Accept(a.Session, a)
	s.Accept(b.Session, b)
	if total(a, 40010) != 5 || total(a, world.AdenaItemID) != 1000 || total(b, 40010) != 0 || total(b, world.AdenaItemID) != 0 {
		t.Fatalf("甲=%d/%d 乙=%d/%d", total(a, 40010), total(a, world.AdenaItemID), total(b, 40010), total(b, world.AdenaItemID))
	}
}

func TestMPRegenStaysInRange(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	s := NewRegenSystem(w.deps.World, w.deps.Scripting, w.deps.Houses, w.deps.Config)
	p.MaxMP, p.Food, p.Wis = 100, 100, 18
	for _, c := range []struct {
		mp      int32
		mpr     int16
		barrier bool
		want    func(int32) bool
	}{
		{10, 0, true, func(mp int32) bool { return mp == 10 }},
		{99, 50, false, func(mp int32) bool { return mp == 100 }},
		{100, 50, false, func(mp int32) bool { return mp == 100 }},
		{5, -200, false, func(mp int32) bool { return mp >= 0 && mp <= 5 }},
	} {
		p.MP, p.MPR, p.AbsoluteBarrier = c.mp, c.mpr, c.barrier
		s.tickMPRegen(p)
		if !c.want(p.MP) {
			t.Fatalf("MP=%d MPR=%d → %d", c.mp, c.mpr, p.MP)
		}
	}
}

func TestNpcDebuffExpiryRestoresFlags(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	npc := w.npc(t, 45005, p.X+1, p.Y)
	for _, skillID := range []int32{62, 66, 103, 20, 40, 29, 76, 152, 80, 22, 30, 11, 33, 4000, 4001, 50, 157, 87} {
		npc.Sleeped, npc.Paralyzed, npc.PoisonDmgAmt = true, true, 5
		removeNpcDebuffEffect(npc, skillID, w.deps.World)
		switch skillID {
		case 62, 66, 103:
			if npc.Sleeped {
				t.Fatalf("%d 應解除睡眠", skillID)
			}
		case 80, 22, 30, 4001:
			if npc.Paralyzed {
				t.Fatalf("%d 應解除麻痺", skillID)
			}
		case 11:
			if npc.PoisonDmgAmt != 0 {
				t.Fatal("毒傷應清除")
			}
		}
		w.drain()
	}
	npc.Paralyzed = false
	removeNpcDebuffEffect(npc, 11, w.deps.World)
}

// GM 發放：可堆疊合併、不可堆疊逐件，沒有 ItemCreate 時行為相同。
func TestGMGiveItemStacksAndSingles(t *testing.T) {
	for _, direct := range []bool{false, true} {
		w := newFullWorld(t)
		p := w.player(t, 1, "甲")
		s := NewGMCommandSystem(w.deps)
		if direct {
			w.deps.ItemCreate = nil
		}
		s.GiveItem(p.Session, p, 999999, 1, 0)
		s.GiveItem(p.Session, p, 40010, 0, 0)
		s.GiveItem(p.Session, p, 40010, 3, 0)
		s.GiveItem(p.Session, p, 40010, 2, 0)
		if total(p, 40010) != 5 {
			t.Fatalf("藥水=%d（direct=%v）", total(p, 40010), direct)
		}
		s.GiveItem(p.Session, p, 35, 2, 5)
		swords := 0
		for _, item := range p.Inv.Items {
			if item.ItemID == 35 && item.Count == 1 && item.EnchantLvl == 5 {
				swords++
			}
		}
		if swords != 2 {
			t.Fatalf("長劍=%d（direct=%v）", swords, direct)
		}
		s.GiveItem(p.Session, p, 35, 500, 0)
		if p.Inv.Size() > world.MaxInventorySize {
			t.Fatalf("背包超量=%d", p.Inv.Size())
		}
	}
}

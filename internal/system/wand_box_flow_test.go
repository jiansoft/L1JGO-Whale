package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

func TestWands(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	other := w.player(t, 2, "乙")
	w.deps.World.UpdatePosition(other.SessionID, p.X+2, p.Y, p.MapID, 0)
	iu := w.deps.ItemUse
	wand := func(id int32, charges int16) *world.InvItem {
		it := give(t, w.deps, p, id, 1)
		it.ChargeCount = charges
		return it
	}

	lightning := wand(40007, 5)
	mob := w.npc(t, 45005, p.X+1, p.Y)
	mob.Impl, mob.HP, mob.MaxHP = "L1Monster", 1000, 1000
	iu.UseWand(p.Session, p, lightning, mob.ID, 0, 0)
	if mob.HP >= 1000 || lightning.ChargeCount != 4 {
		t.Fatalf("閃電應打傷怪物並耗一次：HP=%d 次數=%d", mob.HP, lightning.ChargeCount)
	}
	mob.HP = 1
	iu.UseWand(p.Session, p, lightning, mob.ID, 0, 0)
	if !mob.Dead {
		t.Fatal("閃電應能打死怪物")
	}
	other.HP = 500
	iu.UseWand(p.Session, p, lightning, other.CharID, 0, 0)
	if other.HP >= 500 || other.HP < 1 {
		t.Fatalf("閃電打玩家：HP=%d", other.HP)
	}
	iu.UseWand(p.Session, p, lightning, 0, 0, 0) // 沒有目標仍耗一次
	if lightning.ChargeCount != 1 {
		t.Fatalf("次數=%d", lightning.ChargeCount)
	}
	lightning.ChargeCount = 0
	iu.UseWand(p.Session, p, lightning, mob.ID, 0, 0)
	if lightning.ChargeCount != 0 {
		t.Fatal("沒有次數時不能使用")
	}

	poly := wand(40008, 10)
	small := w.npc(t, 45005, p.X+1, p.Y+1)
	small.Level, small.MR = 1, 0
	gfx := small.GfxID
	for range 5 {
		iu.UseWand(p.Session, p, poly, small.ID, 0, 0)
	}
	if small.GfxID == gfx {
		t.Error("低等怪物應被變身")
	}
	big := w.npc(t, 45005, p.X-1, p.Y)
	big.Level = 60
	bigGfx := big.GfxID
	iu.UseWand(p.Session, p, poly, big.ID, 0, 0)
	if big.GfxID != bigGfx {
		t.Error("50 級以上的怪物不能變身")
	}
	iu.UseWand(p.Session, p, poly, other.CharID, 0, 0)
	if other.TempCharGfx != 0 {
		t.Error("不能把別的玩家變身")
	}
	iu.UseWand(p.Session, p, poly, p.CharID, 0, 0)
	if p.TempCharGfx == 0 {
		t.Error("應能把自己變身")
	}
	before := poly.ChargeCount
	p.MapID = 63
	iu.UseWand(p.Session, p, poly, p.CharID, 0, 0)
	p.MapID = sweepMap
	if poly.ChargeCount != before {
		t.Error("水中地圖不能使用")
	}

	create := wand(40006, 1)
	iu.UseWand(p.Session, p, create, 0, 0, 0)
	if p.Inv.FindByObjectID(create.ObjectID) != nil {
		t.Error("創造怪物魔杖次數用完應消失")
	}
	unknown := wand(40010, 1)
	iu.UseWand(p.Session, p, unknown, 0, 0, 0)
	w.drain()
}

func TestBoxRewardAndRevivalPotion(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")
	iu := w.deps.ItemUse.(*ItemUseSystem)

	iu.GiveBoxReward(p.Session, p, 999999999, 1, 1, -1, 0, false)
	iu.GiveBoxReward(p.Session, p, 40010, 3, 3, -1, 0, true)
	iu.GiveBoxReward(p.Session, p, 35, 1, 1, 0, 5, true)
	if total(p, 40010) != 3 {
		t.Fatalf("治癒藥水=%d", total(p, 40010))
	}
	var sword *world.InvItem
	for _, it := range p.Inv.Items {
		if it.ItemID == 35 {
			sword = it
		}
	}
	if sword == nil || sword.EnchantLvl != 5 || sword.Bless != 0 {
		t.Fatalf("開箱武器：%+v", sword)
	}
	if len(drainSkillTestPackets(other.Session)) == 0 {
		t.Error("全服公告應送給其他玩家")
	}

	// 沒有道具建立系統時的備援路徑
	w.deps.ItemCreate = nil
	iu.GiveBoxReward(p.Session, p, 40010, 0, 0, -1, 0, false)
	iu.GiveBoxReward(p.Session, p, 35, 1, 2, 1, 3, false)
	if total(p, 40010) != 4 {
		t.Fatalf("數量下限應為 1：%d", total(p, 40010))
	}

	// 返生藥水：等級回到 1，能力值與上限保留
	p.Level, p.HighLevel, p.Exp, p.BonusStats, p.Str = 99, 99, 999999, 5, 30
	potion := give(t, w.deps, p, revivalPotionID, 1)
	iu.UseConsumable(p.Session, p, potion, w.deps.Items.Get(revivalPotionID))
	if p.Level != 1 || p.HighLevel != 1 || p.Exp != 1 || p.BonusStats != 0 || p.Str != 30 {
		t.Fatalf("返生藥水後：等級=%d 最高=%d 經驗=%d 加點=%d 力量=%d", p.Level, p.HighLevel, p.Exp, p.BonusStats, p.Str)
	}
	w.drain()
}

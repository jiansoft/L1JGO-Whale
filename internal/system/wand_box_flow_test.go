package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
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
	if poly.ChargeCount != 4 {
		t.Errorf("變不了的怪物也會用掉一次，剩 %d 次", poly.ChargeCount)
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

// 楓木魔杖對別的玩家：盟友一定成功，其他人看等級差與魔防；戴變形控制戒指的人自己選（l1j-tw C_ItemUSe.polyAction）。
func TestPolyWandOnPlayers(t *testing.T) {
	w := newFullWorld(t)
	p, other := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	w.inField(t, p)
	w.deps.World.UpdatePosition(other.SessionID, p.X+2, p.Y, p.MapID, 0)
	for _, id := range shapeChangeRandomPolyIDs {
		if poly := w.deps.Polys.GetByID(id); poly == nil || !poly.IsMatchCause(data.PolyCauseMagic) {
			t.Errorf("外型 %d 變不了", id)
		}
	}
	wand := give(t, w.deps, p, 40008, 1)
	ring := &world.InvItem{ObjectID: 7001, ItemID: 20281, Equipped: true}
	for _, tt := range []struct {
		name        string
		level       int16
		clan        int32
		buff        int32
		ring, far   bool
		poly, picks bool
		self, them  uint16 // 施法者與目標各收到什麼訊息
		charge      int16
	}{
		{name: "等級差很多，一定成功", level: 1, poly: true, them: 241, charge: 1},
		{name: "對方等級高很多，一定失敗", level: 99, self: 79, charge: 1},
		{name: "盟友一定成功", level: 99, clan: 5, poly: true, them: 241, charge: 1},
		{name: "覺醒的龍騎士變不了", level: 1, buff: 185, self: 79, charge: 1},
		{name: "戴變形控制戒指的人自己選", level: 1, ring: true, picks: true, charge: 1},
		{name: "不在畫面內", level: 1, far: true, self: 79},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w.drain()
			p.Level, p.ClanID, wand.ChargeCount = 50, 5, 9
			other.Level, other.ClanID, other.MR, other.TempCharGfx, other.PendingPolySkill = tt.level, tt.clan, 0, 0, false
			other.ActiveBuffs = map[int32]*world.ActiveBuff{}
			if tt.buff != 0 {
				other.AddBuff(&world.ActiveBuff{SkillID: tt.buff, TicksLeft: 100})
			}
			other.Equip.Set(world.SlotRing1, nil)
			if tt.ring {
				other.Equip.Set(world.SlotRing1, ring)
			}
			x := p.X + 2
			if tt.far {
				x = p.X + 60
			}
			w.deps.World.UpdatePosition(other.SessionID, x, p.Y, p.MapID, 0)

			w.deps.ItemUse.UseWand(p.Session, p, wand, other.CharID, 0, 0)

			mine, theirs := drainSkillTestPackets(p.Session), drainSkillTestPackets(other.Session)
			if (other.TempCharGfx != 0) != tt.poly || other.PendingPolySkill != tt.picks {
				t.Errorf("變身 %d、自己選 %v", other.TempCharGfx, other.PendingPolySkill)
			}
			if tt.self != 0 && !hasServerMessage(mine, tt.self) || tt.them != 0 && !hasServerMessage(theirs, tt.them) {
				t.Errorf("缺少訊息：自己 %d、對方 %d", tt.self, tt.them)
			}
			if used := 9 - wand.ChargeCount; used != tt.charge {
				t.Errorf("用掉 %d 次，應該 %d 次", used, tt.charge)
			}
			if tt.poly {
				if b := other.ActiveBuffs[handler.SkillShapeChange]; b == nil || b.TicksLeft != 7200*5 {
					t.Errorf("變身時間應和變形術一樣，實際 %+v", b)
				}
			}
		})
	}
}

// 新拿到的魔杖次數隨機少 0～4 次，其他有次數的道具不變。
func TestFreshCharge(t *testing.T) {
	seen := map[int16]bool{}
	for range 500 {
		seen[handler.FreshCharge(&data.ItemInfo{ItemID: 40008, MaxChargeCount: 15})] = true
	}
	for n := int16(1); n <= 20; n++ {
		if seen[n] != (n >= 11 && n <= 15) {
			t.Errorf("次數 %d 出現 %v", n, seen[n])
		}
	}
	if n := handler.FreshCharge(&data.ItemInfo{ItemID: 40412, MaxChargeCount: 7}); n != 7 {
		t.Errorf("其他道具次數不變，實際 %d", n)
	}
}

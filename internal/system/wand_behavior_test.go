package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func lightningWandFixture(t *testing.T, intel int16, targetX int32, targetHP int32) (*ItemUseSystem, *world.PlayerInfo, *world.PlayerInfo, *world.InvItem) {
	t.Helper()
	ws := world.NewState()
	user := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 1, Session: newSkillTestSession(t, 1), CharID: 91030, Name: "wand_user",
		X: 100, Y: 100, MapID: 900, HP: 100, MaxHP: 100, Intel: intel,
	})
	target := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 2, Session: newSkillTestSession(t, 2), CharID: 91031, Name: "wand_target",
		X: targetX, Y: 100, MapID: 900, HP: targetHP, MaxHP: 100,
	})
	wand := &world.InvItem{ObjectID: 93030, ItemID: 40007, ChargeCount: 5}
	sys := NewItemUseSystem(&handler.Deps{World: ws, MapData: newSkillLOSTestMap(t), Log: zap.NewNop()})
	return sys, user, target, wand
}

// 烏木魔杖打得死玩家；絕對屏障、冰凍與大地屏障擋得住，但仍然用掉一次。
func TestLightningWandOnPlayer(t *testing.T) {
	d := newDuel(t)
	d.caster.Intel = 50
	wand := &world.InvItem{ObjectID: 93030, ItemID: 40007, ChargeCount: 9}
	use := func() {
		d.drain()
		d.deps.ItemUse.UseWand(d.caster.Session, d.caster, wand, d.target.CharID, 0, 0)
	}
	for _, skillID := range []int32{npcAbsoluteBarrierSkillID, npcIceLanceSkillID, npcEarthBindSkillID} {
		resetPlayer(d.target, 1)
		d.target.HP = 3
		d.target.AddBuff(activeBuff(skillID, 100))
		d.target.AbsoluteBarrier = skillID == npcAbsoluteBarrierSkillID
		charges := wand.ChargeCount
		if use(); d.target.HP != 3 || d.target.Dead || wand.ChargeCount != charges-1 {
			t.Errorf("狀態 %d：HP=%d 死亡=%v 次數=%d", skillID, d.target.HP, d.target.Dead, wand.ChargeCount)
		}
	}
	resetPlayer(d.target, 1)
	d.target.HP = 3
	if use(); !d.target.Dead || d.target.HP != 0 {
		t.Errorf("血量不夠時應該死亡：HP=%d", d.target.HP)
	}
}

func TestLightningWandMinimumDamage(t *testing.T) {
	// 智力很低時傷害下限是 1，不會變成補血
	sys, user, target, wand := lightningWandFixture(t, -20, 101, 50)
	sys.UseWand(user.Session, user, wand, target.CharID, int16(target.X), int16(target.Y))
	if target.HP != 49 {
		t.Fatalf("傷害下限 1：HP=%d", target.HP)
	}
}

func TestLightningWandBlockedByWallOnPlayerTarget(t *testing.T) {
	sys, user, target, wand := lightningWandFixture(t, 50, 103, 60)
	sys.UseWand(user.Session, user, wand, target.CharID, int16(target.X), int16(target.Y))
	if target.HP != 60 || wand.ChargeCount != 4 {
		t.Fatalf("隔牆打不到：HP=%d 次數=%d（仍要扣一次）", target.HP, wand.ChargeCount)
	}
}

func TestLightningWandIgnoresSelfAndDeadTargets(t *testing.T) {
	sys, user, target, wand := lightningWandFixture(t, 50, 101, 60)
	sys.UseWand(user.Session, user, wand, user.CharID, int16(user.X), int16(user.Y))
	target.Dead = true
	sys.UseWand(user.Session, user, wand, target.CharID, int16(target.X), int16(target.Y))
	if user.HP != 100 || target.HP != 60 || wand.ChargeCount != 3 {
		t.Fatalf("自己與死亡目標都不受傷：%d/%d 次數=%d", user.HP, target.HP, wand.ChargeCount)
	}
}

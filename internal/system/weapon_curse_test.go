package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// until 重複做到 done 成立為止；這些效果的機率最低只有百分之二。
func until(t *testing.T, what string, try func() (done bool)) {
	t.Helper()
	for range 20000 {
		if try() {
			return
		}
	}
	t.Fatalf("試了很多次都沒有發生：%s", what)
}

func TestDiceDagger(t *testing.T) {
	d := newDuel(t)
	mob := d.npc(t, 45005, duelX+2, duelY)
	nearby := []*world.PlayerInfo{d.caster, d.target}
	hit := func(strike func() int32) (damage int32) {
		t.Helper()
		resetPlayer(d.caster, 1)
		wield(t, d.deps, d.caster, weaponDiceDagger)
		dagger := d.caster.Equip.Weapon()
		until(t, "骰子匕首的特效", func() bool {
			damage = strike()
			gone := d.caster.Inv.FindByObjectID(dagger.ObjectID) == nil
			if gone != (damage > 0) {
				t.Fatalf("匕首消失=%v 傷害=%d", gone, damage)
			}
			d.drain()
			return gone
		})
		if d.caster.Equip.Weapon() != nil {
			t.Error("匕首消失了，手上不該還拿著")
		}
		return damage
	}
	mob.HP, d.target.HP = 900, 300
	if got := hit(func() int32 { return processWeaponSkillProc(d.caster, mob, weaponDiceDagger, nearby, d.deps) }); got != 600 {
		t.Errorf("對怪物的傷害是 %d，應該是現有血量的三分之二", got)
	}
	if got := hit(func() int32 { return weaponCurseOnPlayer(d.deps, d.caster, d.target, nearby) }); got != 200 {
		t.Errorf("對玩家的傷害是 %d，應該是現有血量的三分之二", got)
	}
	d.caster.Equip.Set(world.SlotWeapon, nil)
	if weaponCurseOnPlayer(d.deps, d.caster, d.target, nearby) != 0 {
		t.Error("空手沒有特效")
	}
}

// 深紅之弩把對方綁在原地 8 秒，時間到要送出對應的解除，不然客戶端會一直不能動。
func TestCrimsonBowFetters(t *testing.T) {
	d := newDuel(t)
	mob := d.npc(t, 45005, duelX+2, duelY)
	nearby := []*world.PlayerInfo{d.caster, d.target}
	resetPlayer(d.caster, 2)
	wield(t, d.deps, d.caster, weaponCrimsonBow)
	shoot := func() { weaponCurseOnPlayer(d.deps, d.caster, d.target, nearby) }

	until(t, "綁住怪物", func() bool {
		processWeaponSkillProc(d.caster, mob, weaponCrimsonBow, nearby, d.deps)
		d.drain()
		return mob.HasDebuff(statusFetter)
	})
	if !mob.Paralyzed {
		t.Error("怪物應該不能動")
	}
	removeNpcDebuffEffect(mob, statusFetter, d.deps.World)
	if mob.Paralyzed {
		t.Error("時間到怪物應該恢復")
	}

	resetPlayer(d.target, 1)
	d.target.AddBuff(&world.ActiveBuff{SkillID: skillCounterMagic, TicksLeft: 1000})
	until(t, "魔法屏障抵銷一次", func() bool { shoot(); d.drain(); return !d.target.HasBuff(skillCounterMagic) })
	if d.target.Paralyzed {
		t.Error("被魔法屏障抵銷，不該被綁住")
	}
	until(t, "綁住玩家", func() bool { shoot(); d.drain(); return d.target.HasBuff(statusFetter) })
	buff := d.target.GetBuff(statusFetter)
	if !d.target.Paralyzed || buff.TicksLeft != fetterSeconds*statusTicksPerSec {
		t.Errorf("不能動=%v 剩下 %d ticks", d.target.Paralyzed, buff.TicksLeft)
	}
	left := buff.TicksLeft
	fetterPlayer(d.deps, d.target, nearby)
	if d.target.GetBuff(statusFetter).TicksLeft != left {
		t.Error("已經被綁住的不重新計時")
	}
}

// 控制狀態到期時，送出的解除種類要和當初施加的一樣。
func TestControlEndsWithMatchingPacket(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for id, want := range map[int32]byte{
		skillShockStun: handler.StunRemove, skillBoneBreak: handler.StunRemove,
		skillThunderGrab: handler.BindRemove, statusFetter: handler.BindRemove,
	} {
		w.drain()
		p.ActiveBuffs = map[int32]*world.ActiveBuff{id: {SkillID: id, TicksLeft: 1, SetParalyzed: true}}
		p.Paralyzed = true
		w.skill.tickPlayerBuffs(p)
		if !hasParalysisSubtype(drainSkillTestPackets(p.Session), want) || p.Paralyzed {
			t.Errorf("技能 %d 到期沒有送出解除 %#x", id, want)
		}
	}
}

func TestArchmageStaffSpreadsDisease(t *testing.T) {
	for mr, want := range map[int]int{0: 50, 9: 50, 10: 10, 19: 10, 20: 0, 150: 0} {
		if got := diseaseChance(mr); got != want {
			t.Errorf("魔防 %d 的機率是千分之 %d，應該是 %d", mr, got, want)
		}
	}
	d := newDuel(t)
	mob := d.npc(t, 45005, duelX+2, duelY)
	mob.MR, mob.Level = 0, 1
	nearby := []*world.PlayerInfo{d.caster, d.target}
	d.arm(t, d.caster)
	wield(t, d.deps, d.caster, weaponArchmageStaff)
	until(t, "怪物染上疾病", func() bool {
		processWeaponSkillProc(d.caster, mob, weaponArchmageStaff, nearby, d.deps)
		d.drain()
		return mob.HasDebuff(skillDisease)
	})
	resetPlayer(d.target, 1)
	d.target.Wis, d.target.Level = 1, 1
	fixStatusRoll(t, maxStatusChance) // 對方抵抗得了
	for range 100 {
		if weaponCurseOnPlayer(d.deps, d.caster, d.target, nearby); d.target.HasBuff(skillDisease) {
			t.Fatal("抵抗成功，不該染上疾病")
		}
	}
	fixStatusRoll(t, 0)
	until(t, "玩家染上疾病", func() bool {
		weaponCurseOnPlayer(d.deps, d.caster, d.target, nearby)
		d.drain()
		return d.target.HasBuff(skillDisease)
	})
}

// 真的揮刀、射箭時也會觸發。
func TestCurseWeaponsWorkInPvP(t *testing.T) {
	d := newDuel(t)
	pvp := NewPvPSystem(d.deps)
	resetPlayer(d.caster, 1)
	d.caster.HitMod = 200
	wield(t, d.deps, d.caster, weaponDiceDagger)
	dagger := d.caster.Equip.Weapon()
	until(t, "近戰觸發骰子匕首", func() bool {
		d.target.HP, d.target.MaxHP, d.target.Dead = 30000, 30000, false
		pvp.HandlePvPAttack(d.caster, d.target)
		d.drain()
		return d.caster.Inv.FindByObjectID(dagger.ObjectID) == nil
	})
	resetPlayer(d.caster, 2)
	d.caster.HitMod = 200
	wield(t, d.deps, d.caster, weaponCrimsonBow)
	give(t, d.deps, d.caster, 40744, 30000)
	until(t, "射箭觸發深紅之弩", func() bool {
		d.target.HP, d.target.Dead = 30000, false
		pvp.HandlePvPFarAttack(d.caster, d.target)
		d.drain()
		return d.target.HasBuff(statusFetter)
	})
}

func TestPoisonProofArmor(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for _, itemID := range poisonProofArmor {
		item := give(t, w.deps, p, itemID, 1)
		p.Equip.Set(world.SlotArmor, item)
		if applyDamagePoisonToPlayer(p, 0, 5, w.deps) {
			t.Errorf("穿著 %d 不該中毒", itemID)
		}
	}
	p.Equip.Set(world.SlotArmor, nil)
	if !applyDamagePoisonToPlayer(p, 0, 5, w.deps) {
		t.Error("脫掉之後應該會中毒")
	}
	if hasPoisonResistance(nil) {
		t.Error("沒有人就沒有防毒")
	}
}

func TestLindviorArmorAddsMR(t *testing.T) {
	w := newFullWorld(t)
	for itemID := int32(21208); itemID <= 21211; itemID++ {
		stats := world.EquipStats{}
		applyItemPowerBonuses(&stats, w.deps.ItemPowers, itemID, 7)
		if stats.MDef != 7 {
			t.Errorf("+7 的 %d 多了 %d 點魔防，應該是 7", itemID, stats.MDef)
		}
	}
}

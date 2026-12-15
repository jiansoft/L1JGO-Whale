package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 提煉魔石：不論成敗都只消耗一顆原石，成功時得到一顆下一階的魔石。
func TestBringStoneConsumesExactlyOne(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "煉石")
	w.inField(t, p)
	skill := w.deps.Skills.Get(100)
	for _, itemID := range []int32{40320, 40321, 40322, 40323} {
		p.Level, p.Wis = 99, 127
		stone := give(t, w.deps, p, itemID, 200)
		next := total(p, itemID+1)
		made := int32(0)
		for range 200 {
			before, was := total(p, itemID), total(p, itemID+1)
			w.skill.executeBringStone(p.Session, p, skill, stone.ObjectID)
			if total(p, itemID) != before-1 {
				t.Fatalf("%d：原石 %d → %d", itemID, before, total(p, itemID))
			}
			made += total(p, itemID+1) - was
			w.drain()
		}
		if made == 0 || total(p, itemID+1) != next+made {
			t.Errorf("%d：產出 %d", itemID, made)
		}
		p.Inv = world.NewInventory()
	}
	other := give(t, w.deps, p, 40010, 5)
	w.skill.executeBringStone(p.Session, p, skill, other.ObjectID)
	w.skill.executeBringStone(p.Session, p, skill, 999999)
	if total(p, 40010) != 5 {
		t.Error("非魔石不可消耗")
	}
}

// 附魔技能只作用在正確類別的道具上；製造魔法武器不接受已衝裝的武器。
func TestWeaponAndArmorEnchantTargets(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "附魔")
	mate := w.player(t, 2, "隊友")
	w.inField(t, p)
	sword := give(t, w.deps, p, 35, 1)
	armor := give(t, w.deps, p, 20010, 1)
	potion := give(t, w.deps, p, 40010, 3)

	for _, skillID := range []int32{12, 21, 48, 73, 107} {
		skill := w.deps.Skills.Get(skillID)
		for _, objID := range []int32{sword.ObjectID, armor.ObjectID, potion.ObjectID, 999999} {
			w.skill.executeArmorEnchant(p.Session, p, skill, objID)
			w.skill.executeWeaponEnchant(p.Session, p, skill, objID)
			w.skill.executeCreateMagicalWeapon(p.Session, p, skill, objID)
			w.skill.executeTargetedWeaponEnchant(p.Session, p, skill, objID)
			w.drain()
		}
	}
	if potion.Count != 3 || potion.DmgByMagic != 0 || potion.AcByMagic != 0 {
		t.Errorf("藥水不可被附魔：%+v", potion)
	}

	bless := w.deps.Skills.Get(48)
	w.skill.executeBlessWeaponEnchant(p.Session, p, bless, mate.CharID) // 不在附近
	w.skill.executeBlessWeaponEnchant(p.Session, p, bless, 999999)
	w.deps.World.UpdatePosition(mate.SessionID, p.X+1, p.Y, p.MapID, 0)
	mate.X, mate.Y, mate.MapID = p.X+1, p.Y, p.MapID
	w.skill.executeBlessWeaponEnchant(p.Session, p, bless, mate.CharID) // 沒拿武器
	blade := give(t, w.deps, mate, 35, 1)
	w.deps.Equip.EquipWeapon(mate.Session, mate, blade, w.deps.Items.Get(35))
	w.skill.executeBlessWeaponEnchant(p.Session, p, bless, mate.CharID)
	if blade.DmgByMagic != 2 || blade.HitByMagic != 2 {
		t.Errorf("祝福武器：dmg=%d hit=%d", blade.DmgByMagic, blade.HitByMagic)
	}
}

// 武器技能傷害依魔防與屬性抗性遞減，不會變成負值。
func TestWeaponSkillDamageReductionIsMonotonic(t *testing.T) {
	caster := &world.PlayerInfo{Intel: 18, Level: 50, ClassType: 3}
	for _, attr := range []int{0, attrEarth, attrFire, attrWater, attrWind} {
		prev := 1e9
		for _, mr := range []int16{0, 20, 60, 99, 100, 150, 250} {
			npc := &world.NpcInfo{MR: mr}
			got := calcWeaponSkillDmgReduction(caster, npc, 1000, attr)
			if got < 0 || (mr != 100 && got > prev) {
				t.Errorf("attr=%d mr=%d 傷害 %.1f（前一級 %.1f）", attr, mr, got, prev)
			}
			prev = got
		}
		weak := calcWeaponSkillDmgReduction(caster, &world.NpcInfo{EarthRes: -100, FireRes: -100, WaterRes: -100, WindRes: -100}, 100, attr)
		tough := calcWeaponSkillDmgReduction(caster, &world.NpcInfo{EarthRes: 100, FireRes: 100, WaterRes: 100, WindRes: 100}, 100, attr)
		if attr != 0 && weak <= tough {
			t.Errorf("attr=%d 抗性弱 %.1f 應大於抗性強 %.1f", attr, weak, tough)
		}
	}
	if calcWeaponSkillDmgReduction(caster, &world.NpcInfo{}, 0, 0) != 0 {
		t.Error("零傷害應維持零")
	}
}

// 特殊武器的發動效果對各種強弱的怪物都不會讓 HP 變成負值。
func TestSpecialWeaponProcs(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "施展")
	w.inField(t, p)
	mob := w.npc(t, 45008, p.X+1, p.Y)
	w.npc(t, 45008, p.X+2, p.Y)
	near := w.deps.World.GetNearbyPlayers(p.X, p.Y, p.MapID, 0)
	total := int32(0)
	for id := int32(1); id < 300; id++ {
		if w.deps.Items.Get(id) == nil {
			continue
		}
		for i := range 60 {
			p.Intel, p.Level, p.HP = int16(8+i), int16(1+i), 500
			mob.HP, mob.MaxHP, mob.MR, mob.Dead = 100000, 100000, int16(i*5), false
			total += processWeaponSkillProc(p, mob, id, near, w.deps)
			if mob.HP < 0 {
				t.Fatalf("武器 %d：怪物 HP=%d", id, mob.HP)
			}
		}
		w.drain()
	}
	if total <= 0 {
		t.Error("沒有任何武器技能發動")
	}
}

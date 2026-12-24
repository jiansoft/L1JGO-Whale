package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 屠宰者連打三下，不會讓目標昏迷。
func TestFoeSlayerHitsThreeTimesWithoutStun(t *testing.T) {
	d := newDuel(t)
	resetPlayer(d.caster, 5)
	wield(t, d.deps, d.caster, testTwoHandSword)
	d.caster.HitMod, d.caster.DmgMod = 500, 50
	mob := d.npc(t, 45008, duelX, duelY+1)
	skill := d.deps.Skills.Get(skillFoeSlayer)
	viewer := d.player(t, 3, "丙")
	d.place(viewer, duelX, duelY-1)
	for range 60 {
		d.target.HP, d.target.MaxHP = 30000, 30000
		d.drain()
		d.skill.executeAttackSkillOnPlayer(d.caster.Session, d.caster, skill, d.target)
		swings := 0
		for _, pkt := range drainSkillTestPackets(viewer.Session) {
			if pkt[0] == packet.S_OPCODE_ATTACK {
				swings++
			}
		}
		if swings != foeSlayerHitCount || d.target.HP == 30000 || d.target.Paralyzed {
			t.Fatalf("揮了 %d 下，玩家剩 %d、昏迷=%v", swings, d.target.HP, d.target.Paralyzed)
		}
	}
	for range 60 {
		mob.HP, mob.MaxHP = 30000, 30000
		d.skill.executeAttackSkill(d.caster.Session, d.caster, skill, mob.ID)
		if mob.HP == 30000 || mob.Paralyzed {
			t.Fatalf("怪物剩 %d、昏迷=%v", mob.HP, mob.Paralyzed)
		}
	}
}

func TestSkillDragonKnightFoeSlayerNpcAbsoluteBarrierBlocksDamageLikeJava(t *testing.T) {
	ws := world.NewState()
	caster := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 1,
		Session:   newSkillTestSession(t, 1),
		CharID:    1002,
		Name:      "caster_barrier",
		X:         100,
		Y:         100,
		MapID:     4,
		Level:     70,
		Str:       35,
		DmgMod:    100,
		HP:        100,
		MaxHP:     100,
	})
	npc := &world.NpcInfo{
		ID:    2002,
		NpcID: 45001,
		Name:  "barrier_target",
		X:     101,
		Y:     100,
		MapID: 4,
		Level: 1,
		HP:    1000,
		MaxHP: 1000,
		Impl:  "L1Monster",
	}
	npc.AddDebuff(78, 100)
	ws.AddNpc(npc)
	s := newSkillTestSystem(t, ws)
	skill := &data.SkillInfo{
		SkillID:    187,
		Target:     "attack",
		Type:       64,
		Ranged:     2,
		DamageDice: 1,
		ActionID:   18,
	}

	s.executeAttackSkill(caster.Session, caster, skill, npc.ID)

	if npc.HP != npc.MaxHP {
		t.Fatalf("yiwei FOE_SLAYER 三段 cha.onAction 會進入 L1AttackPc.dmg0，ABSOLUTE_BARRIER NPC 不應扣血，HP=%d want=%d", npc.HP, npc.MaxHP)
	}
}

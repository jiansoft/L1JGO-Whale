package system

// 攻擊魔法的細節：打倒之後不再補箭、打不到的目標、解除睡眠、龍騎士的屠宰者與奪命之雷。

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 三重矢打倒目標就停，剩下的箭留著。
func TestTripleArrowStopsOnceTheTargetFalls(t *testing.T) {
	const tripleArrow int32 = 132
	d := newDuel(t)
	d.refresh(t)
	archer := d.caster
	wield(t, d.deps, archer, testBow)
	arrows := give(t, d.deps, archer, testArrow, 1000)
	archer.BowHitMod, archer.BowDmgMod, archer.HitMod = 500, 500, 500
	skill := d.deps.Skills.Get(tripleArrow)

	for _, target := range []string{"玩家", "怪物"} {
		killed := false
		for range 50 {
			before := arrows.Count
			if target == "玩家" {
				d.target.Dead, d.target.HP = false, 1
				d.skill.executeAttackSkill(archer.Session, archer, skill, d.target.CharID)
				killed = d.target.Dead
			} else {
				mob := d.npc(t, 45008, duelX, duelY+1)
				mob.HP = 1
				d.skill.executeAttackSkill(archer.Session, archer, skill, mob.ID)
				killed = mob.Dead
			}
			d.drain()
			if killed && before-arrows.Count < 3 {
				break
			}
			killed = false
		}
		if !killed {
			t.Errorf("%s倒下後不該再射", target)
		}
	}
}

func TestAttackSpellsSkipWhatCannotBeHurt(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	cast := func(skillID int32, npc *world.NpcInfo) {
		t.Helper()
		d.drain()
		d.skill.executeAttackSkill(d.caster.Session, d.caster, d.deps.Skills.Get(skillID), npc.ID)
	}
	mob := d.npc(t, 45008, duelX+4, duelY)
	keeper := d.npc(t, 70009, duelX+3, duelY) // 商人
	flying := d.npc(t, 45008, duelX+2, duelY)
	flying.HiddenStatus = world.NpcHiddenFly
	flying.HP, keeper.HP = 100, 100
	mob.HP, mob.MaxHP = 30000, 30000
	cast(17, mob) // 極光雷電：路徑上的也會被打
	cast(22, mob) // 寒冰氣息：旁邊的也會被打
	if mob.HP == 30000 || flying.HP != 100 || keeper.HP != 100 {
		t.Errorf("怪物 %d、飛在天上的 %d、商人 %d", mob.HP, flying.HP, keeper.HP)
	}

	shell := d.npc(t, 45008, duelX, duelY+2)
	shell.HP, shell.HiddenStatus = 100, world.NpcHiddenShellman
	area := d.deps.Skills.Get(22)
	d.skill.applyAreaSkillDamageToNpc(d.caster.Session, d.caster, area, shell, nil)
	d.skill.applyAreaSkillDamageToNpc(d.caster.Session, d.caster, area, keeper, nil)
	if shell.HP != 100 || keeper.HP != 100 {
		t.Errorf("縮在殼裡的 %d、商人 %d", shell.HP, keeper.HP)
	}

	// 身上有凍結狀態（4000）的不會再被奪命之雷束縛，玩家也一樣
	fixStatusRoll(t, 0)
	mob.AddDebuff(4000, 100)
	cast(skillThunderGrab, mob)
	if mob.Paralyzed {
		t.Error("怪物不該被束縛")
	}
	d.target.AddBuff(&world.ActiveBuff{SkillID: 4000, TicksLeft: 100})
	d.skill.applyThunderGrabBind(d.caster, d.target)
	if d.target.Paralyzed {
		t.Error("玩家不該被束縛")
	}
}

// 起死回生術打倒睡著的不死怪物，睡眠也要一起解除。
func TestTurnUndeadWakesSleepers(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	fixStatusRoll(t, 0)
	for range 200 {
		mob := d.npc(t, 45008, duelX, duelY+1)
		mob.Undead, mob.UndeadType, mob.TurnUndeadable, mob.TurnUndeadableSet = true, 1, true, true
		mob.Level, mob.Sleeped = 1, true
		d.skill.executeAttackSkill(d.caster.Session, d.caster, d.deps.Skills.Get(skillTurnUndead), mob.ID)
		d.drain()
		if mob.Dead {
			if mob.Sleeped {
				t.Error("倒下後不該還在睡")
			}
			return
		}
	}
	t.Fatal("一直沒有成功")
}

// 屠宰者：吵醒睡著的目標，開了傷害數字的看得到數字，中了破壞盔甲的傷得更重。
func TestFoeSlayerWakesAndShowsNumbers(t *testing.T) {
	d := newDuel(t)
	resetPlayer(d.caster, 5)
	wield(t, d.deps, d.caster, testTwoHandSword)
	d.caster.HitMod, d.caster.DmgMod, d.caster.AttackView = 500, 50, true
	skill := d.deps.Skills.Get(skillFoeSlayer)
	mob := d.npc(t, 45008, duelX, duelY+1)
	mob.HP, mob.MaxHP, mob.Sleeped = 30000, 30000, true
	d.target.HP, d.target.MaxHP, d.target.Sleeped = 30000, 30000, true
	d.target.AddBuff(&world.ActiveBuff{SkillID: 112, TicksLeft: 1000})
	d.skill.executeAttackSkillOnPlayer(d.caster.Session, d.caster, skill, d.target)
	d.drain()
	d.skill.executeAttackSkill(d.caster.Session, d.caster, skill, mob.ID)
	d.drain()
	if d.target.Sleeped || mob.Sleeped || d.target.HP == 30000 || mob.HP == 30000 {
		t.Errorf("玩家睡=%v 剩 %d，怪物睡=%v 剩 %d", d.target.Sleeped, d.target.HP, mob.Sleeped, mob.HP)
	}
	plain, broken := int32(0), int32(0)
	d.target.RemoveBuff(112)
	for range 300 {
		plain = max(plain, d.skill.calcFoeSlayerPlayerHitDamage(d.caster, d.target))
	}
	d.target.AddBuff(&world.ActiveBuff{SkillID: 112, TicksLeft: 1000})
	for range 300 {
		broken = max(broken, d.skill.calcFoeSlayerPlayerHitDamage(d.caster, d.target))
	}
	if plain == 0 || broken*2 < plain*3 {
		t.Errorf("破壞盔甲 %d，平常 %d", broken, plain)
	}

	d.caster.Equip.Weapon().ItemID = 999999999
	if _, _, ok := equippedWeaponForWeakness(d.deps, d.caster); ok {
		t.Error("不認得的武器不算")
	}
}

// 資料表沒有地面特效的樣板時不放特效，也不會當掉。
func TestGroundEffectsNeedTemplates(t *testing.T) {
	d := newDuel(t)
	d.deps.Npcs = &data.NpcTable{}
	d.drain()
	d.skill.spawnThunderGrabGroundEffect(d.caster, duelX, duelY, sweepMap, 2)
	d.skill.spawnIceBlock(d.caster, duelX, duelY, sweepMap, 2)
	if got := drainSkillTestPackets(d.caster.Session); hasOpcodePacket(got, packet.S_OPCODE_PUT_OBJECT) || len(got) != 0 {
		t.Errorf("送出了 %d 個封包", len(got))
	}
}

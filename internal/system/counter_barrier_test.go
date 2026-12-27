package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 反擊屏障擋下近戰的機率：25% 加等級差，最高 90%；創角智力加的魔法命中每點多 2%，GM 一定擋得下。
func TestCounterBarrierChance(t *testing.T) {
	for _, tt := range []struct {
		name             string
		target, attacker int
		magicHit         int
		access           int16
		want             int // 擲出的數字小於這個就擋下
	}{
		{"等級相同", 50, 50, 0, 0, 25},
		{"高 20 級", 70, 50, 0, 0, 45},
		{"低 20 級", 50, 70, 0, 0, 5},
		{"低太多級", 50, 80, 0, 0, 0},
		{"最高九成", 99, 1, 0, 0, 90},
		{"創角智力", 50, 50, 2, 0, 29},
		{"GM", 1, 99, 0, gmAccessLevel, 100},
	} {
		p := &world.PlayerInfo{Level: int16(tt.target), AccessLevel: tt.access}
		p.InitBonus.MagicHit = tt.magicHit
		fixStatusRoll(t, 0)
		if counterBarrierBlocks(p, tt.attacker) {
			t.Errorf("%s：沒有施放反擊屏障卻擋下", tt.name)
		}
		p.AddBuff(&world.ActiveBuff{SkillID: skillCounterBarrier, TicksLeft: 100})
		for roll := range 100 {
			fixStatusRoll(t, roll)
			if got := counterBarrierBlocks(p, tt.attacker); got != (roll < tt.want) {
				t.Fatalf("%s：擲出 %d，擋下=%v", tt.name, roll, got)
			}
		}
	}
}

// barrierDuel 是乙開著反擊屏障、被甲攻擊的場面；reflect 是乙拿雙手劍時彈回去的傷害。
func barrierDuel(t *testing.T) (d *duel, reset func(weapon int32), reflect int32) {
	t.Helper()
	d = newDuel(t)
	info := d.deps.Items.Get(testTwoHandSword)
	reset = func(weapon int32) {
		d.refresh(t)
		d.caster.Level, d.caster.Str, d.caster.HP, d.caster.MaxHP = 60, 60, 5000, 5000
		d.target.AddBuff(&world.ActiveBuff{SkillID: skillCounterBarrier, TicksLeft: 1000})
		d.target.Equip.Set(world.SlotWeapon, nil)
		if weapon != 0 {
			wield(t, d.deps, d.target, weapon)
			d.target.Equip.Weapon().EnchantLvl = 3
		}
	}
	return d, reset, int32(info.DmgLarge+info.DmgMod+3) * 2
}

// 玩家近戰被擋下時完全沒有傷害；乙拿雙手劍才會彈回去，拿斧頭或空手只擋不彈。遠程攻擊擋不了。
func TestCounterBarrierAgainstPlayer(t *testing.T) {
	const axe, bow = 148, 169
	d, reset, reflect := barrierDuel(t)
	a, b, pvp := d.caster, d.target, d.deps.PvP.(*PvPSystem)
	melee := func() (packets [][]byte) {
		a.AttackView = true
		for range 40 {
			d.drain()
			pvp.HandlePvPAttack(a, b)
			packets = append(packets, drainSkillTestPackets(a.Session)...)
		}
		return packets
	}
	fixStatusRoll(t, 0)
	for _, weapon := range []int32{testTwoHandSword, axe, 0} {
		reset(weapon)
		packets := melee()
		lost := a.MaxHP - a.HP
		if b.HP != b.MaxHP || !hasActionGfxPacket(packets, a.CharID, actionHurt) || hasSkillEffectPacket(packets, b.CharID, 10710) {
			t.Errorf("武器 %d：擋下時乙不受傷、甲做出受傷的動作，乙剩 %d", weapon, b.HP)
		}
		if weapon == testTwoHandSword && (lost < reflect || lost%reflect != 0) || weapon != testTwoHandSword && lost != 0 {
			t.Errorf("武器 %d：甲損失 %d，彈一次是 %d", weapon, lost, reflect)
		}
	}

	reset(testTwoHandSword)
	a.HP = 1
	melee()
	if !a.Dead {
		t.Error("彈回去的傷害可以致命")
	}

	reset(testTwoHandSword)
	wield(t, d.deps, a, bow)
	if melee(); b.HP == b.MaxHP || a.HP != a.MaxHP {
		t.Errorf("拿弓打的擋不了：乙剩 %d，甲剩 %d", b.HP, a.HP)
	}

	fixStatusRoll(t, 99)
	reset(testTwoHandSword)
	if melee(); b.HP == b.MaxHP || a.HP != a.MaxHP {
		t.Errorf("沒擲中就照樣受傷：乙剩 %d，甲剩 %d", b.HP, a.HP)
	}
}

// 屠宰者與骷髏毀壞是用武器打，一樣會被擋下；攻擊魔法不會。
func TestCounterBarrierAgainstWeaponSkills(t *testing.T) {
	const energyBolt = 4
	d, reset, reflect := barrierDuel(t)
	a, b, skills := d.caster, d.target, d.skill
	fixStatusRoll(t, 0)

	reset(testTwoHandSword)
	foeSlayer := d.deps.Skills.Get(skillFoeSlayer)
	const casts = 20
	for range casts {
		skills.executeFoeSlayerOnPlayer(a.Session, a, foeSlayer, b, nil)
	}
	// 武器的三下都被擋掉，只剩最後另外加的隨機傷害
	if lost, most := b.MaxHP-b.HP, int32(casts*max(foeSlayer.DamageDice, foeSlayerDefaultBonusMax)); lost > most {
		t.Errorf("屠宰者打出 %d，最多只該有 %d", lost, most)
	}
	if lost := a.MaxHP - a.HP; lost < reflect || lost%reflect != 0 {
		t.Errorf("屠宰者：甲損失 %d，彈一次是 %d", lost, reflect)
	}

	for skillID, blocked := range map[int32]bool{skillBoneBreak: true, energyBolt: false} {
		reset(testTwoHandSword)
		for range casts {
			skills.strikePlayerWithSkill(a.Session, a, d.deps.Skills.Get(skillID), b, nil)
		}
		if (b.HP == b.MaxHP) != blocked || (a.HP < a.MaxHP) != blocked || blocked && b.Paralyzed {
			t.Errorf("技能 %d 擋下應為 %v：乙剩 %d，甲剩 %d，麻痺=%v", skillID, blocked, b.HP, a.HP, b.Paralyzed)
		}
	}
}

// 怪物近戰被擋下時會受傷、記住是誰打的，血少就被彈死；遠程攻擊與開著絕對屏障的怪物不受影響。
func TestCounterBarrierAgainstMonster(t *testing.T) {
	d, reset, reflect := barrierDuel(t)
	p, ai := d.target, d.npcAI
	fixStatusRoll(t, 0)
	mob := func(hp int32) *world.NpcInfo {
		n := d.npc(t, 45005, p.X+1, p.Y)
		n.Impl, n.HP, n.MaxHP, n.AtkDmg, n.Level, n.STR = "L1Monster", hp, hp, 200, 60, 30
		return n
	}
	hit := func(n *world.NpcInfo, attack func(*world.NpcInfo, *world.PlayerInfo)) {
		for range 40 {
			if !n.Dead {
				attack(n, p)
			}
		}
		d.drain()
	}

	reset(testTwoHandSword)
	n := mob(100000)
	hit(n, ai.npcMeleeAttack)
	if lost := n.MaxHP - n.HP; p.HP != p.MaxHP || lost < reflect || lost%reflect != 0 || !hasHate(n) {
		t.Errorf("怪物損失 %d（彈一次是 %d），玩家剩 %d，有仇恨=%v", lost, reflect, p.HP, hasHate(n))
	}
	// 防禦很高、本來就打不痛的時候，打中一樣會彈
	p.AC = -200
	n = mob(100000)
	n.Level, n.STR, n.AtkDmg = 1, 1, 1
	for range 20 { // 防禦這麼高，只有 5% 會打中
		hit(n, ai.npcMeleeAttack)
	}
	if n.HP == n.MaxHP {
		t.Error("打中但沒有傷害時也要彈")
	}

	reset(testTwoHandSword)
	n = mob(1)
	if hit(n, ai.npcMeleeAttack); !n.Dead {
		t.Error("血少的怪物應被彈死")
	}
	shielded := mob(1000)
	shielded.AddDebuff(78, 100)
	if hit(shielded, ai.npcMeleeAttack); shielded.HP != 1000 || p.HP != p.MaxHP {
		t.Errorf("開著絕對屏障的怪物不受傷，但是一樣被擋下：怪物剩 %d，玩家剩 %d", shielded.HP, p.HP)
	}
	reset(0)
	n = mob(1000)
	if hit(n, ai.npcMeleeAttack); n.HP != 1000 || p.HP != p.MaxHP {
		t.Errorf("空手只擋不彈：怪物剩 %d，玩家剩 %d", n.HP, p.HP)
	}
	reset(testTwoHandSword)
	n = mob(1000)
	if hit(n, ai.npcRangedAttack); n.HP != 1000 || p.HP == p.MaxHP {
		t.Errorf("遠程擋不了：怪物剩 %d，玩家剩 %d", n.HP, p.HP)
	}
}

// 寵物打人也會被擋下，彈回去的傷害不減成八分之一；在遠處射箭的召喚獸不會。
func TestCounterBarrierAgainstCompanion(t *testing.T) {
	d, reset, reflect := barrierDuel(t)
	p := d.target
	fixStatusRoll(t, 0)
	strike := func(distance int32, ranged int16) *world.PetInfo {
		pet := &world.PetInfo{ID: 900001, OwnerCharID: d.caster.CharID, NpcID: 45042, Name: "狗", Level: 60, HP: 100000, MaxHP: 100000,
			X: p.X + distance, Y: p.Y, MapID: p.MapID, Ranged: ranged}
		c := petCompanion(pet)
		c.strike.hit, c.strike.str = 500, 200
		for range 40 {
			d.compAI.strikeFoe(c, playerFoe(p))
		}
		d.drain()
		return pet
	}
	reset(testTwoHandSword)
	if pet := strike(1, 1); p.HP != p.MaxHP || pet.MaxHP-pet.HP < reflect || (pet.MaxHP-pet.HP)%reflect != 0 {
		t.Errorf("寵物損失 %d（彈一次是 %d），玩家剩 %d", pet.MaxHP-pet.HP, reflect, p.HP)
	}
	reset(testTwoHandSword)
	if pet := strike(5, rangedCompanionReach); p.HP == p.MaxHP || pet.HP != pet.MaxHP {
		t.Errorf("遠處射的擋不了：寵物剩 %d，玩家剩 %d", pet.HP, p.HP)
	}
}

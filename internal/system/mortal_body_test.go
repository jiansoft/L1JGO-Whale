package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 致命身軀：受到任何傷害都有 10% 彈回 30 點，原本的傷害照算（l1j-tw L1PcInstance.receiveDamage）。
func TestMortalBodyRecoil(t *testing.T) {
	f := newPetFlow(t)
	p := f.player(t, 2, "龍騎士")
	rival := f.player(t, 3, "對手")
	mob := f.npc(t, 45005, p.X+1, p.Y)
	adopted, _ := f.adopt(t, 45034)
	pet := petCompanion(adopted)

	hp := func(by hitter) int32 {
		switch {
		case by.player != nil:
			return by.player.HP
		case by.npc != nil:
			return by.npc.HP
		case by.pet != nil:
			return *by.pet.hp
		}
		return 0
	}
	for _, tt := range []struct {
		name   string
		by     hitter
		roll   int
		buff   bool
		damage int32
		want   int32 // 彈回去多少
	}{
		{"玩家", hitter{player: rival}, mortalBodyChance - 1, true, 50, mortalBodyDamage},
		{"怪物", hitter{npc: mob}, mortalBodyChance - 1, true, 50, mortalBodyDamage},
		{"寵物", hitter{pet: pet}, mortalBodyChance - 1, true, 50, mortalBodyDamage},
		{"沒擲中", hitter{npc: mob}, mortalBodyChance, true, 50, 0},
		{"沒有致命身軀", hitter{npc: mob}, 0, false, 50, 0},
		{"沒有受傷", hitter{npc: mob}, 0, true, 0, 0},
		{"打自己", hitter{player: p}, 0, true, 50, 50},
		{"不知道是誰", hitter{}, 0, true, 50, 0},
	} {
		fixStatusRoll(t, tt.roll)
		p.HP, p.MaxHP, rival.HP, rival.MaxHP, mob.HP, mob.MaxHP, *pet.hp = 500, 500, 500, 500, 500, 500, 500
		p.RemoveBuff(skillMortalBody)
		if tt.buff {
			p.AddBuff(activeBuff(skillMortalBody, 100))
		}
		before := hp(tt.by)
		hurtPlayerBy(f.deps, p, tt.damage, tt.by)
		if got := before - hp(tt.by); got != tt.want || p.HP != 500-tt.damage {
			t.Errorf("%s：彈回 %d（應為 %d），自己剩 %d", tt.name, got, tt.want, p.HP)
		}
	}
	f.drain()

	// 絕對屏障中的怪物不會受傷
	fixStatusRoll(t, 0)
	p.HP = 500
	p.AddBuff(activeBuff(skillMortalBody, 100))
	mob.AddDebuff(npcAbsoluteBarrierSkillID, 100)
	if hurtPlayerBy(f.deps, p, 10, hitter{npc: mob}); mob.HP != mob.MaxHP {
		t.Errorf("絕對屏障中的怪物受了 %d 點傷", mob.MaxHP-mob.HP)
	}
	mob.RemoveDebuff(npcAbsoluteBarrierSkillID)

	// 血少的會被彈死，仇恨與擊殺都算在挨打的人身上
	mob.HP, rival.HP, *pet.hp = 1, 1, 1
	for _, by := range []hitter{{npc: mob}, {player: rival}, {pet: pet}} {
		hurtPlayerBy(f.deps, p, 10, by)
		hurtPlayerBy(f.deps, p, 10, by) // 倒下的人放的毒等等還會再傷人一次
	}
	if !mob.Dead || !rival.Dead || *pet.hp != 0 {
		t.Errorf("怪物倒下=%v 玩家倒下=%v 寵物剩 %d", mob.Dead, rival.Dead, *pet.hp)
	}
	f.drain()
}

// 兩個人都有致命身軀時會彈來彈去，直到有人倒下或沒擲中。
func TestMortalBodyBothSides(t *testing.T) {
	fixStatusRoll(t, 0)
	d := newDuel(t)
	for _, p := range []*world.PlayerInfo{d.caster, d.target} {
		p.HP, p.MaxHP = 100, 100
		p.AddBuff(activeBuff(skillMortalBody, 100))
	}
	hurtPlayerBy(d.deps, d.target, 10, hitter{player: d.caster})
	if d.caster.HP > 0 && d.target.HP > 0 {
		t.Errorf("一直擲中，應該有人倒下：剩 %d 與 %d", d.caster.HP, d.target.HP)
	}
	d.drain()
}

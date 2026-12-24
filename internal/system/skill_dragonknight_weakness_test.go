package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

func TestSkillDragonKnightWeaknessDragonKnightChainswordWeaknessProgressesAndResetsOnTargetChange(t *testing.T) {
	rolls := []int{0, 20, 20}
	oldRoll := dragonKnightWeaknessRoll
	dragonKnightWeaknessRoll = func(_ int) int {
		if len(rolls) == 0 {
			return 99
		}
		roll := rolls[0]
		rolls = rolls[1:]
		return roll
	}
	t.Cleanup(func() {
		dragonKnightWeaknessRoll = oldRoll
	})

	player := &world.PlayerInfo{ClassType: 5}

	applyDragonKnightWeaknessExposure(player, 2001, 1001, "chainsword")
	if player.WeaknessLevel != 1 || player.WeaknessTargetID != 2001 {
		t.Fatalf("第一次鎖鏈劍攻擊應建立弱點 Lv1，level=%d target=%d", player.WeaknessLevel, player.WeaknessTargetID)
	}
	applyDragonKnightWeaknessExposure(player, 2001, 1001, "chainsword")
	if player.WeaknessLevel != 2 {
		t.Fatalf("第二次鎖鏈劍攻擊應推進弱點 Lv2，level=%d", player.WeaknessLevel)
	}
	applyDragonKnightWeaknessExposure(player, 2001, 1001, "chainsword")
	if player.WeaknessLevel != 3 {
		t.Fatalf("第三次鎖鏈劍攻擊應推進弱點 Lv3，level=%d", player.WeaknessLevel)
	}

	applyDragonKnightWeaknessExposure(player, 3001, 1001, "chainsword")
	if player.WeaknessLevel != 0 || player.WeaknessTargetID != 3001 {
		t.Fatalf("切換目標應清除既有弱點，level=%d target=%d", player.WeaknessLevel, player.WeaknessTargetID)
	}
}

// 屠宰者三段都吃到弱點曝光的加成，打完弱點就清掉。
func TestSkillDragonKnightWeaknessFoeSlayerConsumesWeaknessBonusAndClearsWeakness(t *testing.T) {
	d := newDuel(t)
	resetPlayer(d.caster, 5)
	wield(t, d.deps, d.caster, 272) // 鎖鏈劍
	d.caster.HitMod = 500
	d.target.AC = 10
	skill := d.deps.Skills.Get(skillFoeSlayer)
	most := func(weakness int16) (best int32) {
		for range 30 {
			d.target.HP, d.target.MaxHP = 30000, 30000
			d.caster.WeaknessLevel, d.caster.WeaknessTargetID = weakness, d.target.CharID
			d.skill.executeAttackSkillOnPlayer(d.caster.Session, d.caster, skill, d.target)
			best = max(best, 30000-d.target.HP)
			d.drain()
			if d.caster.WeaknessLevel != 0 || d.caster.WeaknessTargetID != 0 {
				t.Fatalf("第三段後應清除弱點，level=%d target=%d", d.caster.WeaknessLevel, d.caster.WeaknessTargetID)
			}
		}
		return best
	}
	if plain, weak := most(0), most(3); plain == 0 || weak-plain < 170 { // 每段多 60＋9，三段約 207
		t.Fatalf("沒有弱點最多 %d，弱點三階最多 %d", plain, weak)
	}
}

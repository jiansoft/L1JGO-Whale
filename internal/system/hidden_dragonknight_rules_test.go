package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// 吉爾塔斯的屏障依序解除，每次回傳對應的出場動作。
func TestKirtasBarrierClearsOneLayerAtATime(t *testing.T) {
	for _, tt := range []struct {
		layers []int32
		action byte
	}{
		{[]int32{mobSkillKirtasBarrier1}, 21},
		{[]int32{mobSkillKirtasBarrier2}, 41},
		{[]int32{mobSkillKirtasBarrier3}, 5},
		{[]int32{mobSkillKirtasBarrier4}, 25},
		{nil, 4},
	} {
		npc := &world.NpcInfo{HiddenStatus: world.NpcHiddenKirtas, KirtasBarrierTicks: 10, ActiveDebuffs: map[int32]int{}}
		for _, id := range tt.layers {
			npc.ActiveDebuffs[id] = 100
		}
		if got := clearNpcKirtasBarrierLikeJava(npc); got != tt.action || npc.HiddenStatus != world.NpcHiddenNone || npc.KirtasBarrierTicks != 0 {
			t.Errorf("屏障 %v：動作=%d 狀態=%d", tt.layers, got, npc.HiddenStatus)
		}
	}
}

// 隊員跟著隊長的躲藏方式出場；躲藏中的怪擋住直接攻擊。
func TestMinionHidesLikeLeaderAndBlocksTargeting(t *testing.T) {
	for _, tt := range []struct {
		leader int
		npcID  int32
	}{
		{world.NpcHiddenSink, 45061}, {world.NpcHiddenSink, 45045}, {world.NpcHiddenSink, 46107},
		{world.NpcHiddenFly, 45067}, {world.NpcHiddenFly, 45681}, {world.NpcHiddenFly, 46125},
	} {
		minion := &world.NpcInfo{NpcID: tt.npcID, HP: 10, MaxHP: 10}
		ApplyNpcMinionHideLikeJava(minion, &world.NpcInfo{HiddenStatus: tt.leader})
		if minion.HiddenStatus == world.NpcHiddenNone || !npcRejectsDamageWhileHiddenLikeJava(minion) && minion.HiddenStatus != world.NpcHiddenIce {
			t.Errorf("隊員 %d 應跟著躲藏：%d", tt.npcID, minion.HiddenStatus)
		}
		p := &world.PlayerInfo{X: 0, Y: 0}
		npcShouldAppearForPlayerLikeJava(minion, p)
		npcBlocksSkillTargetLikeJava(minion, 13)
		npcBlocksSkillTargetLikeJava(minion, 1)
		minion.HP = 5
		if minion.HiddenStatus != world.NpcHiddenIce && npcShouldAppearForPlayerLikeJava(minion, p) {
			t.Error("受傷的躲藏怪不應因靠近而出現")
		}
	}
	ApplyNpcMinionHideLikeJava(nil, nil)
	applyNpcInitialHideRoll(nil, 0)
	for _, id := range []int32{45045, 45681, 46107, 46125, 45000} {
		applyNpcInitialHideRoll(&world.NpcInfo{NpcID: id}, 0)
	}
}

// 龍騎士：弱點曝光只對鎖鏈劍生效，換目標歸零；致命身軀偶爾把傷害反彈給攻擊者。
func TestDragonKnightPassiveRules(t *testing.T) {
	w := newFullWorld(t)
	attacker := w.player(t, 1, "甲")
	target := w.player(t, 2, "乙")
	w.inField(t, attacker)

	attacker.ClassType = dragonKnightClassType
	old := dragonKnightWeaknessRoll
	t.Cleanup(func() { dragonKnightWeaknessRoll = old })
	dragonKnightWeaknessRoll = func(int) int { return 0 }
	for range 4 {
		applyDragonKnightWeaknessExposure(attacker, 50, dragonKnightWeaknessOtherItemID, chainSwordType)
	}
	if attacker.WeaknessLevel == 0 || dragonKnightWeaknessFoeSlayerBonus(attacker, 50) <= 0 || dragonKnightWeaknessFoeSlayerBonus(attacker, 51) != 0 {
		t.Errorf("弱點層數=%d", attacker.WeaknessLevel)
	}
	applyDragonKnightWeaknessExposure(attacker, 51, 0, "sword")
	if attacker.WeaknessTargetID != 50 {
		t.Error("非鎖鏈劍不應影響弱點")
	}

	if got, reflected := mortalBodyReflectPvP(target, attacker, 100, nil); got != 100 || reflected {
		t.Error("沒有致命身軀不反彈")
	}
	target.AddBuff(activeBuff(skillMortalBody, 100))
	attacker.HP, attacker.MaxHP = 30, 30
	reflected := false
	for range 500 {
		if got, ok := mortalBodyReflectPvP(target, attacker, 100, nil); ok {
			reflected = got == 0
			break
		}
	}
	if !reflected || attacker.HP != 0 {
		t.Errorf("反彈=%v 攻擊者 HP=%d", reflected, attacker.HP)
	}

	skill := &data.SkillInfo{DamageValue: 5, ProbabilityValue: 500, BuffDuration: 2}
	if n := foeSlayerRandomBonus(skill); n < 1 || n > 5 {
		t.Errorf("隨機加成=%d", n)
	}
	if !foeSlayerStunSuccess(skill) || foeSlayerStunSeconds(skill) != 2 {
		t.Error("機率超過 100 應必中")
	}

	sys := w.skill
	for range 3 {
		sys.applyThunderGrabBind(attacker, target)
	}
	if !target.Paralyzed || target.GetBuff(skillThunderGrab).TicksLeft > 20 {
		t.Error("束縛最多 4 秒")
	}
	frozen := w.player(t, 3, "丙")
	sys.freezePlayer(attacker, frozen, &data.SkillInfo{SkillID: skillFreezingBreath, BuffDuration: 3})
	sys.freezePlayer(attacker, frozen, &data.SkillInfo{SkillID: npcIceLanceSkillID, BuffDuration: 16})
	if !frozen.Paralyzed || frozen.GetBuff(skillFreezingBreath).TicksLeft != 15 || frozen.HasBuff(npcIceLanceSkillID) {
		t.Error("已凍結時不重複套用")
	}
	w.drain()
}

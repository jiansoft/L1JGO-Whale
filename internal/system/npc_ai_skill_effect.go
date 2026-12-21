package system

import (
	"math/rand"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

func (s *NpcAISystem) executeNpcKirtasBarrierLikeJava(npc *world.NpcInfo, skillID int32, nearby []*world.PlayerInfo) bool {
	if npc == nil {
		return false
	}
	actionStatus := byte(0)
	switch skillID {
	case mobSkillKirtasBarrier1:
		actionStatus = 20
		npc.AddDebuff(mobSkillKirtasBarrier1, mobSkillKirtasBarrierTicks)
	case mobSkillKirtasBarrier2:
		actionStatus = 40
		npc.AddDebuff(mobSkillKirtasBarrier2, mobSkillKirtasBarrierTicks)
	case mobSkillKirtasBarrier3:
		actionStatus = 4
		npc.AddDebuff(mobSkillKirtasBarrier3, mobSkillKirtasBarrierTicks)
		npc.AddDebuff(78, mobSkillKirtasBarrierTicks)
	case mobSkillKirtasBarrier4:
		actionStatus = 24
		npc.AddDebuff(mobSkillKirtasBarrier4, mobSkillKirtasBarrierTicks)
		npc.AddDebuff(mobSkillKirtasBarrier1, mobSkillKirtasBarrierTicks)
		npc.AddDebuff(mobSkillKirtasBarrier2, mobSkillKirtasBarrierTicks)
	default:
		return false
	}
	setNpcHidden(npc, world.NpcHiddenKirtas, actionStatus)
	npc.KirtasBarrierTicks = 0
	for _, viewer := range nearby {
		sendNpcPack(viewer.Session, npc)
	}
	return true
}

func tickNpcKirtasBarrierLikeJava(npc *world.NpcInfo) {
	if npc == nil || npc.NpcID != 81163 || npc.HiddenStatus != world.NpcHiddenKirtas {
		return
	}
	if npc.HasDebuff(mobSkillKirtasBarrier4) ||
		npc.HasDebuff(mobSkillKirtasBarrier3) ||
		npc.HasDebuff(mobSkillKirtasBarrier2) ||
		npc.HasDebuff(mobSkillKirtasBarrier1) {
		npc.KirtasBarrierTicks++
	}
}

func applyNpcMagicLeverageLikeJava(damage int32, leverage int) int32 {
	if leverage <= 0 {
		return damage
	}
	damage = damage * int32(leverage) / 10
	if damage < 1 {
		return 1
	}
	return damage
}

func calcNpcHealingLikeJava(npc *world.NpcInfo, skill *data.SkillInfo, leverage int) int32 {
	if npc == nil || skill == nil || skill.DamageDice <= 0 {
		return 0
	}
	magicBonus := calcMagicBonusLikeJava(int(npc.Intel))
	if magicBonus > 10 {
		magicBonus = 10
	}
	diceCount := skill.DamageValue + magicBonus
	if diceCount <= 0 {
		return 0
	}
	heal := int32(0)
	for i := 0; i < diceCount; i++ {
		heal += int32(rand.Intn(skill.DamageDice) + 1)
	}
	if npc.Lawful > 0 {
		heal = int32(float64(heal) * (1.0 + float64(npc.Lawful)/32768.0))
	}
	if leverage <= 0 {
		leverage = 10
	}
	heal = int32(float64(heal) * (float64(leverage) / 10.0))
	if heal < 0 {
		return 0
	}
	return heal
}

func applyNpcMagicHealingModifiersLikeJava(target *world.NpcInfo, heal int32) int32 {
	if target == nil || heal <= 0 {
		return heal
	}
	if target.HasDebuff(skillPolluteWater) {
		heal >>= 1
	}
	if target.HasDebuff(mobSkillPolluteWater) {
		heal >>= 1
	}
	if target.HasDebuff(mobSkillHealTurnToDamage) {
		heal *= -1
	}
	return heal
}

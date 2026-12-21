package system

import (
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

func tickNpcMobSkillDelaysLikeJava(npc *world.NpcInfo) {
	if npc == nil {
		return
	}
	for actNo, ticks := range npc.MobSkillDelayTicks {
		if ticks <= 1 {
			delete(npc.MobSkillDelayTicks, actNo)
			continue
		}
		npc.MobSkillDelayTicks[actNo] = ticks - 1
	}
	for skillType, ticks := range npc.MobSkillTypeDelayTicks {
		if ticks <= 1 {
			delete(npc.MobSkillTypeDelayTicks, skillType)
			continue
		}
		npc.MobSkillTypeDelayTicks[skillType] = ticks - 1
	}
}

func recordNpcMobSkillUseLikeJava(npc *world.NpcInfo, actNo int) {
	if npc == nil {
		return
	}
	if npc.MobSkillUseCounts == nil {
		npc.MobSkillUseCounts = make(map[int]int)
	}
	npc.MobSkillUseCounts[actNo]++
}

func recordNpcMobSkillReuseDelayLikeJava(npc *world.NpcInfo, actNo, skillType, reuseDelayMillis int) {
	ticks := npcMobSkillReuseDelayTicksLikeJava(reuseDelayMillis)
	if npc == nil || ticks <= 0 {
		return
	}
	if npc.MobSkillDelayTicks == nil {
		npc.MobSkillDelayTicks = make(map[int]int)
	}
	npc.MobSkillDelayTicks[actNo] = ticks
	if npcMobSkillUsesTypeDelayLikeJava(skillType) {
		if npc.MobSkillTypeDelayTicks == nil {
			npc.MobSkillTypeDelayTicks = make(map[int]int)
		}
		npc.MobSkillTypeDelayTicks[skillType] = ticks
	}
}

func recordNpcSubMagicMobSkillSuccessLikeJava(npc *world.NpcInfo, cmd scripting.AICommand, used bool) {
	if !used {
		return
	}
	recordNpcMobSkillUseLikeJava(npc, cmd.ActNo)
	recordNpcMobSkillReuseDelayLikeJava(npc, cmd.ActNo, cmd.SkillType, cmd.ReuseDelay)
	setNpcSubMagicCooldown(npc)
}

func npcMobSkillUsesTypeDelayLikeJava(skillType int) bool {
	return skillType == 3 || skillType == 4
}

func consumeNpcSilenceForMobSkillLikeJava(npc *world.NpcInfo) bool {
	if npc == nil || !npc.HasDebuff(64) {
		return false
	}
	// Java L1SkillUse.checkUseSkill(): NPC 持有 SILENCE 時移除狀態並讓該次施法失敗。
	npc.RemoveDebuff(64)
	return true
}

func npcMobSkillReuseDelayTicksLikeJava(reuseDelayMillis int) int {
	if reuseDelayMillis <= 0 {
		return 0
	}
	const tickMillis = 200
	ticks := (reuseDelayMillis + tickMillis - 1) / tickMillis
	if ticks < 1 {
		return 1
	}
	return ticks
}

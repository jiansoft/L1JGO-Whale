package system

import (
	"github.com/l1jgo/server/internal/handler"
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

// recordMobSkillSuccess 在技能用成功後記下次數、技能冷卻與施法後的等待。
func (s *NpcAISystem) recordMobSkillSuccess(npc *world.NpcInfo, cmd scripting.AICommand, used bool) {
	if !used {
		return
	}
	recordNpcMobSkillUseLikeJava(npc, cmd.ActNo)
	recordNpcMobSkillReuseDelayLikeJava(npc, cmd.ActNo, cmd.SkillType, cmd.ReuseDelay)
	s.setMobSkillCooldown(npc, cmd)
}

// setMobSkillCooldown 讓怪物等施法動作做完再行動；查不到動作長度時用模板的施法速度。
func (s *NpcAISystem) setMobSkillCooldown(npc *world.NpcInfo, cmd scripting.AICommand) {
	millis := skillMillis(s.deps, npc.GfxID, cmd)
	switch {
	case millis > 0:
		setNpcMagicCooldown(npc, millis)
	case cmd.Type != "skill":
		setNpcSubMagicCooldown(npc)
	case cmd.SkillType == 2:
		s.setNpcMobSkillTypeTwoCooldownLikeJava(npc, cmd.SkillID)
	default:
		setNpcAtkCooldown(npc)
	}
}

// skillMillis 是這個外型做技能動作的毫秒數，0 代表查不到（Java: L1MobSkillUse 的 _sleepTime）。
// 種類 5 以上的範圍技能 l1j-tw 沒有，沿用模板的施法速度。
func skillMillis(deps *handler.Deps, gfxID int32, cmd scripting.AICommand) int {
	if deps == nil || deps.SprTable == nil || cmd.SkillType < 1 || cmd.SkillType > 4 {
		return 0
	}
	actID := cmd.ActID
	if actID == 0 && cmd.SkillType == 2 && deps.Skills != nil { // 魔法沒有指定動作時用技能本身的
		if skill := deps.Skills.Get(int32(cmd.SkillID)); skill != nil {
			actID = skill.ActionID
		}
	}
	if actID == 0 {
		return 0
	}
	return deps.SprTable.GetSprSpeed(int(gfxID), actID)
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

// mobSkillCost 是施放這個魔法要扣的魔力：怪物技能表有指定就照指定的，否則用技能本身的
// （Java: L1SkillUse.isHPMPConsume）。
func mobSkillCost(deps *handler.Deps, npcID int32, cmd scripting.AICommand) int32 {
	if deps.MobSkills != nil {
		for _, sk := range deps.MobSkills.Get(npcID) {
			if sk.ActNo == cmd.ActNo && sk.MpConsume > 0 {
				return int32(sk.MpConsume)
			}
		}
	}
	if skill := deps.Skills.Get(int32(cmd.SkillID)); skill != nil {
		return int32(skill.MpConsume)
	}
	return 0
}

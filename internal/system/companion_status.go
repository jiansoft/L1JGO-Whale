package system

import (
	"cmp"
	"slices"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

const (
	skillShockStun   int32 = 87  // 衝擊之暈
	skillWeaponBreak int32 = 27  // 壞物術
	skillCancelMagic int32 = 44  // 魔法相消術
	skillDarkBlind   int32 = 103 // 暗黑盲咒
	skillPhantasm    int32 = 212 // 幻想
	skillArmorBreak  int32 = 112 // 破壞盔甲

	poisonCurseSecs     = 30 // 毒咒持續的秒數
	earthBindMaxSecs    = 12
	thunderGrabMaxSecs  = 4
	boneBreakMaxSecs    = 2
	confusionSecs       = 8
	npcStunChancePerLvl = 2 // 怪物的衝擊之暈每差 1 級增減的成功率
)

var (
	sleepStatuses = []int32{62, skillFogOfSleep, skillDarkBlind}
	// holdStatuses 是讓寵物、召喚獸動彈不得的暈眩、凍結與束縛。
	holdStatuses = []int32{22, 30, npcIceLanceSkillID, npcFreezingBlizzardID, skillShockStun, npcEarthBindSkillID, 192, 194, skillCopyShockStun, 208}

	// companionStatuses 是對寵物、召喚獸有效的狀態技能。l1j-tw 的緩速術、集體緩速術、地面障礙、魔力奪取、
	// 魔法消除、風之枷鎖對牠們一定失敗，木乃伊的詛咒與束縛術沒有作用，毒咒只會變色不會扣血。
	companionStatuses = []int32{
		skillPoisonCurse, 20, skillWeaponBreak, skillDarkness, 47, 56, skillSilence, skillFogOfSleep, skillShockStun,
		skillDarkBlind, skillArmorBreak, npcEarthBindSkillID, 173, 174, 183, 188, 193, skillPhantasm, 217,
	}
	// companionCures 是玩家可以對自己的寵物、召喚獸施放的解除技能：解毒術、聖潔之光、魔法相消術。
	companionCures = []int32{9, 37, skillCancelMagic}
	// companionCurses 是寵物自己會用的狀態技能：緩速術、弱化術、疾病術。
	companionCurses = []int32{29, 47, 56}
)

// companionHeld 回報寵物或召喚獸是否因為狀態而不能行動。
func companionHeld(body *world.NpcInfo) bool {
	return body.HasAnyDebuff(sleepStatuses) || body.HasAnyDebuff(holdStatuses)
}

// tickStatuses 更新寵物或召喚獸身上狀態的剩餘時間，回傳牠這時候是否不能行動。
func (s *CompanionAISystem) tickStatuses(body *world.NpcInfo) bool {
	tickNpcDebuffs(body, s.world, s.deps)
	return companionHeld(body)
}

// statusCaster 是施放狀態技能的一方。
type statusCaster struct {
	level, intel int
	power        int // 魔法等級加上智力加成
	adjust       int // 職業對骰子數的增減
	bonus        int // 固定加上的成功率
}

func playerStatusCaster(p *world.PlayerInfo) statusCaster {
	c := statusCaster{level: int(p.Level), intel: int(p.Intel), power: calcPlayerTrueSPLikeJava(p), adjust: -1, bonus: 2 * int(p.OriginalMagicHit)}
	if p.ClassType == classWizard {
		c.adjust = 1
	}
	return c
}

// creatureStatusCaster 是怪物、寵物或召喚獸（Java: L1Character.getMagicLevel、getMagicBonus）。
func creatureStatusCaster(level, intel int) statusCaster {
	return statusCaster{level: level, intel: intel, power: level/4 + calcMagicBonusLikeJava(intel)}
}

// afflictCompanion 讓怪物對寵物或召喚獸施放狀態技能，技能必須在 companionStatuses 裡。
func (s *NpcAISystem) afflictCompanion(npc *world.NpcInfo, c *companion, skill *data.SkillInfo, nearby []*world.PlayerInfo) {
	chance := statusChance(creatureStatusCaster(int(npc.Level), int(npc.Intel)), int(c.level), c.mr, skill)
	if skill.SkillID == skillShockStun {
		chance = skill.ProbabilityValue + (int(npc.Level)-int(c.level))*npcStunChancePerLvl
	}
	if world.RandInt(100) >= chance {
		return
	}
	status, seconds := skill.SkillID, cmp.Or(skill.BuffDuration, defaultStatusSecs)
	switch skill.SkillID {
	case skillWeaponBreak:
		*c.weaponBroken = true
		return
	case skillPoisonCurse:
		seconds = poisonCurseSecs
		handler.BroadcastToPlayers(nearby, handler.BuildPoison(c.id, 1))
	case skillShockStun:
		seconds = shockStunDurationSeconds()
	case npcEarthBindSkillID:
		seconds = 1 + world.RandInt(earthBindMaxSecs)
		handler.BroadcastToPlayers(nearby, handler.BuildPoison(c.id, 2))
	case skillDarkBlind, skillPhantasm:
		status = skillFogOfSleep
	}
	c.body.AddDebuff(status, seconds*statusTicksPerSec)
}

// castCurse 讓寵物或召喚獸對目標施放緩速術、弱化術或疾病術。
func (s *CompanionAISystem) castCurse(c *companion, f foe, skill *data.SkillInfo, nearby []*world.PlayerInfo) {
	intel := 0
	if tmpl := s.deps.Npcs.Get(c.npcID); tmpl != nil {
		intel = int(tmpl.INT)
	}
	if c.pet != nil {
		intel += c.pet.AddInt
	}
	if world.RandInt(100) >= statusChance(creatureStatusCaster(int(c.level), intel), f.level, f.mr, skill) {
		return
	}
	switch {
	case f.player != nil:
		if s.deps.Skill != nil && !playerDamageBlockedBySkm0LikeJava(f.player) && !resistsMonsterStatus(f.player, skill.SkillID) {
			s.deps.Skill.ApplyNpcDebuff(f.player, skill)
		}
	case f.other != nil:
		if slices.Contains(companionStatuses, skill.SkillID) {
			f.other.body.AddDebuff(skill.SkillID, skill.BuffDuration*statusTicksPerSec)
		}
	case npcImmuneToPlayer(s.world.GetByCharID(c.ownerID), f.npc) || f.npc.EraseImmune && blockedByEraseImmune(skill.SkillID):
	case slices.Contains(world.NpcSlowSkills, skill.SkillID):
		setNpcSpeed(f.npc, skill.SkillID, skill.BuffDuration, nearby)
	default:
		f.npc.AddDebuff(skill.SkillID, skill.BuffDuration*statusTicksPerSec)
	}
}

// attackSkillStatus 是攻擊魔法打中後附帶的狀態與秒數，沒有附帶狀態時回傳 0。
func attackSkillStatus(skill *data.SkillInfo) (status int32, seconds int) {
	switch skill.SkillID {
	case 30: // 岩牢
		return 30, cmp.Or(skill.BuffDuration, 10) + 1
	case npcIceLanceSkillID, npcFreezingBlizzardID: // 冰矛圍籬、冰雪颶風
		return skill.SkillID, cmp.Or(skill.BuffDuration, 16) + 1
	case 194: // 寒冰噴吐
		return 194, cmp.Or(skill.BuffDuration, 3) + 1
	case 192: // 奪命之雷
		return 192, 1 + world.RandInt(thunderGrabMaxSecs)
	case 208: // 骷髏毀壞
		return 208, 1 + world.RandInt(boneBreakMaxSecs)
	case 202: // 混亂：不能施法
		return skillSilence, cmp.Or(skill.BuffDuration, confusionSecs)
	}
	return 0, 0
}

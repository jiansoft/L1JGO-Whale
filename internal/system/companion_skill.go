package system

import (
	"cmp"
	"slices"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/scripting"
)

// attackFoe 讓寵物或召喚獸對目標出一招，回傳出招後要等幾個 tick；0 代表打不到，要先靠近。
// 和怪物一樣先看自己的技能有沒有觸發，沒有就普攻（Java: L1NpcInstance.onTarget）。
func (s *CompanionAISystem) attackFoe(c *companion, f foe) int {
	dist := chebyshev32(c.x, c.y, f.x, f.y)
	if cmd, ok := s.pickCompanionSkill(c, f.id, dist); ok && s.useCompanionSkill(c, f, cmd, dist) {
		return companionAttackTicks(cmp.Or(skillMillis(s.deps, c.gfxID, cmd), int(c.atkSpeed)), c.hasted)
	}
	if dist > int32(max(1, c.ranged)) {
		return 0
	}
	s.strikeFoe(c, f)
	return companionAttackTicks(int(c.atkSpeed), c.hasted)
}

// pickCompanionSkill 挑出這次觸發的技能，觸發規則與怪物相同。
func (s *CompanionAISystem) pickCompanionSkill(c *companion, foeID, dist int32) (scripting.AICommand, bool) {
	if s.deps.MobSkills == nil || s.deps.Skills == nil || s.deps.Scripting == nil {
		return scripting.AICommand{}, false
	}
	var skills []scripting.MobSkillEntry
	for _, sk := range s.deps.MobSkills.Get(c.npcID) {
		if companionCanUse(sk, s.deps.Skills) {
			skills = append(skills, mobSkillEntry(sk, int(dist)))
		}
	}
	if len(skills) == 0 {
		return scripting.AICommand{}, false
	}
	cmds := s.deps.Scripting.RunNpcAI(scripting.AIContext{
		HP: int(*c.hp), MaxHP: int(c.maxHP), MP: int(*c.mp), Level: int(c.level), AtkSpeed: 1, Ranged: int(c.ranged),
		TargetID: int(foeID), TargetDist: int(dist), CanAttack: true, Skills: skills,
	})
	if len(cmds) != 1 || cmds[0].Type != "skill" {
		return scripting.AICommand{}, false
	}
	return cmds[0], true
}

// companionCanUse 回報寵物、召喚獸會不會用這個技能：會造成傷害的，以及緩速術、弱化術、疾病術；
// 有次數或冷卻限制的不用，因為牠們沒有記錄這些。
func companionCanUse(sk data.MobSkill, skills *data.SkillTable) bool {
	if sk.TriggerCount > 0 || sk.ReuseDelay > 0 || sk.TriggerCompanionHP > 0 || sk.ChangeTarget == 2 {
		return false
	}
	if sk.Type == 1 {
		return true
	}
	skill := skills.Get(int32(sk.SkillID))
	return sk.Type == 2 && (dealsDamage(skill) || skill != nil && slices.Contains(companionCurses, skill.SkillID))
}

func dealsDamage(skill *data.SkillInfo) bool {
	return skill != nil && (skill.DamageValue > 0 || skill.DamageDice > 0)
}

func (s *CompanionAISystem) useCompanionSkill(c *companion, f foe, cmd scripting.AICommand, dist int32) bool {
	nearby := companionViewersAt(s.world, c.x, c.y, c.mapID, c.showID)
	heading := calcNpcHeading(c.x, c.y, f.x, f.y)
	if cmd.SkillType == 1 {
		if cmd.Range > 0 && dist > int32(cmd.Range) {
			return false
		}
		if cmd.GfxID > 0 {
			handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(c.id, int32(cmd.GfxID)))
		}
		damage := s.physicalDamage(c, f, cmd.Leverage)
		handler.BroadcastToPlayers(nearby, buildNpcAttackWithAction(c.id, f.id, damage, heading, cmd.ActID))
		s.hitFoe(c, f, damage, nearby)
		return true
	}

	skill := s.deps.Skills.Get(int32(cmd.SkillID))
	if !skillReaches(c.x, c.y, f.x, f.y, skill.Ranged) ||
		s.deps.MapData != nil && !s.deps.MapData.HasLineOfSight(c.mapID, c.x, c.y, f.x, f.y) ||
		consumeNpcSilenceForMobSkillLikeJava(c.body) {
		return false
	}
	*c.mp = max(0, *c.mp-mobSkillCost(s.deps, c.npcID, cmd))
	gfx := cmp.Or(int32(cmd.GfxID), skill.CastGfx)
	if !dealsDamage(skill) {
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(f.id, gfx))
		s.castCurse(c, f, skill, nearby)
		return true
	}
	// 範圍魔法只波及怪物；打玩家或別人的寵物時不傷旁人
	if skill.Area <= 0 || f.npc == nil {
		damage := s.companionMagicDamage(c, f, skill, cmd.Leverage)
		handler.BroadcastToPlayers(nearby, buildNpcUseAttackSkill(c.id, f.id, int16(damage), heading, gfx, 6, c.x, c.y, f.x, f.y))
		s.hitFoe(c, f, damage, nearby)
		return true
	}
	handler.BroadcastToPlayers(nearby, buildNpcUseAttackSkill(c.id, f.id, 0, heading, gfx, 8, c.x, c.y, f.x, f.y))
	for _, other := range s.world.GetNearbyNpcsInShow(f.x, f.y, c.mapID, c.showID) {
		if companionCanAttack(other) && other.Impl == "L1Monster" && chebyshev32(f.x, f.y, other.X, other.Y) <= int32(skill.Area) {
			s.hitNpc(c, other, s.companionMagicDamage(c, npcFoe(other), skill, cmd.Leverage), nearby)
		}
	}
	return true
}

// companionMagicDamage 是寵物、召喚獸的魔法對目標的最後傷害。
func (s *CompanionAISystem) companionMagicDamage(c *companion, f foe, skill *data.SkillInfo, leverage int) int32 {
	ctx := skillContext(skill, int(c.level), c.strike.str, c.dex)
	ctx.TargetAC, ctx.TargetLevel, ctx.TargetMR = f.ac, f.level, f.mr
	ctx.TargetFireRes, ctx.TargetWaterRes, ctx.TargetWindRes, ctx.TargetEarthRes = f.fire, f.water, f.wind, f.earth
	return s.damageTo(c, f, applyNpcMagicLeverageLikeJava(max(1, int32(s.deps.Scripting.CalcSkillDamage(ctx).Damage)), leverage))
}

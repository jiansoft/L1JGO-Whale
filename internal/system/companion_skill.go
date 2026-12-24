package system

import (
	"cmp"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

// attackNpc 讓寵物或召喚獸對怪物出一招，回傳出招後要等幾個 tick；0 代表打不到，要先靠近。
// 和怪物一樣先看自己的技能有沒有觸發，沒有就普攻（Java: L1NpcInstance.onTarget）。
func (s *CompanionAISystem) attackNpc(c *companion, npc *world.NpcInfo) int {
	dist := chebyshev32(c.x, c.y, npc.X, npc.Y)
	if cmd, ok := s.pickCompanionSkill(c, npc, dist); ok && s.useCompanionSkill(c, npc, cmd, dist) {
		return companionAttackTicks(cmp.Or(skillMillis(s.deps, c.gfxID, cmd), int(c.atkSpeed)), c.hasted)
	}
	if dist > int32(max(1, c.ranged)) {
		return 0
	}
	s.strikeNpc(c, npc)
	return companionAttackTicks(int(c.atkSpeed), c.hasted)
}

// pickCompanionSkill 挑出這次觸發的技能，觸發規則與怪物相同。
func (s *CompanionAISystem) pickCompanionSkill(c *companion, npc *world.NpcInfo, dist int32) (scripting.AICommand, bool) {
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
		TargetID: int(npc.ID), TargetDist: int(dist), CanAttack: true, Skills: skills,
	})
	if len(cmds) != 1 || cmds[0].Type != "skill" {
		return scripting.AICommand{}, false
	}
	return cmds[0], true
}

// companionCanUse 回報寵物、召喚獸會不會用這個技能：只用會造成傷害的，
// 有次數或冷卻限制的不用，因為牠們沒有記錄這些。
func companionCanUse(sk data.MobSkill, skills *data.SkillTable) bool {
	if sk.TriggerCount > 0 || sk.ReuseDelay > 0 || sk.TriggerCompanionHP > 0 || sk.ChangeTarget == 2 {
		return false
	}
	if sk.Type == 1 {
		return true
	}
	return sk.Type == 2 && dealsDamage(skills.Get(int32(sk.SkillID)))
}

func dealsDamage(skill *data.SkillInfo) bool {
	return skill != nil && (skill.DamageValue > 0 || skill.DamageDice > 0)
}

func (s *CompanionAISystem) useCompanionSkill(c *companion, npc *world.NpcInfo, cmd scripting.AICommand, dist int32) bool {
	nearby := companionViewersAt(s.world, c.x, c.y, c.mapID, c.showID)
	heading := calcNpcHeading(c.x, c.y, npc.X, npc.Y)
	if cmd.SkillType == 1 {
		if cmd.Range > 0 && dist > int32(cmd.Range) {
			return false
		}
		if cmd.GfxID > 0 {
			handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(c.id, int32(cmd.GfxID)))
		}
		damage := s.damageAllowed(c, npc, c.strike.roll(npc.CurrentAC(), npc.DamageReduction, cmd.Leverage))
		handler.BroadcastToPlayers(nearby, buildNpcAttackWithAction(c.id, npc.ID, damage, heading, cmd.ActID))
		s.hitNpc(c, npc, damage, nearby)
		return true
	}

	skill := s.deps.Skills.Get(int32(cmd.SkillID))
	if !skillReaches(c.x, c.y, npc.X, npc.Y, skill.Ranged) ||
		s.deps.MapData != nil && !s.deps.MapData.HasLineOfSight(c.mapID, c.x, c.y, npc.X, npc.Y) {
		return false
	}
	*c.mp = max(0, *c.mp-mobSkillCost(s.deps, c.npcID, cmd))
	gfx := cmp.Or(int32(cmd.GfxID), skill.CastGfx)
	if skill.Area <= 0 {
		damage := s.damageAllowed(c, npc, s.companionMagicDamage(c, npc, skill, cmd.Leverage))
		handler.BroadcastToPlayers(nearby, buildNpcUseAttackSkill(c.id, npc.ID, int16(damage), heading, gfx, 6, c.x, c.y, npc.X, npc.Y))
		s.hitNpc(c, npc, damage, nearby)
		return true
	}
	handler.BroadcastToPlayers(nearby, buildNpcUseAttackSkill(c.id, npc.ID, 0, heading, gfx, 8, c.x, c.y, npc.X, npc.Y))
	x, y := npc.X, npc.Y
	for _, other := range s.world.GetNearbyNpcsInShow(x, y, c.mapID, c.showID) {
		if companionCanAttack(other) && other.Impl == "L1Monster" && chebyshev32(x, y, other.X, other.Y) <= int32(skill.Area) {
			s.hitNpc(c, other, s.damageAllowed(c, other, s.companionMagicDamage(c, other, skill, cmd.Leverage)), nearby)
		}
	}
	return true
}

func (s *CompanionAISystem) companionMagicDamage(c *companion, npc *world.NpcInfo, skill *data.SkillInfo, leverage int) int32 {
	ctx := skillContext(skill, int(c.level), c.strike.str, c.dex)
	ctx.TargetAC, ctx.TargetLevel, ctx.TargetMR = npc.CurrentAC(), int(npc.Level), npc.CurrentMR()
	ctx.TargetFireRes, ctx.TargetWaterRes = int(npc.FireRes), int(npc.WaterRes)
	ctx.TargetWindRes, ctx.TargetEarthRes = int(npc.WindRes), int(npc.EarthRes)
	return applyNpcMagicLeverageLikeJava(max(1, int32(s.deps.Scripting.CalcSkillDamage(ctx).Damage)), leverage)
}

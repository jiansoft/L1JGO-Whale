package system

import (
	"slices"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

// companionChaseRange 是怪物記得目標的最遠距離。
const companionChaseRange = 30

// companionTarget 找出怪物現在該打的寵物或召喚獸：仇恨最高，而且比目前鎖定的玩家還高。沒有就回傳 nil。
func (s *NpcAISystem) companionTarget(npc *world.NpcInfo) *companion {
	var target *companion
	best := npc.HateList[npc.AggroTarget]
	for id, c := range npc.CompanionHate {
		if c.Hate <= best {
			continue
		}
		foe := findCompanion(s.world, id)
		if foe == nil || foe.mapID != npc.MapID || foe.showID != npc.ShowID || chebyshev32(npc.X, npc.Y, foe.x, foe.y) > companionChaseRange {
			continue
		}
		target, best = foe, c.Hate
	}
	return target
}

func (s *NpcAISystem) npcSeesPoint(npc *world.NpcInfo, x, y int32) bool {
	return s.deps.MapData == nil || s.deps.MapData.HasLineOfSight(npc.MapID, npc.X, npc.Y, x, y)
}

// actOnCompanion 執行怪物對寵物、召喚獸的攻擊與移動；其他動作回傳 false，照一般流程處理。
func (s *NpcAISystem) actOnCompanion(npc *world.NpcInfo, foe *companion, cmd scripting.AICommand) bool {
	switch cmd.Type {
	case "attack", "ranged_attack":
		s.npcAttackCompanion(npc, foe)
	case "flee":
		npcFleeFrom(s.world, npc, foe.x, foe.y, s.deps.MapData)
		npc.MoveTimer = calcNpcMoveTicks(npc)
	case "move_toward":
		if darknessHides(npc, foe.x, foe.y) {
			delete(npc.CompanionHate, foe.id)
			break
		}
		npcMoveToward(s.world, npc, foe.x, foe.y, s.deps.MapData)
		npc.MoveTimer = calcNpcMoveTicks(npc)
	case "lose_aggro":
		delete(npc.CompanionHate, foe.id)
	default:
		return false
	}
	return true
}

// npcAttackCompanion 讓怪物普攻寵物或召喚獸；打不到時什麼都不做。
func (s *NpcAISystem) npcAttackCompanion(npc *world.NpcInfo, foe *companion) {
	dist := chebyshev32(npc.X, npc.Y, foe.x, foe.y)
	if dist > int32(max(1, npc.Ranged)) || !s.npcSeesPoint(npc, foe.x, foe.y) {
		return
	}
	npc.Heading = calcNpcHeading(npc.X, npc.Y, foe.x, foe.y)
	damage := npcDamageToCompanion(npc, foe, 0)
	attack := buildNpcAttackWithAction(npc.ID, foe.id, damage, npc.Heading, int(npc.WeaponStatus)+data.ActAttack)
	if dist > 1 {
		attack = buildNpcRangedAttack(npc.ID, foe.id, damage, npc.Heading, npc.X, npc.Y, foe.x, foe.y)
	}
	handler.BroadcastToPlayers(s.npcNearbyPlayersLikeJava(npc), attack)
	setNpcAtkCooldown(npc)
	woundCompanion(s.deps, foe, npc.ID, damage)
}

func npcDamageToCompanion(npc *world.NpcInfo, foe *companion, leverage int) int32 {
	return applyNpcWeaponBreakDamage(npc, monsterStrike(npc).roll(foe.ac, foe.reduction, leverage))
}

// useSkillOnCompanion 讓怪物對寵物或召喚獸使用技能，回傳有沒有用成。
// 沒有傷害、對寵物與召喚獸也沒有效果的技能用不成，改成普攻。
func (s *NpcAISystem) useSkillOnCompanion(npc *world.NpcInfo, foe *companion, cmd scripting.AICommand) bool {
	if cmd.SkillType == 1 {
		return s.physicalSkillOnCompanion(npc, foe, cmd)
	}
	return s.magicOnCompanion(npc, foe, cmd)
}

func (s *NpcAISystem) physicalSkillOnCompanion(npc *world.NpcInfo, foe *companion, cmd scripting.AICommand) bool {
	if cmd.Range > 0 && chebyshev32(npc.X, npc.Y, foe.x, foe.y) > int32(cmd.Range) || !s.npcSeesPoint(npc, foe.x, foe.y) {
		return false
	}
	npc.Heading = calcNpcHeading(npc.X, npc.Y, foe.x, foe.y)
	nearby := s.npcNearbyPlayersLikeJava(npc)
	if cmd.GfxID > 0 {
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(npc.ID, int32(cmd.GfxID)))
	}
	damage := npcDamageToCompanion(npc, foe, cmd.Leverage)
	handler.BroadcastToPlayers(nearby, buildNpcAttackWithAction(npc.ID, foe.id, damage, npc.Heading, cmd.ActID))
	woundCompanion(s.deps, foe, npc.ID, damage)
	if cmd.AreaHeight > 0 {
		s.strikeCompanionsInBox(npc, foe.id, cmd.Leverage, cmd.AreaWidth, cmd.AreaHeight)
		for _, p := range s.npcPhysicalSkillAreaTargetsLikeJava(npc, cmd.AreaWidth, cmd.AreaHeight) {
			if damage, hit := s.npcPhysicalSkillDamage(npc, p, cmd.Leverage); hit {
				s.npcPhysicalSkillHurts(npc, p, damage)
			}
		}
	}
	return true
}

// strikeCompanionsInBox 讓範圍物理技能打到面前方框內的寵物與召喚獸，主要目標 mainID 已經另外打過。
func (s *NpcAISystem) strikeCompanionsInBox(npc *world.NpcInfo, mainID int32, leverage, width, height int) {
	for _, c := range nearbyCompanions(s.world, npc.X, npc.Y, npc.MapID, npc.ShowID) {
		if c.id == mainID || !npcBoxContains(npc, c.x, c.y, npc.Heading, width, height) || !s.npcSeesPoint(npc, c.x, c.y) {
			continue
		}
		woundCompanion(s.deps, c, npc.ID, npcDamageToCompanion(npc, c, leverage))
	}
}

func (s *NpcAISystem) magicOnCompanion(npc *world.NpcInfo, foe *companion, cmd scripting.AICommand) bool {
	skill := s.deps.Skills.Get(int32(cmd.SkillID))
	afflicts := skill != nil && slices.Contains(companionStatuses, skill.SkillID)
	if !afflicts && !dealsDamage(skill) {
		return false
	}
	// 以自己為中心的技能不看目標在哪裡
	targetID, x, y := foe.id, foe.x, foe.y
	if skill.Target == "none" {
		targetID, x, y = npc.ID, npc.X, npc.Y
	} else if !skillReaches(npc.X, npc.Y, x, y, skill.Ranged) {
		return false
	}
	if !s.npcSeesPoint(npc, x, y) || consumeNpcSilenceForMobSkillLikeJava(npc) {
		return false
	}
	npc.MP = max(0, npc.MP-int32(skill.MpConsume))
	npc.Heading = calcNpcHeading(npc.X, npc.Y, x, y)

	gfx := skill.CastGfx
	if cmd.GfxID > 0 {
		gfx = int32(cmd.GfxID)
	}
	nearby := s.npcNearbyPlayersLikeJava(npc)
	if afflicts {
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(foe.id, gfx))
		s.afflictCompanion(npc, foe, skill, nearby)
		return true
	}
	if skill.Area > 0 {
		handler.BroadcastToPlayers(nearby, buildNpcUseAttackSkill(npc.ID, targetID, 0, npc.Heading, gfx, 8, npc.X, npc.Y, x, y))
		s.npcAreaMagic(npc, skill, cmd.Leverage, x, y, nearby)
		return true
	}
	damage := s.npcMagicDamageToCompanion(npc, foe, skill, cmd.Leverage)
	handler.BroadcastToPlayers(nearby, buildNpcUseAttackSkill(npc.ID, targetID, int16(damage), npc.Heading, gfx, 6, npc.X, npc.Y, x, y))
	woundCompanion(s.deps, foe, npc.ID, damage)
	return true
}

func (s *NpcAISystem) npcMagicDamageToCompanion(npc *world.NpcInfo, foe *companion, skill *data.SkillInfo, leverage int) int32 {
	ctx := npcSkillContext(npc, skill)
	ctx.TargetAC, ctx.TargetLevel, ctx.TargetMR = foe.ac, int(foe.level), foe.mr
	return applyNpcMagicLeverageLikeJava(max(1, int32(s.deps.Scripting.CalcSkillDamage(ctx).Damage)), leverage)
}

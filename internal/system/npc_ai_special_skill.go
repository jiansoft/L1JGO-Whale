package system

import (
	"math/rand"
	"slices"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func (s *NpcAISystem) executeNpcCompanionSkillLikeJava(caster, target *world.NpcInfo, skillID, gfxID, leverage int) bool {
	if caster == nil || target == nil || target.Dead || target.MapID != caster.MapID || target.ShowID != caster.ShowID {
		return false
	}
	skill := s.deps.Skills.Get(int32(skillID))
	if skill == nil {
		return false
	}
	if consumeNpcSilenceForMobSkillLikeJava(caster) {
		return false
	}
	if skill.MpConsume > 0 {
		caster.MP -= int32(skill.MpConsume)
		if caster.MP < 0 {
			caster.MP = 0
		}
	}

	nearby := s.world.GetNearbyPlayersInShow(caster.X, caster.Y, caster.MapID, 0, caster.ShowID)
	gfx := skill.CastGfx
	if gfxID > 0 {
		gfx = int32(gfxID)
	}
	if gfx > 0 {
		effData := handler.BuildSkillEffect(target.ID, gfx)
		handler.BroadcastToPlayers(nearby, effData)
	}

	if skill.DamageValue > 0 || skill.DamageDice > 0 {
		heal := calcNpcHealingLikeJava(caster, skill, leverage)
		heal = applyNpcMagicHealingModifiersLikeJava(target, heal)
		target.HP += heal
		if target.HP > target.MaxHP {
			target.HP = target.MaxHP
		}
		hpRatio := int16(0)
		if target.MaxHP > 0 {
			hpRatio = int16((target.HP * 100) / target.MaxHP)
		}
		handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(target.ID, hpRatio))
	}
	if skill.BuffDuration > 0 {
		target.AddDebuff(int32(skillID), int(skill.BuffDuration)*5)
	}
	return true
}

func (s *NpcAISystem) executeNpcPolyLikeJava(npc *world.NpcInfo, polyID int32, actID int) bool {
	if npc == nil || npc.MapID == 93 || polyID <= 0 || s == nil || s.world == nil {
		return false
	}
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	usePoly := false
	for _, p := range nearby {
		if p == nil || p.Dead || isGMInvisible(p) {
			continue
		}
		if s.deps != nil && s.deps.MapData != nil && !s.deps.MapData.HasLineOfSight(npc.MapID, npc.X, npc.Y, p.X, p.Y) {
			continue
		}
		if hasPolymorphControlRing(p) {
			p.SummonSelectionMode = false
			p.PendingPolySkill = true
			if p.Session != nil {
				handler.SendShowPolyList(p.Session, p.CharID)
				handler.SendServerMessage(p.Session, 966)
			}
			usePoly = true
			continue
		}
		if s.deps == nil || s.deps.Polymorph == nil || s.deps.Polys == nil {
			continue
		}
		poly := s.deps.Polys.GetByID(polyID)
		if poly == nil || !poly.IsMatchCause(data.PolyCauseNPC) {
			continue
		}
		s.deps.Polymorph.DoPoly(p, polyID, 1800, data.PolyCauseNPC)
		if p.PolyID == polyID || p.TempCharGfx == polyID {
			usePoly = true
		}
	}
	if !usePoly {
		return false
	}

	if len(nearby) > 0 {
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(nearby[0].CharID, 230))
	}
	actionID := byte(19)
	if actID > 0 {
		actionID = byte(actID)
	}
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, actionID))
	return true
}

// executeNpcSelfSkill 處理 NPC 自我施法（change_target == 2）。
// 主要用途：自我治療（恢復 HP）、自我加速（haste）、自我 buff。
// Java 參考：L1MobSkillUse.changeMobTarget() 中 changeTarget == 2 分支。
func (s *NpcAISystem) executeNpcSelfSkill(npc *world.NpcInfo, skillID, gfxID, leverage int) bool {
	if npc == nil {
		return false
	}
	skill := s.deps.Skills.Get(int32(skillID))
	if skill == nil {
		return false
	}
	if consumeNpcSilenceForMobSkillLikeJava(npc) {
		return false
	}

	// 消耗 MP
	if skill.MpConsume > 0 {
		npc.MP -= int32(skill.MpConsume)
		if npc.MP < 0 {
			npc.MP = 0
		}
	}

	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)

	// 播放特效
	gfx := skill.CastGfx
	if gfxID > 0 {
		gfx = int32(gfxID)
	}
	if gfx > 0 {
		effData := handler.BuildSkillEffect(npc.ID, gfx)
		handler.BroadcastToPlayers(nearby, effData)
	}

	// 自我治療：yiwei 以 DamageValue + NPC INT magicBonus 作為擲骰次數。
	if skill.DamageValue > 0 || skill.DamageDice > 0 {
		heal := calcNpcHealingLikeJava(npc, skill, leverage)
		heal = applyNpcMagicHealingModifiersLikeJava(npc, heal)
		npc.HP += heal
		if npc.HP > npc.MaxHP {
			npc.HP = npc.MaxHP
		}
		// 廣播 NPC HP 條
		hpRatio := int16(0)
		if npc.MaxHP > 0 {
			hpRatio = int16((npc.HP * 100) / npc.MaxHP)
		}
		handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, hpRatio))
	}

	switch {
	case skill.BuffDuration <= 0:
	case slices.Contains(world.NpcHasteSkills, skill.SkillID):
		setNpcSpeed(npc, skill.SkillID, skill.BuffDuration, nearby)
	default:
		npc.AddDebuff(skill.SkillID, skill.BuffDuration*statusTicksPerSec)
	}
	return true
}

// executeNpcSummon 處理 NPC 召喚小怪（type 3 技能）。
// Java 參考：L1MobSkillUseSpawn — 在施法者附近隨機位置生成指定 NPC。
// 被召喚的怪物不掉落物品（Java: set_storeDroped(true)），死後也不重生。
func (s *NpcAISystem) executeNpcSummon(npc *world.NpcInfo, summonID int32, summonMin, summonMax, gfxID int) bool {
	if npc != nil && npc.MapID == 93 {
		return false
	}
	if summonID <= 0 {
		return false
	}

	if s.deps == nil || s.deps.Npcs == nil {
		return false
	}
	tmpl := s.deps.Npcs.Get(summonID)
	if tmpl == nil {
		return false
	}

	// 計算召喚數量
	count := summonMin
	if summonMax > summonMin {
		count = summonMin + rand.Intn(summonMax-summonMin+1)
	}
	if count <= 0 {
		count = 1
	}
	if count > 8 {
		count = 8 // 上限保護
	}

	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)

	// 播放召喚特效
	if gfxID > 0 {
		effData := handler.BuildSkillEffect(npc.ID, int32(gfxID))
		handler.BroadcastToPlayers(nearby, effData)
	}

	// 在 NPC 周圍生成小怪
	summoned := 0
	for i := 0; i < count; i++ {
		// 在 NPC 附近 3 格內隨機找可走位置
		sx, sy := npc.X, npc.Y
		for try := 0; try < 10; try++ {
			tx := npc.X + int32(rand.Intn(7)) - 3
			ty := npc.Y + int32(rand.Intn(7)) - 3
			if s.deps.MapData != nil && s.deps.MapData.IsPassablePoint(npc.MapID, tx, ty) {
				if !s.world.IsOccupied(tx, ty, npc.MapID, 0) {
					sx, sy = tx, ty
					break
				}
			}
		}

		summonNpc := newRuntimeNpcFromTemplate(tmpl, sx, sy, npc.MapID, 0, npc.ShowID, 0, s.deps.SprTable)
		summonNpc.Summoned, summonNpc.NoDrop = true, true

		s.world.AddNpc(summonNpc)
		summoned++
		if s.deps.MapData != nil {
			s.deps.MapData.SetImpassable(npc.MapID, sx, sy, true)
		}

		// 通知附近玩家顯示新 NPC
		for _, viewer := range nearby {
			sendNpcPack(viewer.Session, summonNpc)
		}
	}
	return summoned > 0
}

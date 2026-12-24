package system

import (
	"cmp"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

func (s *NpcAISystem) executeNpcAreaShockStun(npc *world.NpcInfo, actID int) bool {
	if npc == nil || npc.MapID == 93 {
		return false
	}
	actionID := actID
	if actionID <= 0 {
		actionID = 1
	}
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	if applier, ok := s.deps.Skill.(npcAreaShockStunApplier); ok {
		applier.ApplyNpcAreaShockStun(npc, nearby)
	}
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, byte(actionID)))
	return true
}

func (s *NpcAISystem) executeNpcAreaSilenceLikeJava(npc *world.NpcInfo, actID int) bool {
	if npc == nil || npc.MapID == 93 || s == nil || s.world == nil {
		return false
	}
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	for _, p := range nearby {
		if p == nil || p.HasBuff(64) || p.HasBuff(161) {
			continue
		}
		s.broadcastNpcAreaTargetSkillEffectLikeJava(p, 10708)
		p.Silenced = true
		p.AddBuff(&world.ActiveBuff{
			SkillID:     64,
			TicksLeft:   80,
			SetSilenced: true,
		})
	}
	actionID := actID
	if actionID <= 0 {
		actionID = 19
	}
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, byte(actionID)))
	return true
}

func (s *NpcAISystem) executeNpcAreaCancellationLikeJava(npc *world.NpcInfo, actID int) bool {
	if npc == nil || npc.MapID == 93 || s == nil || s.world == nil {
		return false
	}
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	if s.deps != nil && s.deps.Skill != nil {
		for _, p := range nearby {
			if p != nil {
				s.deps.Skill.CancelAllBuffs(p)
			}
		}
	}
	actionID := actID
	if actionID <= 0 {
		actionID = 19
	}
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, byte(actionID)))
	return true
}

func (s *NpcAISystem) executeNpcAreaWeaponBreakLikeJava(npc *world.NpcInfo, actID int) bool {
	if npc == nil || npc.MapID == 93 || s == nil || s.world == nil {
		return false
	}
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	for _, p := range nearby {
		if p == nil || p.Session == nil {
			continue
		}
		weapon := p.Equip.Weapon()
		if weapon == nil {
			continue
		}
		s.broadcastNpcAreaTargetSkillEffectLikeJava(p, mobSkillAreaWeaponBreakGfxID)
		handler.SendServerMessageArgs(p.Session, 268, itemLogName(weapon))
		applyWeaponBreakDurability(weapon, s.calcNpcWeaponBreakDurabilityDamageLikeJava(npc))
		syncEquippedFlagFromSlots(p, weapon)
		if s.deps != nil && s.deps.Items != nil {
			if itemInfo := s.deps.Items.Get(weapon.ItemID); itemInfo != nil {
				handler.SendItemStatusUpdate(p.Session, weapon, itemInfo)
			}
		}
		p.Dirty = true
	}
	actionID := actID
	if actionID <= 0 {
		actionID = 19
	}
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, byte(actionID)))
	return true
}

func (s *NpcAISystem) broadcastNpcAreaTargetSkillEffectLikeJava(target *world.PlayerInfo, gfxID int32) {
	if s == nil || s.world == nil || target == nil {
		return
	}
	viewers := s.world.GetNearbyPlayersInShow(target.X, target.Y, target.MapID, 0, target.ShowID)
	handler.BroadcastToPlayers(viewers, handler.BuildSkillEffect(target.CharID, gfxID))
}

func (s *NpcAISystem) calcNpcWeaponBreakDurabilityDamageLikeJava(npc *world.NpcInfo) int8 {
	maxDamage := 1
	if s != nil && s.deps != nil && s.deps.Npcs != nil && npc != nil {
		if template := s.deps.Npcs.Get(npc.NpcID); template != nil {
			maxDamage = int(template.INT) / 3
		}
	}
	if maxDamage < 1 {
		maxDamage = 1
	}
	return int8(world.RandInt(maxDamage) + 1)
}

func (s *NpcAISystem) executeNpcAreaPotionTurnToDamageLikeJava(npc *world.NpcInfo, actID int) bool {
	return s.executeNpcSpecialAreaStatusLikeJava(npc, actID, mobSkillPotionTurnToDamage, mobSkillPotionTurnToDamageGfxID, true)
}

func (s *NpcAISystem) executeNpcAreaPolluteWaterWaveLikeJava(npc *world.NpcInfo, actID int) bool {
	return s.executeNpcSpecialAreaStatusLikeJava(npc, actID, mobSkillPolluteWater, mobSkillPolluteWaterGfxID, false)
}

func (s *NpcAISystem) executeNpcAreaHealTurnToDamageLikeJava(npc *world.NpcInfo, actID int) bool {
	return s.executeNpcSpecialAreaStatusLikeJava(npc, actID, mobSkillHealTurnToDamage, mobSkillHealTurnToDamageGfxID, false)
}

func (s *NpcAISystem) executeNpcSpecialAreaStatusLikeJava(npc *world.NpcInfo, actID int, skillID, gfxID int32, blockDecayPotion bool) bool {
	if npc == nil || npc.MapID == 93 || s == nil || s.world == nil {
		return false
	}
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	for _, p := range nearby {
		if p == nil || p.HasBuff(mobSkillPotionTurnToDamage) || p.HasBuff(mobSkillPolluteWater) || p.HasBuff(mobSkillHealTurnToDamage) {
			continue
		}
		if blockDecayPotion && p.HasBuff(mobSkillDecayPotion) {
			continue
		}
		s.broadcastNpcAreaTargetSkillEffectLikeJava(p, gfxID)
		p.AddBuff(&world.ActiveBuff{
			SkillID:   skillID,
			TicksLeft: mobSkillSpecialAreaStatusTicks,
		})
	}
	actionID := actID
	if actionID <= 0 {
		actionID = 19
	}
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, byte(actionID)))
	return true
}

func (s *NpcAISystem) executeNpcAreaWindShackleLikeJava(npc *world.NpcInfo, actID, gfxID int) bool {
	if npc == nil || npc.MapID == 93 || s == nil || s.world == nil {
		return false
	}
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	for _, p := range nearby {
		if p == nil || p.HasBuff(167) {
			continue
		}
		s.broadcastNpcAreaTargetSkillEffectLikeJava(p, int32(gfxID))
		if p.Session != nil {
			handler.SendWindShackle(p.Session, p.CharID, 16)
		}
		p.AddBuff(&world.ActiveBuff{
			SkillID:   167,
			TicksLeft: 80,
		})
	}
	actionID := actID
	if actionID <= 0 {
		actionID = 19
	}
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, byte(actionID)))
	return true
}

func (s *NpcAISystem) executeNpcAreaDebuffLikeJava(npc *world.NpcInfo, skillID, durationSec, actID, gfxID int) bool {
	if npc == nil || npc.MapID == 93 || skillID <= 0 || s == nil || s.world == nil || s.deps == nil || s.deps.Skills == nil || s.deps.Skill == nil {
		return false
	}
	skill := s.deps.Skills.Get(int32(skillID))
	if skill == nil {
		return false
	}
	effectiveSkill := *skill
	if durationSec > 0 {
		effectiveSkill.BuffDuration = durationSec
	}
	effectGfx := int32(gfxID)
	if effectGfx <= 0 {
		effectGfx = skill.CastGfx
	}
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	for _, p := range nearby {
		if p == nil || p.HasBuff(effectiveSkill.SkillID) {
			continue
		}
		if effectiveSkill.SkillID == mobSkillDecayPotion && p.HasBuff(mobSkillPotionTurnToDamage) {
			continue
		}
		if effectGfx > 0 {
			s.broadcastNpcAreaTargetSkillEffectLikeJava(p, effectGfx)
		}
		s.deps.Skill.ApplyNpcDebuff(p, &effectiveSkill)
	}
	actionID := actID
	if actionID <= 0 {
		actionID = skill.ActionID
	}
	if actionID > 0 {
		handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, byte(actionID)))
	}
	return true
}

func (s *NpcAISystem) executeNpcAreaDecayPotionLikeJava(npc *world.NpcInfo, actID int) bool {
	if npc == nil || npc.MapID == 93 || s == nil || s.world == nil || s.deps == nil || s.deps.Skills == nil || s.deps.Skill == nil {
		return false
	}
	skill := s.deps.Skills.Get(71)
	if skill == nil {
		return false
	}
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	for _, p := range nearby {
		if p == nil || p.HasBuff(71) {
			continue
		}
		s.deps.Skill.ApplyNpcDebuff(p, skill)
	}
	actionID := actID
	if actionID <= 0 {
		actionID = 19
	}
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, byte(actionID)))
	return true
}

func (s *NpcAISystem) executeNpcAreaPoisonLikeJava(npc *world.NpcInfo, summonID int32, durationSec, actID int) bool {
	if npc == nil || npc.MapID == 93 || summonID == 0 || s == nil || s.world == nil || s.deps == nil || s.deps.Npcs == nil {
		return false
	}
	if s.deps.Npcs.Get(summonID) == nil {
		return false
	}
	if durationSec <= 0 {
		durationSec = 10
	}
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	for _, p := range nearby {
		if p == nil || isGMInvisible(p) {
			continue
		}
		spawnNpcGroundEffectLikeJava(s.world, s.deps.Npcs, npc, 0, summonID, world.GroundEffectPoisonCloud, p.X, p.Y, durationSec*groundEffectTickSec)
	}
	actionID := actID
	if actionID <= 0 {
		actionID = 1
	}
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, byte(actionID)))
	return true
}

// npcPoisonMist 在怪物前方 3×3 的格子放出毒雲 10 秒（Java: L1SkillUse 的 case 20011）。
func (s *NpcAISystem) npcPoisonMist(npc *world.NpcInfo, target *world.PlayerInfo, cmd scripting.AICommand) bool {
	skill := s.deps.Skills.Get(mobSkillPoisonMist)
	if skill == nil || !npcSkillPlayerTargetAllowedLikeJava(npc, target) || target.AbsoluteBarrier ||
		!npcSkillTargetInRangeLikeJava(npc, target, skill.Ranged) || consumeNpcSilenceForMobSkillLikeJava(npc) {
		return false
	}
	for _, sk := range s.deps.MobSkills.Get(npc.NpcID) {
		if sk.ActNo == cmd.ActNo { // 技能本身不耗魔力，要扣怪物技能表指定的量，否則會無限連放
			npc.MP = max(0, npc.MP-int32(sk.MpConsume))
		}
	}
	npc.Heading = calcNpcHeading(npc.X, npc.Y, target.X, target.Y)
	handler.BroadcastToPlayers(s.npcNearbyPlayersLikeJava(npc), handler.BuildActionGfx(npc.ID, byte(cmp.Or(cmd.ActID, skill.ActionID))))
	dx, dy := npcHeadingDX[npc.Heading], npcHeadingDY[npc.Heading]
	for ahead := int32(1); ahead <= 3; ahead++ {
		for side := int32(-1); side <= 1; side++ {
			spawnNpcGroundEffectLikeJava(s.world, s.deps.Npcs, npc, 0, poisonMistNpc, world.GroundEffectPoisonCloud,
				npc.X+ahead*dx-side*dy, npc.Y+ahead*dy+side*dx, 10*groundEffectTickSec)
		}
	}
	return true
}

func (s *NpcAISystem) executeNpcSpawnEffectLikeJava(npc *world.NpcInfo, summonID int32, durationSec, actID int) bool {
	if npc == nil || npc.MapID == 93 || summonID == 0 || s == nil || s.world == nil || s.deps == nil || s.deps.Npcs == nil {
		return false
	}
	if durationSec <= 0 {
		durationSec = 10
	}
	if _, ok := spawnNpcGroundEffectLikeJava(s.world, s.deps.Npcs, npc, 0, summonID, world.GroundEffectNpcEffect, npc.X, npc.Y, durationSec*groundEffectTickSec); !ok {
		return false
	}
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	actionID := actID
	if actionID <= 0 {
		actionID = 1
	}
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, byte(actionID)))
	return true
}

func (s *NpcAISystem) executeNpcAreaCurseParalyzeLikeJava(npc *world.NpcInfo, actID int) bool {
	if npc == nil || npc.MapID == 93 || s == nil || s.world == nil {
		return false
	}
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	for _, p := range nearby {
		if p == nil || p.Session == nil || p.Paralyzed || p.CurseType != 0 || p.HasBuff(157) || p.HasBuff(50) || p.HasBuff(80) {
			continue
		}
		p.CurseType = 1
		p.CurseTicksLeft = mobSkillCurseParalyzeDelayTicks
		s.broadcastNpcAreaTargetPoisonLikeJava(p, 2)
		handler.SendServerMessage(p.Session, 212)
	}
	actionID := actID
	if actionID <= 0 {
		actionID = 19
	}
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, byte(actionID)))
	return true
}

func (s *NpcAISystem) broadcastNpcAreaTargetPoisonLikeJava(target *world.PlayerInfo, poisonType byte) {
	if s == nil || s.world == nil || target == nil {
		return
	}
	viewers := s.world.GetNearbyPlayersInShow(target.X, target.Y, target.MapID, 0, target.ShowID)
	handler.BroadcastToPlayers(viewers, handler.BuildPoison(target.CharID, poisonType))
}

package system

import (
	"math/rand"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

func (s *NpcAISystem) npcNearbyPlayersLikeJava(npc *world.NpcInfo) []*world.PlayerInfo {
	if s == nil || s.world == nil || npc == nil {
		return nil
	}
	return s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
}

func (s *NpcAISystem) npcCanKeepTargetLikeJava(npc *world.NpcInfo, target *world.PlayerInfo) bool {
	if npc == nil || target == nil || target.HP <= 0 || target.Dead {
		return false
	}
	if target.MapID != npc.MapID || target.ShowID != npc.ShowID {
		return false
	}
	if chebyshev32(npc.X, npc.Y, target.X, target.Y) > 30 {
		return false
	}
	inHate := npcHasHateTarget(npc, target)
	if target.Invisible && !npc.Behavior.SeesInvisible && !inHate {
		return false
	}
	if target.AccessLevel >= 200 && !inHate {
		return false
	}
	if !inHate {
		if !s.npcHasMoveDirectionToTargetLikeJava(npc, target) {
			return false
		}
		if !s.npcHasTargetSightLikeJava(npc, target) {
			return false
		}
	}
	return true
}

func (s *NpcAISystem) npcCanAcquireTargetLikeJava(npc *world.NpcInfo, target *world.PlayerInfo) bool {
	if npc == nil || target == nil || target.HP <= 0 || target.Dead {
		return false
	}
	if target.MapID != npc.MapID || target.ShowID != npc.ShowID {
		return false
	}
	if target.AccessLevel >= 200 || target.Invisible && !npc.Behavior.SeesInvisible {
		return false
	}
	return s.npcHasMoveDirectionToTargetLikeJava(npc, target) && s.npcHasTargetSightLikeJava(npc, target)
}

func npcHasHateTarget(npc *world.NpcInfo, target *world.PlayerInfo) bool {
	if npc == nil || target == nil || npc.HateList == nil {
		return false
	}
	_, ok := npc.HateList[target.SessionID]
	return ok
}

func (s *NpcAISystem) npcHasMoveDirectionToTargetLikeJava(npc *world.NpcInfo, target *world.PlayerInfo) bool {
	if npc == nil || target == nil {
		return false
	}
	if s == nil || s.deps == nil || s.deps.MapData == nil || s.world == nil {
		return true
	}
	if npc.X == target.X && npc.Y == target.Y {
		return true
	}
	for _, c := range npcStepCandidatesToward(npc, target.X, target.Y) {
		if c.x == npc.X && c.y == npc.Y {
			continue
		}
		if !s.deps.MapData.IsInMap(npc.MapID, c.x, c.y) {
			continue
		}
		h := calcNpcHeading(npc.X, npc.Y, c.x, c.y)
		if !s.deps.MapData.IsPassable(npc.MapID, npc.X, npc.Y, int(h)) {
			continue
		}
		occupant := s.world.OccupantAt(c.x, c.y, npc.MapID)
		if occupant > 0 && occupant != target.CharID && occupant < 200_000_000 {
			continue
		}
		return true
	}
	return false
}

func (s *NpcAISystem) npcHasTargetSightLikeJava(npc *world.NpcInfo, target *world.PlayerInfo) bool {
	if npc == nil || target == nil || target.MapID != npc.MapID {
		return false
	}
	if s == nil || s.deps == nil || s.deps.MapData == nil {
		return true
	}
	return s.deps.MapData.HasLineOfSight(npc.MapID, npc.X, npc.Y, target.X, target.Y)
}

func (s *NpcAISystem) npcCanUseMobSkillAgainstTargetLikeJava(npc *world.NpcInfo, target *world.PlayerInfo) bool {
	if npc == nil || target == nil || target.HP <= 0 || target.Dead || target.MapID != npc.MapID || target.ShowID != npc.ShowID {
		return false
	}
	// Java L1NpcInstance.attack(): _mobSkill.skillUse(target) 只會在攻擊位置成立，
	// 或至少 glanceCheck(target.x, target.y) 成立時被呼叫。
	if s.deps != nil && s.deps.MapData != nil {
		return s.deps.MapData.HasLineOfSight(npc.MapID, npc.X, npc.Y, target.X, target.Y)
	}
	return true
}

func (s *NpcAISystem) npcRandomMobSkillTargetLikeJava(npc *world.NpcInfo, fallback *world.PlayerInfo, triggerRange int) *world.PlayerInfo {
	candidates := s.npcNearbyPlayersLikeJava(npc)
	valid := make([]*world.PlayerInfo, 0, len(candidates))
	for _, p := range candidates {
		if p == nil || p.HP <= 0 || p.Dead || p.MapID != npc.MapID || p.ShowID != npc.ShowID || isGMInvisible(p) {
			continue
		}
		if !npcHasHateTarget(npc, p) {
			continue
		}
		distance := chebyshev32(npc.X, npc.Y, p.X, p.Y)
		if !mobSkillTriggerDistanceLikeJava(triggerRange, distance) {
			continue
		}
		if s != nil && s.deps != nil && s.deps.MapData != nil && !s.deps.MapData.HasLineOfSight(npc.MapID, npc.X, npc.Y, p.X, p.Y) {
			continue
		}
		valid = append(valid, p)
	}
	if len(valid) == 0 {
		return fallback
	}
	return valid[rand.Intn(len(valid))]
}

func (s *NpcAISystem) npcMobSkillCompanionTargetLikeJava(npc *world.NpcInfo, triggerCompanionHP int) (*world.NpcInfo, bool) {
	if s == nil || s.world == nil || npc == nil || npc.Family == "" || triggerCompanionHP <= 0 {
		return nil, false
	}
	var selected *world.NpcInfo
	selectedRatio := int32(101)
	hasCompanion := false
	for _, other := range s.world.GetNearbyNpcsInShow(npc.X, npc.Y, npc.MapID, npc.ShowID) {
		if other == nil || other.ID == npc.ID || other.Dead || other.MaxHP <= 0 || other.Family != npc.Family {
			continue
		}
		hasCompanion = true
		ratio := (other.HP * 100) / other.MaxHP
		if ratio <= int32(triggerCompanionHP) && ratio < selectedRatio {
			selected = other
			selectedRatio = ratio
		}
	}
	return selected, hasCompanion
}

func mobSkillTriggerDistanceLikeJava(triggerRange int, distance int32) bool {
	if triggerRange < 0 {
		return distance <= int32(-triggerRange)
	}
	if triggerRange > 0 {
		return distance >= int32(triggerRange)
	}
	return false
}

func npcSkillTargetInRangeLikeJava(npc *world.NpcInfo, target *world.PlayerInfo, skillRange int) bool {
	return npc != nil && target != nil && skillReaches(npc.X, npc.Y, target.X, target.Y, skillRange)
}

// skillReaches 回報目標座標在不在技能距離內，-1 代表整個畫面。
func skillReaches(x, y, targetX, targetY int32, skillRange int) bool {
	if skillRange != -1 {
		return chebyshev32(x, y, targetX, targetY) <= int32(skillRange)
	}
	return npcTargetInScreenLikeJava(x, y, targetX, targetY)
}

func npcSkillPlayerTargetAllowedLikeJava(npc *world.NpcInfo, target *world.PlayerInfo) bool {
	if npc == nil || target == nil || target.HP <= 0 || target.Dead {
		return false
	}
	if target.MapID != npc.MapID || target.ShowID != npc.ShowID {
		return false
	}
	if isGMInvisible(target) {
		return false
	}
	return true
}

func npcTargetInScreenLikeJava(x, y, targetX, targetY int32) bool {
	dist := abs32(targetX-x) + abs32(targetY-y)
	if dist > 19 {
		return false
	}
	if dist <= 18 {
		return true
	}
	dist2 := abs32(targetX-(x-18)) + abs32(targetY-(y-18))
	return dist2 >= 19 && dist2 <= 52
}

func npcMobSkillTriggerCountReachedLikeJava(npc *world.NpcInfo, sk data.MobSkill) bool {
	if npc == nil || sk.TriggerCount <= 0 {
		return false
	}
	return npc.MobSkillUseCounts[sk.ActNo] >= sk.TriggerCount
}

func npcMobSkillReuseDelayActiveLikeJava(npc *world.NpcInfo, sk data.MobSkill) bool {
	if npc == nil || sk.ReuseDelay <= 0 || npc.MobSkillDelayTicks == nil {
		return false
	}
	return npc.MobSkillDelayTicks[sk.ActNo] > 0
}

func npcMobSkillTypeDelayActiveLikeJava(npc *world.NpcInfo, sk data.MobSkill) bool {
	if npc == nil || npc.MobSkillTypeDelayTicks == nil {
		return false
	}
	return npc.MobSkillTypeDelayTicks[sk.Type] > 0
}

package system

import (
	"math"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

// executeNpcPhysicalSkill 處理 NPC type 1 物理技能（leverage 倍率傷害）。
// Java 參考：L1MobSkillUse — type == 1 時 damage = STR * leverage / 10，
// 播放 actID 動作動畫（非魔法 GFX），走物理命中判定。
func (s *NpcAISystem) executeNpcPhysicalSkill(npc *world.NpcInfo, target *world.PlayerInfo, actID, gfxID, leverage, skillRange, areaWidth, areaHeight int) bool {
	if npc == nil || target == nil {
		return false
	}
	if skillRange > 0 && chebyshev32(npc.X, npc.Y, target.X, target.Y) > int32(skillRange) {
		return false
	}
	if !s.npcHasTargetSightLikeJava(npc, target) {
		return false
	}

	npc.Heading = calcNpcHeading(npc.X, npc.Y, target.X, target.Y)
	targets := []*world.PlayerInfo{target}
	if areaHeight > 0 {
		targets = s.npcPhysicalSkillAreaTargetsLikeJava(npc, target, areaWidth, areaHeight)
		if len(targets) == 0 {
			return false
		}
	}
	nearby := s.nearbyNpcViewersAt(npc, npc.X, npc.Y, npc.MapID)

	if gfxID > 0 {
		effData := handler.BuildSkillEffect(npc.ID, int32(gfxID))
		handler.BroadcastToPlayers(nearby, effData)
	}

	for _, hitTarget := range targets {
		if hitTarget == nil {
			continue
		}
		res := s.deps.Scripting.CalcNpcMelee(scripting.CombatContext{
			AttackerLevel:  int(npc.Level),
			AttackerSTR:    int(npc.STR),
			AttackerDEX:    int(npc.DEX),
			AttackerWeapon: int(npc.AtkDmg),
			TargetAC:       int(hitTarget.AC),
			TargetLevel:    int(hitTarget.Level),
		})

		if !res.IsHit {
			if hitTarget.CharID == target.CharID {
				handler.BroadcastToPlayers(nearby, buildNpcAttackWithAction(npc.ID, target.CharID, 0, npc.Heading, actID))
			}
			continue
		}

		damage := int32(res.Damage)
		if leverage > 0 {
			// yiwei mobskill type 1 可用 leverage 覆寫物理技能倍率。
			damage = int32(npc.STR) * int32(leverage) / 10
		}
		if damage < 1 {
			damage = 1
		}
		damage = applyImmuneToHarmDamage(hitTarget, damage)
		damage = applyReductionArmorDamage(hitTarget, damage, false)

		if hitTarget.CharID == target.CharID {
			handler.BroadcastToPlayers(nearby, buildNpcAttackWithAction(npc.ID, target.CharID, damage, npc.Heading, actID))
		}

		if hitTarget.Sleeped {
			hitTarget.Sleeped = false
			hitTarget.RemoveBuff(62)
			hitTarget.RemoveBuff(66)
			hitTarget.RemoveBuff(103)
			handler.SendParalysis(hitTarget.Session, handler.SleepRemove)
		}

		hitTarget.HP -= int32(damage)
		hitTarget.Dirty = true
		if hitTarget.HP <= 0 {
			hitTarget.HP = 0
			if s.deps != nil && s.deps.Death != nil {
				s.deps.Death.KillPlayer(hitTarget)
			}
			if hitTarget.SessionID == npc.AggroTarget {
				npc.AggroTarget = 0
			}
			continue
		}
		sendHPUpdate(hitTarget.Session, hitTarget.HP, hitTarget.MaxHP)
	}
	return true
}

func (s *NpcAISystem) npcPhysicalSkillAreaTargetsLikeJava(npc *world.NpcInfo, target *world.PlayerInfo, areaWidth, areaHeight int) []*world.PlayerInfo {
	if s == nil || s.world == nil || npc == nil || target == nil || areaHeight <= 0 {
		return nil
	}
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	result := make([]*world.PlayerInfo, 0, len(nearby))
	for _, p := range nearby {
		if p == nil || p.Dead || isGMInvisible(p) {
			continue
		}
		if !npcPhysicalSkillBoxContainsLikeJava(npc, p, npc.Heading, areaWidth, areaHeight) {
			continue
		}
		if s.deps != nil && s.deps.MapData != nil && !s.deps.MapData.HasLineOfSight(npc.MapID, npc.X, npc.Y, p.X, p.Y) {
			continue
		}
		result = append(result, p)
	}
	return result
}

func npcPhysicalSkillBoxContainsLikeJava(npc *world.NpcInfo, target *world.PlayerInfo, heading int16, width, height int) bool {
	if npc == nil || target == nil || target.MapID != npc.MapID || height <= 0 {
		return false
	}
	if npc.X == target.X && npc.Y == target.Y {
		return true
	}
	if heading < 0 || heading > 7 {
		heading = 0
	}
	headingRotate := [8]int{6, 7, 0, 1, 2, 3, 4, 5}
	theta := float64(headingRotate[heading]) * math.Pi / 4
	cosTheta := math.Cos(theta)
	sinTheta := math.Sin(theta)
	x1 := target.X - npc.X
	y1 := target.Y - npc.Y
	rotX := int(math.Round(float64(x1)*cosTheta + float64(y1)*sinTheta))
	rotY := int(math.Round(-float64(x1)*sinTheta + float64(y1)*cosTheta))
	distance := int(chebyshev32(npc.X, npc.Y, target.X, target.Y))
	return rotX > 0 && distance <= height && rotY >= -width && rotY <= width
}

func (s *NpcAISystem) npcCanAttackPosition(npc *world.NpcInfo, target *world.PlayerInfo) bool {
	if npc == nil || target == nil || target.Dead || target.MapID != npc.MapID || target.ShowID != npc.ShowID {
		return false
	}
	attackRange := int(npc.Ranged)
	if attackRange <= 0 {
		attackRange = 1
	}
	if chebyshev32(npc.X, npc.Y, target.X, target.Y) > int32(attackRange) {
		return false
	}
	return s.npcHasTargetSightLikeJava(npc, target)
}

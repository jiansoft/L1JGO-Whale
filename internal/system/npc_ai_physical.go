package system

import (
	"math"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// executeNpcPhysicalSkill 處理 NPC type 1 物理技能（leverage 倍率傷害）。
// Java 參考：L1MobSkillUse — type == 1 時傷害 = 怪物的攻擊傷害 * leverage / 10，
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
		targets = s.npcPhysicalSkillAreaTargetsLikeJava(npc, areaWidth, areaHeight)
		if len(targets) == 0 {
			return false
		}
	}
	nearby := s.nearbyNpcViewersAt(npc, npc.X, npc.Y, npc.MapID)

	if gfxID > 0 {
		effData := handler.BuildSkillEffect(npc.ID, int32(gfxID))
		handler.BroadcastToPlayers(nearby, effData)
	}

	for _, p := range targets {
		damage, hit := s.npcPhysicalSkillDamage(npc, p, leverage)
		if p.CharID == target.CharID {
			handler.BroadcastToPlayers(nearby, buildNpcAttackWithAction(npc.ID, target.CharID, damage, npc.Heading, actID))
		}
		if hit {
			s.npcPhysicalSkillHurts(npc, p, damage)
		}
	}
	if areaHeight > 0 {
		s.strikeCompanionsInBox(npc, 0, leverage, areaWidth, areaHeight)
	}
	return true
}

// npcPhysicalSkillDamage 計算物理技能對玩家的傷害，以及有沒有打中。
func (s *NpcAISystem) npcPhysicalSkillDamage(npc *world.NpcInfo, target *world.PlayerInfo, leverage int) (damage int32, hit bool) {
	res := s.deps.Scripting.CalcNpcMelee(npcAttackContext(npc, target))
	if !res.IsHit || target.AbsoluteBarrier {
		return 0, false
	}
	if leverage > 0 {
		strike := monsterStrike(npc)
		strike.bonus = npc.CurrentDmgBonus()
		if npc.Level < 10 {
			strike.bonus += 10 // 低等怪物打玩家時多 10 點
		}
		damage = strike.damage(leverage)
	} else {
		damage = npcNightDamage(npc, int32(res.Damage), world.GameTimeNow().IsNight())
	}
	damage = max(1, applyNpcWeaponBreakDamage(npc, damage))
	damage = applyImmuneToHarmDamage(target, damage)
	return applyReductionArmorDamage(target, damage, false), true
}

// npcPhysicalSkillHurts 讓玩家承受物理技能的傷害：叫醒、扣血，血量歸零就死亡。
func (s *NpcAISystem) npcPhysicalSkillHurts(npc *world.NpcInfo, target *world.PlayerInfo, damage int32) {
	if target.Sleeped {
		target.Sleeped = false
		target.RemoveBuff(62)
		target.RemoveBuff(66)
		target.RemoveBuff(103)
		handler.SendParalysis(target.Session, handler.SleepRemove)
	}

	target.HP -= damage
	target.Dirty = true
	if target.HP <= 0 {
		target.HP = 0
		if s.deps.Death != nil {
			s.deps.Death.KillPlayer(target)
		}
		if target.SessionID == npc.AggroTarget {
			npc.AggroTarget = 0
		}
		return
	}
	sendHPUpdate(target.Session, target.HP, target.MaxHP)
}

func (s *NpcAISystem) npcPhysicalSkillAreaTargetsLikeJava(npc *world.NpcInfo, areaWidth, areaHeight int) []*world.PlayerInfo {
	if s == nil || s.world == nil || npc == nil || areaHeight <= 0 {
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
	return npc != nil && target != nil && target.MapID == npc.MapID && npcBoxContains(npc, target.X, target.Y, heading, width, height)
}

// npcBoxContains 回報座標在不在怪物面前寬 width、深 height 的方框裡。
func npcBoxContains(npc *world.NpcInfo, x, y int32, heading int16, width, height int) bool {
	if height <= 0 {
		return false
	}
	if npc.X == x && npc.Y == y {
		return true
	}
	if heading < 0 || heading > 7 {
		heading = 0
	}
	headingRotate := [8]int{6, 7, 0, 1, 2, 3, 4, 5}
	theta := float64(headingRotate[heading]) * math.Pi / 4
	cosTheta := math.Cos(theta)
	sinTheta := math.Sin(theta)
	x1 := x - npc.X
	y1 := y - npc.Y
	rotX := int(math.Round(float64(x1)*cosTheta + float64(y1)*sinTheta))
	rotY := int(math.Round(-float64(x1)*sinTheta + float64(y1)*cosTheta))
	distance := int(chebyshev32(npc.X, npc.Y, x, y))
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

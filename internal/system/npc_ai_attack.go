package system

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

// ---------- NPC Combat ----------

func (s *NpcAISystem) npcMeleeAttack(npc *world.NpcInfo, target *world.PlayerInfo) {
	if !s.npcCanAttackPosition(npc, target) {
		return
	}

	// 目標絕對屏障：免疫所有傷害（Java: L1AttackNpc.dmg0）
	if target.AbsoluteBarrier {
		npc.AggroTarget = 0 // NPC 無法攻擊屏障目標，清除仇恨
		return
	}

	// 被攻擊時解除睡眠
	if target.Sleeped {
		target.Sleeped = false
		target.RemoveBuff(62)
		target.RemoveBuff(66)
		target.RemoveBuff(103)
		handler.SendParalysis(target.Session, handler.SleepRemove)
	}

	npc.Heading = calcNpcHeading(npc.X, npc.Y, target.X, target.Y)

	res := s.deps.Scripting.CalcNpcMelee(npcAttackContext(npc, target))

	damage := int32(res.Damage)
	if !res.IsHit || damage < 0 || playerEncased(target) {
		damage = 0
	}
	damage = npcNightDamage(npc, damage, world.GameTimeNow().IsNight())
	damage = applyNpcWeaponBreakDamage(npc, damage)
	damage = applyImmuneToHarmDamage(target, damage)
	damage = applyReductionArmorDamage(target, damage, false)

	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)

	// 反擊屏障（skill 91）：近戰攻擊時機率觸發反彈
	// Java 參考: L1AttackNpc.calcDamage() — 檢查 target.hasSkillEffect(COUNTER_BARRIER)
	// Java probability 公式（L1MagicPc.java:670-674 case COUNTER_BARRIER）：
	//   probability = l1skills.probabilityValue (SQL=25) + (target.Level - npc.Level) + COUNTER_BARRIER_ROM (33)
	// 即 58 + lvlDiff。yiwei 預設 `各職業技能相關設置.properties:13 COUNTER_BARRIER_ROM = 33`，
	// skill 91 SQL probability_value=25。
	if damage > 0 && target.HasBuff(91) {
		prob := 25 + int(target.Level) - int(npc.Level) + 33
		if world.RandInt(100)+1 <= prob {
			// 計算反彈傷害（Java: calcCounterBarrierDamage — NPC 版本：(STR + Level) << 1）
			cbDmg := int32((npc.CurrentSTR() + int(npc.Level)) << 1)
			// 套用設定倍率（Java: ConfigSkill.COUNTER_BARRIER_DMG = 1.5）
			cbDmg = cbDmg * 3 / 2
			if cbDmg > 0 {
				// 播放反擊屏障觸發特效（GFX 10710）
				handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, 10710))
				// 原始攻擊傷害歸零
				damage = 0
				if !npcDamageBlockedBySkm0LikeJava(npc) {
					// 反彈傷害施加在 NPC 身上
					npc.HP -= cbDmg
					if npc.HP < 0 {
						npc.HP = 0
					}
					// 如果 NPC 被反彈殺死
					if npc.HP <= 0 {
						hpData := handler.BuildHpMeter(npc.ID, 0)
						handler.BroadcastToPlayers(nearby, hpData)
						handleNpcDeath(npc, target, nearby, s.deps)
						return
					}
					// 廣播 NPC HP 條
					hpRatio := int16(0)
					if npc.MaxHP > 0 {
						hpRatio = int16((npc.HP * 100) / npc.MaxHP)
					}
					handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, hpRatio))
				}
			}
		}
	}

	// 致命身軀（skill 191）：NPC 近戰 23% 機率反彈 40 傷害給 NPC
	// 對齊 Java `L1PcInstance.java:2788-2796` else-if `attackNpc != null` 分支：
	// 在 CounterBarrier 後檢查，若觸發 → NPC 扣 40 HP，原始傷害歸零。
	if newDmg, reflected := mortalBodyReflectFromNpc(target, npc, damage, nearby); reflected {
		damage = newDmg
		if npc.HP <= 0 {
			hpData := handler.BuildHpMeter(npc.ID, 0)
			handler.BroadcastToPlayers(nearby, hpData)
			handleNpcDeath(npc, target, nearby, s.deps)
			return
		}
		hpRatio := int16(0)
		if npc.MaxHP > 0 {
			hpRatio = int16((npc.HP * 100) / npc.MaxHP)
		}
		handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, hpRatio))
	}

	atkData := buildNpcAttackWithAction(npc.ID, target.CharID, damage, npc.Heading, int(npc.WeaponStatus)+data.ActAttack)
	handler.BroadcastToPlayers(nearby, atkData)

	if damage <= 0 {
		return
	}

	hurtPlayer(s.deps, target, int32(damage))
	if target.HP <= 0 {
		// 守衛擊殺：PK count -1 + 清除通緝（Java L1PcInstance:7393）
		if npc.Impl == "L1Guard" && target.PKCount > 0 {
			target.PKCount--
			target.WantedTicks = 0
		}
		s.deps.Death.KillPlayer(target)
		npc.AggroTarget = 0
		return
	}
	sendHPUpdate(target.Session, target.HP, target.MaxHP)

	// 怪物施毒判定（Java L1AttackNpc.addNpcPoisonAttack）
	if npc.PoisonAtk > 0 {
		ApplyNpcPoisonAttack(npc, target, s.world, s.deps)
	}
}

func (s *NpcAISystem) npcRangedAttack(npc *world.NpcInfo, target *world.PlayerInfo) {
	if !s.npcCanAttackPosition(npc, target) {
		return
	}

	// 目標絕對屏障：免疫所有傷害
	if target.AbsoluteBarrier {
		npc.AggroTarget = 0
		return
	}

	// 被攻擊時解除睡眠
	if target.Sleeped {
		target.Sleeped = false
		target.RemoveBuff(62)
		target.RemoveBuff(66)
		target.RemoveBuff(103)
		handler.SendParalysis(target.Session, handler.SleepRemove)
	}

	npc.Heading = calcNpcHeading(npc.X, npc.Y, target.X, target.Y)
	targetDodge := 0
	if npc.Ranged >= 10 && chebyshev32(npc.X, npc.Y, target.X, target.Y) >= 2 {
		targetDodge = int(calcPlayerErLikeYiwei(target))
	}

	ctx := npcAttackContext(npc, target)
	ctx.TargetDodge = targetDodge
	res := s.deps.Scripting.CalcNpcRanged(ctx)

	damage := int32(res.Damage)
	if !res.IsHit || damage < 0 || playerEncased(target) {
		damage = 0
	}
	damage = npcNightDamage(npc, damage, world.GameTimeNow().IsNight())
	damage = applyNpcWeaponBreakDamage(npc, damage)
	damage = applyImmuneToHarmDamage(target, damage)
	damage = applyReductionArmorDamage(target, damage, false)

	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	rngData := buildNpcRangedAttack(npc.ID, target.CharID, damage, npc.Heading,
		npc.X, npc.Y, target.X, target.Y)
	handler.BroadcastToPlayers(nearby, rngData)

	if damage <= 0 {
		return
	}

	hurtPlayer(s.deps, target, int32(damage))
	if target.HP <= 0 {
		// 守衛擊殺：PK count -1 + 清除通緝（Java L1PcInstance:7393）
		if npc.Impl == "L1Guard" && target.PKCount > 0 {
			target.PKCount--
			target.WantedTicks = 0
		}
		s.deps.Death.KillPlayer(target)
		npc.AggroTarget = 0
		return
	}
	sendHPUpdate(target.Session, target.HP, target.MaxHP)

	// 怪物施毒判定（Java L1AttackNpc.addNpcPoisonAttack）
	if npc.PoisonAtk > 0 {
		ApplyNpcPoisonAttack(npc, target, s.world, s.deps)
	}
}

// executeNpcSkill handles an NPC using a skill on a player.
// leverage > 0 表示 type 1 物理技能，傷害 = STR * leverage / 10。
func (s *NpcAISystem) executeNpcSkill(npc *world.NpcInfo, target *world.PlayerInfo, skillID, actID, gfxID, leverage int) bool {
	if npc == nil || target == nil {
		return false
	}
	skill := s.deps.Skills.Get(int32(skillID))
	if skill == nil {
		s.npcMeleeAttack(npc, target)
		return false
	}
	targetNone := skill.Target == "none"
	if !targetNone {
		if !npcSkillPlayerTargetAllowedLikeJava(npc, target) {
			return false
		}

		// Java L1SkillUse.isTarget(): most NPC target skills fail before runSkill on Absolute Barrier.
		if target.AbsoluteBarrier {
			return false
		}
	}

	if consumeNpcSilenceForMobSkillLikeJava(npc) {
		return false
	}

	// Java L1SkillUse.makeTargetList(): NPC target skills must still pass the skill table range.
	if !targetNone && !npcSkillTargetInRangeLikeJava(npc, target, skill.Ranged) {
		return false
	}

	// Consume MP
	if skill.MpConsume > 0 {
		npc.MP -= int32(skill.MpConsume)
		if npc.MP < 0 {
			npc.MP = 0
		}
	}

	effectTargetID := target.CharID
	effectTargetX, effectTargetY := target.X, target.Y
	if targetNone {
		effectTargetID = npc.ID
		effectTargetX, effectTargetY = npc.X, npc.Y
	}

	npc.Heading = calcNpcHeading(npc.X, npc.Y, effectTargetX, effectTargetY)
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	areaCenterX, areaCenterY := effectTargetX, effectTargetY

	// Spell visual effect: mob-specific gfx_id takes priority, fallback to skill's CastGfx
	gfx := skill.CastGfx
	if gfxID > 0 {
		gfx = int32(gfxID)
	}

	// Determine if this is a magic projectile (has dice/damage) or physical/buff skill
	isMagicProjectile := skill.DamageValue > 0 || skill.DamageDice > 0

	if isMagicProjectile {
		// LOS 檢查（Java: L1SkillUse — glanceCheck）
		if s.deps.MapData != nil && !s.deps.MapData.HasLineOfSight(npc.MapID, npc.X, npc.Y, effectTargetX, effectTargetY) {
			return false // 視線被牆阻擋
		}
		if skill.Area > 0 {
			// AoE 技能：傷害範圍內所有玩家
			useType := byte(8)
			// 先對主目標發送技能動畫
			skillAtkData := buildNpcUseAttackSkill(npc.ID, effectTargetID,
				0, npc.Heading, gfx, useType,
				npc.X, npc.Y, effectTargetX, effectTargetY)
			handler.BroadcastToPlayers(nearby, skillAtkData)

			s.npcAreaMagic(npc, skill, leverage, areaCenterX, areaCenterY, nearby)
		} else {
			// 單目標魔法攻擊
			sctx := npcSkillContextOn(npc, target, skill)
			res := s.deps.Scripting.CalcSkillDamage(sctx)
			damage := int32(res.Damage)
			if damage < 1 {
				damage = 1
			}
			damage = applyNpcMagicLeverageLikeJava(damage, leverage)
			damage = applyImmuneToHarmDamage(target, damage)
			damage = applyReductionArmorDamage(target, damage, false)
			damage = applyDragonEyeMagicDamageReductionLikeYiwei(target, damage, world.RandInt(100), nearby)
			if playerEncased(target) {
				damage = 0
			}
			if skill.SkillID == mobSkillLindviorSkySpiked {
				broadcastNpcLindviorSkySpikedEffectLikeJava(npc, target.X, target.Y, nearby)
			}

			skillAtkData := buildNpcUseAttackSkill(npc.ID, target.CharID,
				int16(damage), npc.Heading, gfx, 6,
				npc.X, npc.Y, target.X, target.Y)
			handler.BroadcastToPlayers(nearby, skillAtkData)

			hurtPlayer(s.deps, target, int32(damage))
			if target.HP <= 0 {
				s.deps.Death.KillPlayer(target)
				npc.AggroTarget = 0
				return true
			}
			sendHPUpdate(target.Session, target.HP, target.MaxHP)
		}
	} else {
		// 非傷害技能（debuff）：發送特效 + 套用 debuff 狀態
		if skill.SkillID == 87 {
			if applier, ok := s.deps.Skill.(npcShockStunApplier); ok {
				shockSkill := *skill
				if actID > 0 {
					shockSkill.ActionID = actID
				}
				if gfxID > 0 {
					shockSkill.CastGfx = int32(gfxID)
				}
				applier.ApplyNpcShockStun(npc, target, &shockSkill, leverage)
				return true
			}
		}
		if gfx > 0 {
			effectID := target.CharID
			if targetNone {
				effectID = npc.ID
			}
			effData := handler.BuildSkillEffect(effectID, gfx)
			handler.BroadcastToPlayers(nearby, effData)
		}
		if targetNone && s.executeNpcKirtasBarrierLikeJava(npc, skill.SkillID, nearby) {
			return true
		}
		// 透過 SkillManager 套用 buff/debuff 效果（麻痺、睡眠、減速等）
		if s.deps.Skill != nil && !resistsMonsterStatus(target, skill.SkillID) {
			s.deps.Skill.ApplyNpcDebuff(target, skill)
		}
	}
	return true
}

// skillContext 是怪物、寵物或召喚獸施法傷害的計算資料，目標的部分由呼叫端填。
func skillContext(skill *data.SkillInfo, level, str, dex int) scripting.SkillDamageContext {
	return scripting.SkillDamageContext{
		SkillID:         int(skill.SkillID),
		DamageValue:     skill.DamageValue,
		DamageDice:      skill.DamageDice,
		DamageDiceCount: skill.DamageDiceCount,
		SkillLevel:      skill.SkillLevel,
		Attr:            skill.Attr,
		AttackerLevel:   level,
		AttackerSTR:     str,
		AttackerDEX:     dex,
	}
}

func npcSkillContext(npc *world.NpcInfo, skill *data.SkillInfo) scripting.SkillDamageContext {
	return skillContext(skill, int(npc.Level), npc.CurrentSTR(), npc.CurrentDEX())
}

func npcSkillContextOn(npc *world.NpcInfo, target *world.PlayerInfo, skill *data.SkillInfo) scripting.SkillDamageContext {
	ctx := npcSkillContext(npc, skill)
	ctx.TargetAC, ctx.TargetLevel, ctx.TargetMR = int(target.AC), int(target.Level), int(handler.TotalMR(target))
	ctx.TargetFireRes, ctx.TargetWaterRes = int(target.FireRes), int(target.WaterRes)
	ctx.TargetWindRes, ctx.TargetEarthRes = int(target.WindRes), int(target.EarthRes)
	return ctx
}

// npcAreaMagic 讓怪物的範圍魔法打到中心附近的玩家、寵物與召喚獸，每個目標各自計算傷害。
func (s *NpcAISystem) npcAreaMagic(npc *world.NpcInfo, skill *data.SkillInfo, leverage int, x, y int32, nearby []*world.PlayerInfo) {
	reaches := func(tx, ty int32) bool {
		return chebyshev32(x, y, tx, ty) <= int32(skill.Area) && (skill.Through || s.npcSeesPoint(npc, tx, ty))
	}
	for _, p := range nearby {
		if !npcSkillPlayerTargetAllowedLikeJava(npc, p) || playerDamageBlockedBySkm0LikeJava(p) || !reaches(p.X, p.Y) {
			continue
		}
		if skill.SkillID == mobSkillLindviorSkySpiked {
			broadcastNpcLindviorSkySpikedEffectLikeJava(npc, p.X, p.Y, nearby)
		}
		damage := max(1, int32(s.deps.Scripting.CalcSkillDamage(npcSkillContextOn(npc, p, skill)).Damage))
		damage = applyNpcMagicLeverageLikeJava(damage, leverage)
		damage = applyDragonEyeMagicDamageReductionLikeYiwei(p, damage, world.RandInt(100), nearby)
		hurtPlayer(s.deps, p, damage)
		if p.HP > 0 {
			sendHPUpdate(p.Session, p.HP, p.MaxHP)
			continue
		}
		s.deps.Death.KillPlayer(p)
		if p.SessionID == npc.AggroTarget {
			npc.AggroTarget = 0
		}
	}
	for _, c := range nearbyCompanions(s.world, npc.X, npc.Y, npc.MapID, npc.ShowID) {
		if reaches(c.x, c.y) {
			woundCompanion(s.deps, c, npc.ID, s.npcMagicDamageToCompanion(npc, c, skill, leverage))
		}
	}
}

func broadcastNpcLindviorSkySpikedEffectLikeJava(npc *world.NpcInfo, targetX, targetY int32, nearby []*world.PlayerInfo) {
	gfx := npcLindviorSkySpikedEffectGfxLikeJava(calcNpcHeading(npc.X, npc.Y, targetX, targetY))
	if gfx == 0 {
		return
	}
	handler.BroadcastToPlayers(nearby, buildEffectLocation(targetX, targetY, gfx))
}

func npcLindviorSkySpikedEffectGfxLikeJava(dir int16) int32 {
	switch dir {
	case 3, 4:
		return 7987
	case 5:
		return 8050
	case 6, 7:
		return 8051
	default:
		return 0
	}
}

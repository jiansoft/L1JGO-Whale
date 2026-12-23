package system

import (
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

	res := s.deps.Scripting.CalcNpcMelee(scripting.CombatContext{
		AttackerLevel:  int(npc.Level),
		AttackerSTR:    int(npc.STR),
		AttackerDEX:    int(npc.DEX),
		AttackerWeapon: int(npc.AtkDmg),
		TargetAC:       int(target.AC),
		TargetLevel:    int(target.Level),
	})

	damage := int32(res.Damage)
	if !res.IsHit || damage < 0 {
		damage = 0
	}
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
			cbDmg := int32((int(npc.STR) + int(npc.Level)) << 1)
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
						npc.AggroTarget = 0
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
			npc.AggroTarget = 0
			return
		}
		hpRatio := int16(0)
		if npc.MaxHP > 0 {
			hpRatio = int16((npc.HP * 100) / npc.MaxHP)
		}
		handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, hpRatio))
	}

	atkData := buildNpcAttack(npc.ID, target.CharID, damage, npc.Heading)
	handler.BroadcastToPlayers(nearby, atkData)

	if damage <= 0 {
		return
	}

	target.HP -= int32(damage)
	target.Dirty = true
	if target.HP <= 0 {
		target.HP = 0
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

	res := s.deps.Scripting.CalcNpcRanged(scripting.CombatContext{
		AttackerLevel:  int(npc.Level),
		AttackerSTR:    int(npc.STR),
		AttackerDEX:    int(npc.DEX),
		AttackerWeapon: int(npc.AtkDmg),
		TargetAC:       int(target.AC),
		TargetLevel:    int(target.Level),
		TargetDodge:    targetDodge,
	})

	damage := int32(res.Damage)
	if !res.IsHit || damage < 0 {
		damage = 0
	}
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

	target.HP -= int32(damage)
	target.Dirty = true
	if target.HP <= 0 {
		target.HP = 0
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

			// 對範圍內每個玩家獨立計算傷害
			area := int32(skill.Area)
			for _, p := range nearby {
				if !npcSkillPlayerTargetAllowedLikeJava(npc, p) || p.AbsoluteBarrier {
					continue
				}
				if !skill.Through && s.deps.MapData != nil && !s.deps.MapData.HasLineOfSight(npc.MapID, npc.X, npc.Y, p.X, p.Y) {
					continue
				}
				if chebyshev32(areaCenterX, areaCenterY, p.X, p.Y) > area {
					continue
				}
				if skill.SkillID == mobSkillLindviorSkySpiked {
					broadcastNpcLindviorSkySpikedEffectLikeJava(npc, p.X, p.Y, nearby)
				}
				sctx := scripting.SkillDamageContext{
					SkillID:         int(skill.SkillID),
					DamageValue:     skill.DamageValue,
					DamageDice:      skill.DamageDice,
					DamageDiceCount: skill.DamageDiceCount,
					SkillLevel:      skill.SkillLevel,
					Attr:            skill.Attr,
					AttackerLevel:   int(npc.Level),
					AttackerSTR:     int(npc.STR),
					AttackerDEX:     int(npc.DEX),
					TargetAC:        int(p.AC),
					TargetLevel:     int(p.Level),
					TargetMR:        int(handler.TotalMR(p)),
					TargetFireRes:   int(p.FireRes),
					TargetWaterRes:  int(p.WaterRes),
					TargetWindRes:   int(p.WindRes),
					TargetEarthRes:  int(p.EarthRes),
				}
				res := s.deps.Scripting.CalcSkillDamage(sctx)
				dmg := int32(res.Damage)
				if dmg < 1 {
					dmg = 1
				}
				dmg = applyNpcMagicLeverageLikeJava(dmg, leverage)
				dmg = applyDragonEyeMagicDamageReductionLikeYiwei(p, dmg, world.RandInt(100), nearby)
				p.HP -= int32(dmg)
				p.Dirty = true
				if p.HP <= 0 {
					p.HP = 0
					s.deps.Death.KillPlayer(p)
					if p.SessionID == npc.AggroTarget {
						npc.AggroTarget = 0
					}
				} else {
					sendHPUpdate(p.Session, p.HP, p.MaxHP)
				}
			}
		} else {
			// 單目標魔法攻擊
			sctx := scripting.SkillDamageContext{
				SkillID:         int(skill.SkillID),
				DamageValue:     skill.DamageValue,
				DamageDice:      skill.DamageDice,
				DamageDiceCount: skill.DamageDiceCount,
				SkillLevel:      skill.SkillLevel,
				Attr:            skill.Attr,
				AttackerLevel:   int(npc.Level),
				AttackerSTR:     int(npc.STR),
				AttackerDEX:     int(npc.DEX),
				TargetAC:        int(target.AC),
				TargetLevel:     int(target.Level),
				TargetMR:        int(handler.TotalMR(target)),
				TargetFireRes:   int(target.FireRes),
				TargetWaterRes:  int(target.WaterRes),
				TargetWindRes:   int(target.WindRes),
				TargetEarthRes:  int(target.EarthRes),
			}
			res := s.deps.Scripting.CalcSkillDamage(sctx)
			damage := int32(res.Damage)
			if damage < 1 {
				damage = 1
			}
			damage = applyNpcMagicLeverageLikeJava(damage, leverage)
			damage = applyImmuneToHarmDamage(target, damage)
			damage = applyReductionArmorDamage(target, damage, false)
			damage = applyDragonEyeMagicDamageReductionLikeYiwei(target, damage, world.RandInt(100), nearby)
			if skill.SkillID == mobSkillLindviorSkySpiked {
				broadcastNpcLindviorSkySpikedEffectLikeJava(npc, target.X, target.Y, nearby)
			}

			skillAtkData := buildNpcUseAttackSkill(npc.ID, target.CharID,
				int16(damage), npc.Heading, gfx, 6,
				npc.X, npc.Y, target.X, target.Y)
			handler.BroadcastToPlayers(nearby, skillAtkData)

			target.HP -= int32(damage)
			target.Dirty = true
			if target.HP <= 0 {
				target.HP = 0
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

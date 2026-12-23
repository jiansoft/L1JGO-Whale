package system

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// ========================================================================
//  Buff 計時器
// ========================================================================

// tickPlayerBuffs 每 tick 遞減 buff 計時器並處理到期。
func (s *SkillSystem) tickPlayerBuffs(p *world.PlayerInfo) {
	if p.ActiveBuffs == nil {
		return
	}
	for skillID, buff := range p.ActiveBuffs {
		if buff.TicksLeft <= 0 {
			continue
		}
		buff.TicksLeft--
		if buff.TicksLeft <= 0 {
			if isAwakenSkill(skillID) && s.tickAwakenDrain(p, buff) {
				continue // 覺醒沒有時限，每 4 秒扣 MP 維持
			}
			s.revertBuffStats(p, buff)
			delete(p.ActiveBuffs, skillID)

			s.cancelBuffIcon(p, skillID)

			if skillID == handler.SkillShapeChange && s.deps.Polymorph != nil {
				s.deps.Polymorph.UndoPoly(p)
			}

			if buff.SetMoveSpeed > 0 {
				p.MoveSpeed = 0
				p.HasteTicks = 0
				s.sendSpeedToAll(p, 0, 0)
			}
			if buff.SetBraveSpeed > 0 {
				p.BraveSpeed = 0
				p.BraveTicks = 0
				s.sendBraveToAll(p, 0, 0)
			}

			// 麻痺/睡眠/致盲到期
			if buff.SetParalyzed {
				switch skillID {
				case 87, 508:
					handler.SendParalysis(p.Session, handler.StunRemove)
				case 157, 50, 80, 30, 194:
					handler.SendParalysis(p.Session, handler.FreezeRemove)
					// 清除灰色色調
					broadcastPlayerPoison(p, 0, s.deps)
				case 192:
					handler.SendParalysis(p.Session, handler.BindRemove)
				default:
					handler.SendParalysis(p.Session, handler.ParalysisRemove)
				}
			}
			if buff.SetSleeped {
				handler.SendParalysis(p.Session, handler.SleepRemove)
			}
			if skillID == 20 || skillID == 40 {
				handler.SendCurseBlind(p.Session, 0)
			}

			// 慎重藥水到期
			if skillID == handler.SkillStatusWisdomPotion {
				p.WisdomSP = 0
				p.WisdomTicks = 0
			}

			// 負重強化到期：更新負重顯示
			if skillID == 14 || skillID == 218 {
				handler.SendWeightUpdate(p.Session, p)
			}

			// 日光術（技能 2）：到期後更新光源
			if skillID == 2 {
				handler.UpdatePlayerLight(p, s.deps.World)
			}

			// 風之枷鎖（技能 167）：到期後清除客戶端效果
			if skillID == 167 {
				handler.SendWindShackle(p.Session, p.CharID, 0)
			}
			// 水之元氣（技能 170）：到期後送出 S_PacketBoxWaterLife 取消圖示
			// 對齊 Java L1SkillStop case 170。
			if skillID == 170 {
				handler.SendWaterLifeCancel(p.Session)
			}
			// 精準射擊（技能 174）：到期後送出 UPDATE_ER 還原客戶端 ER 顯示
			// 對齊 Java L1SkillStop case STRIKER_GALE。
			if skillID == 174 {
				handler.SendUpdateER(p.Session, calcPlayerErLikeYiwei(p))
			}

			// 法利昂覺醒（190）到期時連帶清除 Physical Power（169）
			if skillID == 190 {
				s.removeBuffAndRevert(p, 169)
			}
			if isAwakenSkill(skillID) {
				s.undoAwakenPoly(p)
			}

			if s.deps.Skills != nil {
				if sk := s.deps.Skills.Get(skillID); sk != nil && sk.SysMsgStop > 0 {
					handler.SendServerMessage(p.Session, uint16(sk.SysMsgStop))
				}
			}

			handler.SendPlayerStatus(p.Session, p)
		} else if buff.SetParalyzed && buff.TicksLeft%25 == 0 {
			// 3.80C 客戶端灰色色調會自動淡出，每 5 秒重發維持視覺
			switch skillID {
			case 157, 50, 80, 30, 194:
				broadcastPlayerPoison(p, 2, s.deps)
			}
		}
	}

	// 同步藥水倒數
	if p.HasteTicks > 0 {
		p.HasteTicks--
	}
	if p.BraveTicks > 0 {
		p.BraveTicks--
	}
	if p.WisdomTicks > 0 {
		p.WisdomTicks--
	}

	// PK 粉紅名到期
	if p.PinkNameTicks > 0 {
		p.PinkNameTicks--
		if p.PinkNameTicks <= 0 {
			p.PinkName = false
		}
	}

	// 通緝狀態到期
	if p.WantedTicks > 0 {
		p.WantedTicks--
	}
}

// ========================================================================
//  Buff 技能
// ========================================================================

// executeBuffSkill 處理治療與 buff 類技能。
func (s *SkillSystem) executeBuffSkill(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, targetID int32, textArg ...string) {
	ws := s.deps.World
	text := ""
	if len(textArg) > 0 {
		text = textArg[0]
	}

	if skill.SkillID == 116 || skill.SkillID == 118 {
		// Owner: skill_clan.go
		s.executeClanTargetSkill(sess, player, skill, targetID, "", false)
		return
	}

	// 檢查目標是否為 NPC（debuff 路徑）
	if targetID != 0 && targetID != player.CharID {
		if npc := ws.GetNpc(targetID); npc != nil && !npc.Dead {
			s.executeNpcDebuffSkill(sess, player, skill, npc)
			return
		}
	}

	// 檢查目標是否為自己的寵物/召喚物
	// Java: TARGET_TO_PET — 治療技能可對自己的寵物/召喚物生效。
	// 返生術（61、75）在 executeResurrection 處理，不會走到這裡。
	if targetID != 0 && targetID != player.CharID {
		if pet := ws.GetPet(targetID); pet != nil && pet.OwnerCharID == player.CharID {
			if !pet.Dead {
				s.healCompanion(sess, player, skill, pet.ID, &pet.HP, pet.MaxHP, pet.X, pet.Y, pet.MapID)
				return
			}
		}
		if sum := ws.GetSummon(targetID); sum != nil && sum.OwnerCharID == player.CharID {
			if !sum.Dead {
				s.healCompanion(sess, player, skill, sum.ID, &sum.HP, sum.MaxHP, sum.X, sum.Y, sum.MapID)
			}
			return
		}
	}

	target := player
	if targetID != 0 && targetID != player.CharID {
		if other := ws.GetByCharID(targetID); other != nil {
			if other.MapID != player.MapID || other.Dead || (skill.SkillID == 87 && other.ShowID != player.ShowID) {
				return
			}
			maxRange := int32(20)
			if skill.SkillID == 87 {
				maxRange = shockStunRange(skill)
			}
			if chebyshevDist(player.X, player.Y, other.X, other.Y) > maxRange {
				return
			}
			if skill.SkillID == 87 && s.shockStunLineOfSightBlocked(player, other.X, other.Y) {
				return
			}
			target = other
		} else if skill.Type&(skillTypeProbability|skillTypeCurse) != 0 {
			return // 目標已經死亡或離開，詛咒不能落到施法者自己身上
		}
	}
	if skill.SkillID == 87 && target.CharID != player.CharID && isGMInvisible(target) {
		return
	}
	if skill.SkillID == 87 && target.CharID != player.CharID && target.AbsoluteBarrier {
		return
	}

	// 魔法屏障攔截：對其他玩家施放非豁免技能時，檢查目標是否有 Counter Magic（buff 31）
	if target.CharID != player.CharID && s.tryCounterMagic(target, skill.SkillID) {
		// 技能被抵消，仍播放施法動畫但不產生效果
		nearby := s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID)
		handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(player.CharID, byte(skill.ActionID)))
		return
	}
	if skill.SkillID == 87 && target.CharID != player.CharID {
		s.queueShockStunOnAction(sess, target.CharID)
		s.clearShockStunSleepEffects(target)
		s.clearShockStunEraseMagic(target)
		if s.shockStunSafetyZoneBlocked(sess, player.MapID, player.X, player.Y, target.MapID, target.X, target.Y) {
			return
		}
		if target.HasBuff(50) || target.HasBuff(157) {
			return
		}
	}

	// 玩家 debuff MR 抗性判定：對其他玩家施放 debuff 時必須通過 MR 檢查
	if target.CharID != player.CharID && playerDebuffSkills[skill.SkillID] {
		success := false
		if skill.SkillID == 87 {
			success = s.checkShockStunPlayerSuccess(player, target)
		} else {
			success = s.checkPlayerMRResist(player, target, skill.SkillID)
		}
		if !success {
			if skill.SkillID != 87 {
				s.sendCastFail(sess)
			}
			if skill.SkillID == 87 {
				return
			}
			// 仍播放施法動畫（Java: 一般 debuff miss 會播放動畫）
			nearby := s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID)
			handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(player.CharID, byte(skill.ActionID)))
			if skill.CastGfx > 0 {
				handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
			}
			return
		}
	}

	nearby := s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID)

	// 廣播施法動畫
	if skill.SkillID != 87 {
		handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(player.CharID, byte(skill.ActionID)))
	}

	// 變形術：開啟怪物列表對話框
	if skill.SkillID == handler.SkillShapeChange {
		// Owner: skill_polymorph.go
		s.executeShapeChangePlayer(sess, player, target, skill)
		return
	}

	// 即時效果技能
	switch skill.SkillID {
	case 9: // 解毒術
		CurePoison(target, s.deps)
		if skill.CastGfx > 0 {
			handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
		}
		s.sendYiweiPostCastStatusRefresh(target)
		return

	case 11: // 毒咒 — 對玩家施加傷害毒（Java: L1DamagePoison.doInfection(attacker, target, 3000, 5)）
		if target.CharID != player.CharID {
			applyDamagePoisonToPlayer(target, sess.ID, 5, s.deps)
		}

	case 27: // 壞物術 — Owner: skill_weapon.go；破壞玩家目標已裝備武器耐久
		weapon := target.Equip.Weapon()
		if weapon != nil {
			changed := applyWeaponBreakDurability(weapon, calcWeaponBreakDurabilityDamage(player))
			handler.SendServerMessageArgs(target.Session, 268, itemLogName(weapon))
			if s.deps.Items != nil {
				if itemInfo := s.deps.Items.Get(weapon.ItemID); itemInfo != nil {
					handler.SendItemStatusUpdate(target.Session, weapon, itemInfo)
				} else {
					handler.SendItemCountUpdate(target.Session, weapon)
				}
			} else {
				handler.SendItemCountUpdate(target.Session, weapon)
			}
			if changed {
				target.Dirty = true
			}
		}

	case 20, 40: // 闇盲咒術 / 黑闇之影 — Owner: skill_status.go
		s.applyCurseBlindEffect(target, skill)
		if skill.CastGfx > 0 {
			handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
		}
		s.sendYiweiPostCastStatusRefresh(target)
		return

	case 87: // 衝擊之暈 — Owner: skill_status.go；玩家目標需要雙手劍
		if s.applyShockStunToPlayer(sess, player, target, skill, nearby) {
			return
		}

	case 33: // 木乃伊詛咒 — 對玩家施加詛咒麻痺
		if target.CharID != player.CharID && !target.Paralyzed && target.CurseType == 0 &&
			!target.HasBuff(157) && !target.HasBuff(50) && !target.HasBuff(80) {
			target.CurseType = 1
			target.CurseTicksLeft = 25
			BroadcastPlayerPoison(target, 2, s.deps)
			handler.SendServerMessage(target.Session, 212)
		}

	case 37: // 聖潔之光 — 解毒 + 解詛咒 + 解麻痺/睡眠/致盲
		CurePoison(target, s.deps)
		if target.CurseType > 0 {
			CureCurseParalysis(target, s.deps)
		}
		if target.Paralyzed {
			target.Paralyzed = false
			handler.SendParalysis(target.Session, handler.ParalysisRemove)
		}
		if target.Sleeped {
			target.Sleeped = false
			handler.SendParalysis(target.Session, handler.SleepRemove)
		}
		s.removeCurseBlindEffect(target)
		if skill.CastGfx > 0 {
			handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
		}
		s.sendYiweiPostCastStatusRefresh(target)
		return

	case 39: // 魔力奪取
		drain := int32(5 + world.RandInt(10))
		if target.MP >= drain {
			target.MP -= drain
			player.MP += drain
			if player.MP > player.MaxMP {
				player.MP = player.MaxMP
			}
			sendMpUpdate(target.Session, target)
			sendMpUpdate(sess, player)
		}

	case 44: // 魔法相消術 — 解除目標所有 buff + 毒 + 詛咒
		if target != nil {
			CurePoison(target, s.deps)
			CureCurseParalysis(target, s.deps)
			s.cancelAllBuffs(target)
		}
		// 施法時自身也解除隱身（Java: if srcpc.isInvisble() → srcpc.delInvis()）
		if player.Invisible {
			s.cancelInvisibility(player)
		}
		if target != nil {
			if skill.CastGfx > 0 {
				handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
			}
			s.sendYiweiPostCastStatusRefresh(target)
		}
		return

	case 71: // 藥水霜化術 — 通知目標無法使用藥水
		if target.CharID != player.CharID {
			handler.SendServerMessage(target.Session, 698) // "喉嚨灼熱，無法喝東西。"
		}

	case 103: // 暗黑盲咒 — Java 使用 66 睡眠效果與睡眠操作鎖
		sleepSkill := *skill
		sleepSkill.SkillID = 66
		s.applyBuffEffect(target, &sleepSkill)
		if skill.CastGfx > 0 {
			handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
		}
		s.sendYiweiPostCastStatusRefresh(target)
		return

	case 212: // 幻想 — Java skillmode/PHANTASM.java:22 對 PC `setSkillEffect(66, integer*1000)`
		// 使用 FOG_OF_SLEEPING(66) 而非 PHANTASM(212) 作為實際 buff key，讓
		// `hasSkillEffect(66)` cross-skill 查詢能正確命中（同 case 103 模式）。
		sleepSkill := *skill
		sleepSkill.SkillID = 66
		s.applyBuffEffect(target, &sleepSkill)
		if skill.CastGfx > 0 {
			handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
		}
		s.sendYiweiPostCastStatusRefresh(target)
		return

	case 113: // 精準目標 — Owner: skill_clan.go；目標狀態 + S_TrueTarget 給血盟成員
		s.applyTrueTargetEffect(player, target, skill, text)
		return

	case 133: // 弱化屬性 — Owner: skill_elemental.go
		if player.ElfAttr == 0 {
			handler.SendServerMessage(sess, 79)
			return
		}
		s.applyElementalFallDownToPlayer(player, target, skill)
		if skill.CastGfx > 0 {
			handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
		}
		s.sendYiweiPostCastStatusRefresh(target)
		return

	case 157: // 大地屏障：Java EARTH_BIND，命中後 1-12 秒凍結。
		if target.HasBuff(157) || target.Paralyzed {
			return
		}
		earthBind := *skill
		earthBind.BuffDuration = 1 + world.RandInt(12)
		s.applyBuffEffect(target, &earthBind)
		if skill.CastGfx > 0 {
			handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
		}
		s.sendYiweiPostCastStatusRefresh(target)
		return

	case 112: // 破壞盔甲（黑暗妖精 debuff）
		// Java: ARMOR_BREAK.java — 自定義機率系統，非標準 MR 判定
		if target.CharID == player.CharID {
			return // 不可對自己施放
		}
		if !s.calcArmorBreakProb(player, target) {
			s.sendCastFail(sess)
			return
		}
		// 移除舊的破壞盔甲效果（Java: killSkillEffectTimer + 重新 setSkillEffect）
		if target.HasBuff(112) {
			s.removeBuffAndRevert(target, 112)
		}
		// 套用 buff 效果（8 秒計時器）
		s.applyBuffEffect(target, skill)
		// 廣播技能音效 GFX 3400
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, 3400))
		// Buff 圖示（Java: S_PacketBoxIconAura(119, 8)）
		handler.SendIconAura(target.Session, 119, 8)
		// 成功訊息
		handler.SendGlobalChat(sess, 9, "\\f2破壞盔甲 施放成功!")
		s.sendYiweiPostCastStatusRefresh(target)
		return

	case 167: // 風之枷鎖 — 降低目標攻擊速度
		// Java: WIND_SHACKLE.java — 不可重複施加；發送 S_PacketBoxWindShackle
		if !target.HasBuff(167) {
			s.applyBuffEffect(target, skill)
			handler.SendWindShackle(target.Session, target.CharID, skill.BuffDuration)
		}
		if skill.CastGfx > 0 {
			handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
		}
		s.sendYiweiPostCastStatusRefresh(target)
		return
	}

	// 覺醒系統（185/190/195）：對齊 Java skillmode AWAKEN_ANTHARAS/FAFURION/VALAKAS
	// - 首次施放：套用屬性 buff（exclusions 由 combat/buffs.go 處理）+ 廣播音效 + 同步狀態
	// - 再施放（已有效）：僅廣播音效，不刷新計時器（Java skillmode 的 `if (!hasSkillEffect(N))` 守衛跳過 setSkillEffect/stat 修改，但 sendPacketsX8 仍執行）
	// Java 並無「再施放解除」行為（_awakeSkillId 從未被 setAwakeSkillId 設定，L1SkillUse2:1678 條件永遠為 false）
	if skill.SkillID == 185 || skill.SkillID == 190 || skill.SkillID == 195 {
		if !target.HasBuff(skill.SkillID) {
			s.applyBuffEffect(target, skill)
			// 法利昂（190）啟動時同時設定 Physical Power（169）timer（Java AWAKEN_FAFURION skillmode setSkillEffect(169)）
			if skill.SkillID == 190 {
				if sk169 := s.deps.Skills.Get(169); sk169 != nil {
					s.applyBuffEffect(target, sk169)
				}
			}
			handler.SendPlayerStatus(target.Session, target)
			if skill.SysMsgHappen > 0 {
				handler.SendServerMessage(target.Session, uint16(skill.SysMsgHappen))
			}
		}
		// 無論首次或再施放都廣播音效（Java skillmode sendPacketsX8）
		if skill.CastGfx > 0 {
			handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
		}
		return
	}

	if hasteSkillTargetBlockedLikeYiwei(target, skill.SkillID) {
		return
	}
	if slowSkillTargetBlockedLikeYiwei(target, skill.SkillID) {
		return
	}
	if s.handleOppositeMoveSpeedSkill(target, skill.SkillID) {
		return
	}

	// 治療效果
	if skill.Type == 16 || skill.DamageValue > 0 || skill.DamageDice > 0 {
		casterINT := int(player.Intel)
		casterLawful := int(player.Lawful)

		if skill.Area == -1 {
			// 範圍治療
			for _, p := range nearby {
				heal := int32(s.deps.Scripting.CalcHeal(skill.DamageValue, skill.DamageDice, skill.DamageDiceCount, casterINT, casterLawful, 10))
				heal = s.applyElfWaterHealingModifiers(p, heal)
				applyPlayerHealDeltaLikeJava(s.deps, p, heal)
			}
		} else {
			// 單目標治療
			heal := int32(s.deps.Scripting.CalcHeal(skill.DamageValue, skill.DamageDice, skill.DamageDiceCount, casterINT, casterLawful, 10))
			heal = s.applyElfWaterHealingModifiers(target, heal)
			applyPlayerHealDeltaLikeJava(s.deps, target, heal)
		}
	}

	// 套用 buff 效果
	s.applyBuffEffect(target, skill)

	// 174 STRIKER_GALE：Java `L1PcInstance.getEr()` 第 3396-3398 行對持有 STRIKER_GALE 的玩家
	// 直接 `return 0`，L1SkillUse2 第 1498 行通用 cast 路徑送出 `S_PacketBox(UPDATE_ER, getEr())`
	// 使客戶端 ER 顯示變 0。Go 端 player.Dodge 為儲存值，無 getter override，需在 174 套用後
	// 顯式送 UPDATE_ER(0)。對齊 Java 行為。
	if skill.SkillID == 174 && target.Session != nil {
		handler.SendUpdateER(target.Session, calcPlayerErLikeYiwei(target))
	}

	// 158 NATURES_TOUCH（生命之泉）：Java `L1SkillUse.java:2113-2118` 在恢復系技能清單
	// (HEAL/EXTRA_HEAL/GREATER_HEAL/FULL_HEAL/HEAL_ALL/NATURES_TOUCH/NATURES_BLESSING)
	// cast 後 `cha.removeSkillEffect(WATER_LIFE)`。其他 HEAL 類 1/19/35/49/57/164 yaml type=16
	// 走 `applyElfWaterHealingModifiers` 已處理；158 yaml type=2（buff，HPR aura），無 heal 計算
	// 路徑，需顯式在 buff cast 後移除 WATER_LIFE。
	if skill.SkillID == 158 && target.HasBuff(170) {
		s.removeBuffAndRevert(target, 170)
	}

	// 效果 GFX
	if skill.CastGfx > 0 {
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
	}

	if skill.SysMsgHappen > 0 {
		handler.SendServerMessage(target.Session, uint16(skill.SysMsgHappen))
	}
	s.sendYiweiPostCastStatusRefresh(target)
}

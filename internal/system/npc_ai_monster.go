package system

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

// ---------- Monster AI (Lua-driven) ----------

func (s *NpcAISystem) tickMonsterAI(npc *world.NpcInfo) {
	s.tickNpcDigest(npc)
	tickNpcKirtasBarrierLikeJava(npc)
	if npc.HiddenStatus != world.NpcHiddenNone {
		return
	}

	// NPC 法術中毒 tick（每 3 秒扣血）
	tickNpcPoison(npc, s.world, s.deps)
	tickNpcMobSkillDelaysLikeJava(npc)

	// 負面狀態：麻痺/暈眩/凍結/睡眠時跳過所有行動
	if npc.Paralyzed || npc.Sleeped {
		tickNpcDebuffs(npc, s.world, s.deps)
		return
	}
	// 即使沒被控也要遞減 debuff 計時器（如致盲等不影響行動的 debuff）
	tickNpcDebuffs(npc, s.world, s.deps)

	// Decrement timers
	if npc.AttackTimer > 0 {
		npc.AttackTimer--
	}
	if npc.MoveTimer > 0 {
		npc.MoveTimer--
	}

	// --- 目標檢測（含仇恨列表回退） ---
	var target *world.PlayerInfo
	if npc.AggroTarget != 0 {
		target = s.world.GetBySession(npc.AggroTarget)
		if !s.npcCanKeepTargetLikeJava(npc, target) {
			// 當前目標失效 → 從仇恨列表移除，嘗試回退到次高仇恨
			RemoveHateTarget(npc, npc.AggroTarget)
			npc.AggroTarget = 0
			target = nil
			// 嘗試仇恨列表中的下一個目標
			for {
				nextSID := GetMaxHateTarget(npc)
				if nextSID == 0 {
					break
				}
				if nextTarget := s.world.GetBySession(nextSID); s.npcCanKeepTargetLikeJava(npc, nextTarget) {
					npc.AggroTarget = nextSID
					target = nextTarget
					break
				}
				RemoveHateTarget(npc, nextSID)
			}
		}
		// 注意：不在此處檢查安全區域。被動仇恨（被攻擊）不受安全區域限制。
		// 安全區域只阻止主動索敵（agro scan），由下方處理。
		// Java 行為：隱藏之谷等新手區整張地圖都是安全區域，怪物被打一定會反擊。
	}

	// 寵物或召喚獸打得比玩家兇時，改打牠們
	foe := s.companionTarget(npc)
	if foe != nil {
		target = nil
	}

	// 沒有目標就找附近會主動攻擊的玩家
	var nearbyPlayers []*world.PlayerInfo
	if target == nil && foe == nil {
		nearbyPlayers = s.npcNearbyPlayersLikeJava(npc)
		bestDist := int32(999)
		for _, p := range nearbyPlayers {
			if !npcAttacksOnSight(npc, p) || !s.npcCanAcquireTargetLikeJava(npc, p) {
				continue
			}
			// Skip players in safety zones (Java: getZoneType() == 1)
			if s.deps.MapData != nil &&
				s.deps.MapData.IsSafetyZone(p.MapID, p.X, p.Y) {
				continue
			}
			dist := chebyshev32(npc.X, npc.Y, p.X, p.Y)
			if dist <= 8 && dist < bestDist {
				bestDist = dist
				target = p
			}
		}
		if target != nil {
			npc.AggroTarget = target.SessionID
			npc.MoveTimer = 0 // snap out of wander — react immediately
			npc.WanderDist = 0
		}
	}

	if foe == nil {
		s.updateMimic(npc, target)
	}

	if target == nil && foe == nil {
		// 附近無玩家 → 回家 + 跳過 Lua
		if len(nearbyPlayers) == 0 {
			// 無目標 + 無附近玩家 → 傳送回出生點
			if npc.X != npc.SpawnX || npc.Y != npc.SpawnY {
				s.npcTeleportHome(npc)
			}
			npc.AggroTarget = 0
			npc.PickupID = 0
			ClearHateList(npc)
			return
		}
		if s.tickNpcPickup(npc) {
			return
		}
	}

	// --- Build AIContext for Lua ---
	targetDist := int32(0)
	targetID, targetAC, targetLevel := 0, 0, 0
	targetX, targetY := int32(0), int32(0)
	canUseMobSkill := false
	switch {
	case target != nil:
		targetID, targetAC, targetLevel = int(target.CharID), target.ArmorClass(), int(target.Level)
		targetX, targetY = target.X, target.Y
		canUseMobSkill = s.npcCanUseMobSkillAgainstTargetLikeJava(npc, target)
	case foe != nil:
		targetID, targetAC, targetLevel = int(foe.id), foe.ac, int(foe.level)
		targetX, targetY = foe.x, foe.y
		canUseMobSkill = s.npcSeesPoint(npc, foe.x, foe.y)
	}
	if targetID != 0 {
		npc.PickupID = 0
		if s.npcTeleportToTarget(npc, targetX, targetY) {
			return
		}
		targetDist = chebyshev32(npc.X, npc.Y, targetX, targetY)
	}

	spawnDist := chebyshev32(npc.X, npc.Y, npc.SpawnX, npc.SpawnY)

	// Convert mob skills to Lua entries
	var mobSkills []scripting.MobSkillEntry
	if canUseMobSkill && s.deps.MobSkills != nil {
		if skills := s.deps.MobSkills.Get(npc.NpcID); skills != nil {
			mobSkills = make([]scripting.MobSkillEntry, 0, len(skills))
			for _, sk := range skills {
				if npcMobSkillReuseDelayActiveLikeJava(npc, sk) {
					continue
				}
				if npcMobSkillTypeDelayActiveLikeJava(npc, sk) {
					continue
				}
				if npcMobSkillTriggerCountReachedLikeJava(npc, sk) {
					continue
				}
				skillTargetDist := targetDist
				companionTargetID := int32(0)
				triggerCompanionHP := sk.TriggerCompanionHP
				if sk.TriggerCompanionHP > 0 {
					companion, hasCompanion := s.npcMobSkillCompanionTargetLikeJava(npc, sk.TriggerCompanionHP)
					if hasCompanion && companion == nil {
						continue
					}
					if companion != nil {
						skillTargetDist = chebyshev32(npc.X, npc.Y, companion.X, companion.Y)
						companionTargetID = companion.ID
					} else {
						triggerCompanionHP = 0
					}
				}
				entry := mobSkillEntry(sk, int(skillTargetDist))
				entry.TriggerCompanionHP, entry.CompanionTargetID = triggerCompanionHP, companionTargetID
				mobSkills = append(mobSkills, entry)
			}
		}
	}

	ctx := scripting.AIContext{
		NpcID:       int(npc.NpcID),
		X:           int(npc.X),
		Y:           int(npc.Y),
		MapID:       int(npc.MapID),
		HP:          int(npc.HP),
		MaxHP:       int(npc.MaxHP),
		MP:          int(npc.MP),
		MaxMP:       int(npc.MaxMP),
		Level:       int(npc.Level),
		AtkDmg:      int(npc.AtkDmg),
		AtkSpeed:    int(npc.AtkSpeed),
		MoveSpeed:   int(npc.MoveSpeed),
		Ranged:      int(npc.Ranged),
		Agro:        npc.Agro,
		TargetID:    targetID,
		TargetX:     int(targetX),
		TargetY:     int(targetY),
		TargetDist:  int(targetDist),
		TargetAC:    targetAC,
		TargetLevel: targetLevel,
		CanAttack:   npc.AttackTimer <= 0,
		CanMove:     npc.MoveTimer <= 0,
		Skills:      mobSkills,
		WanderDist:  npc.WanderDist,
		SpawnDist:   int(spawnDist),
	}

	// --- Call Lua AI ---
	cmds := s.deps.Scripting.RunNpcAI(ctx)

	// --- Execute commands ---
	for _, cmd := range cmds {
		if foe != nil && s.actOnCompanion(npc, foe, cmd) {
			continue
		}
		switch cmd.Type {
		case "attack":
			if target != nil {
				s.npcMeleeAttack(npc, target)
				setNpcAtkCooldown(npc)
			}
		case "ranged_attack":
			if target != nil {
				s.npcRangedAttack(npc, target)
				setNpcAtkCooldown(npc)
			}
		case "skill":
			if !canUseMobSkill {
				continue
			}
			used, mp := false, npc.MP
			if cmd.CompanionTargetID != 0 {
				used = s.executeNpcCompanionSkillLikeJava(npc, s.world.GetNpc(cmd.CompanionTargetID), cmd.SkillID, cmd.GfxID, cmd.Leverage)
			} else if cmd.ChangeTarget == 2 {
				// 自我施法（治療/加速等）
				used = s.executeNpcSelfSkill(npc, cmd.SkillID, cmd.GfxID, cmd.Leverage)
			} else {
				skillTarget := target
				if cmd.ChangeTarget == 3 {
					skillTarget = s.npcRandomMobSkillTargetLikeJava(npc, target, cmd.TriggerRange)
				}
				switch {
				case skillTarget != nil && cmd.SkillType == 1:
					used = s.executeNpcPhysicalSkill(npc, skillTarget, cmd.ActID, cmd.GfxID, cmd.Leverage, cmd.Range, cmd.AreaWidth, cmd.AreaHeight)
				case skillTarget != nil && cmd.SkillID == mobSkillPoisonMist:
					used = s.npcPoisonMist(npc, skillTarget, cmd)
				case skillTarget != nil:
					used = s.executeNpcSkill(npc, skillTarget, cmd.SkillID, cmd.ActID, cmd.GfxID, cmd.Leverage)
				case foe != nil:
					used = s.useSkillOnCompanion(npc, foe, cmd)
				}
			}
			if used && cmd.SkillType == 2 {
				npc.MP = max(0, mp-mobSkillCost(s.deps, npc.NpcID, cmd))
			}
			s.recordMobSkillSuccess(npc, cmd, used)
			if !used && foe != nil {
				s.npcAttackCompanion(npc, foe)
			}
		case "summon":
			if !canUseMobSkill {
				continue
			}
			used := s.executeNpcSummon(npc, cmd.SummonID, cmd.SummonMin, cmd.SummonMax, cmd.GfxID)
			if used && cmd.ActID > 0 {
				handler.BroadcastToPlayers(s.npcNearbyPlayersLikeJava(npc), handler.BuildActionGfx(npc.ID, byte(cmd.ActID)))
			}
			s.recordMobSkillSuccess(npc, cmd, used)
		case "poly":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcPolyLikeJava(npc, cmd.PolyID, cmd.ActID))
		case "area_shock_stun":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcAreaShockStun(npc, cmd.ActID))
		case "area_silence":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcAreaSilenceLikeJava(npc, cmd.ActID))
		case "area_cancellation":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcAreaCancellationLikeJava(npc, cmd.ActID))
		case "area_weapon_break":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcAreaWeaponBreakLikeJava(npc, cmd.ActID))
		case "area_potion_turn_to_damage":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcAreaPotionTurnToDamageLikeJava(npc, cmd.ActID))
		case "area_pollute_water_wave":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcAreaPolluteWaterWaveLikeJava(npc, cmd.ActID))
		case "area_heal_turn_to_damage":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcAreaHealTurnToDamageLikeJava(npc, cmd.ActID))
		case "area_wind_shackle":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcAreaWindShackleLikeJava(npc, cmd.ActID, cmd.GfxID))
		case "area_debuff":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcAreaDebuffLikeJava(npc, cmd.SkillID, cmd.Leverage, cmd.ActID, cmd.GfxID))
		case "area_decay_potion":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcAreaDecayPotionLikeJava(npc, cmd.ActID))
		case "area_poison":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcAreaPoisonLikeJava(npc, cmd.SummonID, cmd.Leverage, cmd.ActID))
		case "spawn_effect":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcSpawnEffectLikeJava(npc, cmd.SummonID, cmd.Leverage, cmd.ActID))
		case "area_curse_paralyze":
			if !canUseMobSkill {
				continue
			}
			s.recordMobSkillSuccess(npc, cmd, s.executeNpcAreaCurseParalyzeLikeJava(npc, cmd.ActID))
		case "flee":
			if target != nil {
				npcFleeFrom(s.world, npc, target.X, target.Y, s.deps.MapData)
				npc.MoveTimer = calcNpcMoveTicks(npc)
			}
		case "move_toward":
			if target != nil && !darknessBlocksChase(npc, target) {
				npcMoveToward(s.world, npc, target.X, target.Y, s.deps.MapData)
				npc.MoveTimer = calcNpcMoveTicks(npc)
			}
		case "wander":
			if !npc.StandStill && !s.followLeader(npc) {
				npcWander(s.world, npc, cmd.Dir, s.deps.MapData)
			}
		case "lose_aggro":
			npc.AggroTarget = 0
		}
	}
}

// followLeader 讓怪物隊員閒置時跟著隊長，離開 2 格以上才走過去（l1j-tw L1NpcInstance.noTarget）；
// 沒有隊伍或自己就是隊長時回傳 false。
func (s *NpcAISystem) followLeader(npc *world.NpcInfo) bool {
	if npc.GroupInfo == nil || npc.GroupInfo.Leader == nil || npc.GroupInfo.Leader == npc {
		return false
	}
	leader := npc.GroupInfo.Leader
	if leader.Dead || leader.MapID != npc.MapID {
		return false
	}
	if chebyshev32(npc.X, npc.Y, leader.X, leader.Y) > 2 {
		npcMoveToward(s.world, npc, leader.X, leader.Y, s.deps.MapData)
		npc.MoveTimer = calcNpcMoveTicks(npc)
	}
	return true
}

// mobSkillEntry 把技能表的一筆資料轉成 AI 決策用的格式。
func mobSkillEntry(sk data.MobSkill, targetDist int) scripting.MobSkillEntry {
	return scripting.MobSkillEntry{
		ActNo:              sk.ActNo,
		SkillID:            sk.SkillID,
		Type:               sk.Type,
		MpConsume:          sk.MpConsume,
		TriggerRandom:      sk.TriggerRandom,
		TriggerHP:          sk.TriggerHP,
		TriggerCompanionHP: sk.TriggerCompanionHP,
		TriggerRange:       sk.TriggerRange,
		TriggerCount:       sk.TriggerCount,
		ReuseDelay:         sk.ReuseDelay,
		TargetDist:         targetDist,
		Range:              sk.Range,
		AreaWidth:          sk.AreaWidth,
		AreaHeight:         sk.AreaHeight,
		ActID:              sk.ActID,
		GfxID:              sk.GfxID,
		Leverage:           sk.Leverage,
		ChangeTarget:       sk.ChangeTarget,
		SummonID:           sk.SummonID,
		SummonMin:          sk.SummonMin,
		SummonMax:          sk.SummonMax,
		PolyID:             sk.PolyID,
	}
}

package system

import (
	"cmp"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

const (
	skillFinalBurn            = int32(108)
	npcAbsoluteBarrierSkillID = int32(78)
	npcIceLanceSkillID        = int32(50)
	npcEarthBindSkillID       = int32(157)
	npcFreezingBlizzardID     = int32(80)
	dragonEyeFafurionSkillID  = int32(6685)
	dragonEyeLifeSkillID      = int32(6687)
	dragonEyeBirthSkillID     = int32(6688)
	dragonEyeFigureSkillID    = int32(6689)
	dragonEyeReductionGfxID   = int32(6320)
	skillTypeProbability      = 1
	skillTypeChange           = 2
	skillTypeCurse            = 4
	skillTypeHeal             = 16
	skillTypeRestore          = 32
	skillTurnUndead           = int32(18)
	skillHealAll              = int32(49)
	skillCounterDetection     = int32(72)
)

func npcDamageBlockedBySkm0LikeJava(npc *world.NpcInfo) bool {
	return npc != nil &&
		(npc.HasDebuff(npcAbsoluteBarrierSkillID) ||
			npc.HasDebuff(npcIceLanceSkillID) ||
			npc.HasDebuff(npcEarthBindSkillID) ||
			npc.HasDebuff(npcFreezingBlizzardID))
}

func playerDamageBlockedBySkm0LikeJava(player *world.PlayerInfo) bool {
	return player != nil && (player.AbsoluteBarrier || playerEncased(player))
}

func applyDragonEyeMagicDamageReductionLikeYiwei(target *world.PlayerInfo, damage int32, roll int, nearby []*world.PlayerInfo) int32 {
	if target == nil || damage <= 0 || roll >= 10 {
		return damage
	}
	if !target.HasBuff(dragonEyeFafurionSkillID) &&
		!target.HasBuff(dragonEyeLifeSkillID) &&
		!target.HasBuff(dragonEyeBirthSkillID) &&
		!target.HasBuff(dragonEyeFigureSkillID) {
		return damage
	}
	damage /= 2
	if len(nearby) > 0 {
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, dragonEyeReductionGfxID))
	}
	return damage
}

func (s *SkillSystem) applyNpcKirtasMirrorMagicDamageLikeJava(attacker *world.PlayerInfo, npc *world.NpcInfo, damage int32, nearby []*world.PlayerInfo) int32 {
	if attacker == nil || npc == nil || damage <= 0 || !npc.HasDebuff(mobSkillKirtasBarrier2) {
		return damage
	}
	if attacker.HP > 0 {
		hurtPlayerBy(s.deps, attacker, damage, hitter{npc: npc})
		sendHpUpdate(attacker.Session, attacker)
	}
	if len(nearby) > 0 {
		handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(attacker.CharID, 2))
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(npc.ID, 4395))
	}
	if attacker.HP <= 0 && s.deps != nil && s.deps.Death != nil {
		s.deps.Death.KillPlayer(attacker, npc.Name)
	}
	return 0
}

func (s *SkillSystem) canSkillReachTarget(caster *world.PlayerInfo, skill *data.SkillInfo, mapID int16, x, y int32) bool {
	if caster == nil || skill == nil {
		return false
	}
	if caster.MapID != mapID {
		return false
	}
	if skill.Through || skill.Type&skillTypeChange != 0 || skill.Type&skillTypeRestore != 0 {
		return true
	}
	if s == nil || s.deps == nil || s.deps.MapData == nil {
		return true
	}
	return s.deps.MapData.HasLineOfSight(caster.MapID, caster.X, caster.Y, x, y)
}

func (s *SkillSystem) executeAttackSkillOnPlayer(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, target *world.PlayerInfo) {
	if target == nil || target.CharID == player.CharID || target.Dead || isGMInvisible(target) ||
		target.MapID != player.MapID || target.ShowID != player.ShowID {
		return
	}

	if chebyshevDist(player.X, player.Y, target.X, target.Y) > attackSkillReach(skill)+2 {
		return
	}

	// 起死回生術對玩家無效
	if skill.SkillID == skillTurnUndead || !s.canSkillReachTarget(player, skill, target.MapID, target.X, target.Y) {
		s.sendCastFail(sess)
		return
	}

	player.Heading = CalcHeading(player.X, player.Y, target.X, target.Y)
	nearby := s.deps.World.GetNearbyPlayersInShow(target.X, target.Y, target.MapID, 0, target.ShowID)

	if skill.SkillID == skillFoeSlayer {
		s.executeFoeSlayerOnPlayer(sess, player, skill, target, nearby)
		return
	}

	// 三重矢（132）PvP：對齊 Java `TRIPLE_ARROW.start()` for-loop 3 次 `cha.onAction(srcpc)`，
	// 走完整 L1AttackPc PvP 弓箭流程：每發獨立命中骰、武器/箭矢/DEX_DMG/buff 加成、扣箭矢。
	// 不套用 ConfigSkill.TRIPLE_ARROW_DMG=5 倍率（Go 設計刻意捨棄該倍率以維持遊戲平衡）。
	if skill.SkillID == 132 && s.deps.PvP != nil {
		for i := 0; i < 3; i++ {
			s.deps.PvP.HandlePvPFarAttack(player, target)
			if target.Dead || target.HP <= 0 {
				break
			}
		}
		casterNearby := s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID)
		handler.BroadcastToPlayers(casterNearby, handler.BuildSkillEffect(player.CharID, 4394))
		handler.BroadcastToPlayers(casterNearby, handler.BuildSkillEffect(player.CharID, 11764))
		return
	}

	x, y := target.X, target.Y
	s.strikePlayerWithSkill(sess, player, skill, target, nearby)
	if skill.Area > 0 {
		s.spreadAttackSkill(sess, player, skill, x, y, target.CharID, nearby)
	}
}

// spreadAttackSkill 讓範圍攻擊魔法波及中心附近的玩家、怪物，以及別人的寵物與召喚獸；
// mainID 是已經另外打過的主要目標。
func (s *SkillSystem) spreadAttackSkill(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, x, y, mainID int32, nearby []*world.PlayerInfo) {
	reaches := func(mapID int16, tx, ty int32) bool {
		return chebyshevDist(x, y, tx, ty) <= int32(skill.Area) && s.canSkillReachTarget(player, skill, mapID, tx, ty)
	}
	for _, other := range nearby {
		if other.CharID != player.CharID && other.CharID != mainID && !other.Dead && !isGMInvisible(other) &&
			!s.inSafetyZone(player, other) && reaches(other.MapID, other.X, other.Y) {
			s.strikePlayerWithSkill(sess, player, skill, other, nearby)
		}
	}
	for _, npc := range s.deps.World.GetNearbyNpcsInShow(x, y, player.MapID, player.ShowID) {
		if !npc.Dead && reaches(npc.MapID, npc.X, npc.Y) {
			s.applyAreaSkillDamageToNpc(sess, player, skill, npc, nearby)
		}
	}
	for _, c := range s.companionsInBlast(player, skill, x, y, mainID) {
		s.strikeCompanionWithSkill(sess, player, skill, c, nearby)
	}
}

// strikePlayerWithSkill 讓攻擊魔法打中一個玩家：傷害、吸血與附帶狀態。有一方在安全區時只有畫面，沒有作用。
func (s *SkillSystem) strikePlayerWithSkill(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, p *world.PlayerInfo, nearby []*world.PlayerInfo) {
	if s.inSafetyZone(player, p) {
		showAttackSkill(player, p, skill, 0, nearby)
		return
	}
	if s.tryCounterMagic(p, skill.SkillID) {
		return
	}
	res := s.skillDamageOnPlayer(player, p, skill, nearby)
	if skill.SkillID == skillBoneBreak && res.Damage > 0 && counterBarrierBlocksPlayer(player, p, s.deps.Items) {
		showAttackSkill(player, p, skill, 0, nearby)
		counterPlayer(s.deps, player, p, nearby)
		return
	}
	dmg := int32(res.Damage)
	if !playerDamageBlockedBySkm0LikeJava(p) {
		takePlayerMana(p, int32(res.DrainMP))
	}
	s.clearShockStunEraseMagic(p) // 魔法消除挨了攻擊魔法就解除
	hitCount := res.HitCount
	if hitCount < 1 {
		hitCount = 1
	}
	totalLeechDamage := int32(0)
	for h := 0; h < hitCount; h++ {
		if p.Dead || p.HP <= 0 {
			break
		}
		totalLeechDamage += s.applySkillDamageToPlayer(sess, player, p, skill, dmg, nearby)
	}
	if (skill.SkillID == 10 || skill.SkillID == 28) && totalLeechDamage > 0 {
		player.HP += totalLeechDamage
		if player.HP > player.MaxHP {
			player.HP = player.MaxHP
		}
		sendHpUpdate(sess, player)
	}
	s.applyIllusionistStatusAttackEffect(p, skill)
	if totalLeechDamage > 0 {
		s.applyIllusionistControlAttackEffect(p, skill)
	}
	s.applyDragonKnightBindAttackEffect(player, p, skill)
	s.freezePlayerWithSkill(player, p, skill)
}

func (s *SkillSystem) buildPlayerSkillDamageContext(player, target *world.PlayerInfo, skill *data.SkillInfo) scripting.SkillDamageContext {
	return scripting.SkillDamageContext{
		SkillID:                int(skill.SkillID),
		DamageValue:            skill.DamageValue,
		DamageDice:             skill.DamageDice,
		DamageDiceCount:        skill.DamageDiceCount,
		SkillLevel:             skill.SkillLevel,
		Attr:                   skill.Attr,
		AttackerINT:            int(player.Intel),
		AttackerWIS:            int(player.Wis),
		AttackerSP:             int(player.SP),
		AttackerHP:             int(player.HP),
		AttackerMP:             int(player.MP),
		AttackerMaxHP:          int(player.MaxHP),
		AttackerWeaponMagicDmg: weaponMagicDmgMod(player, s.deps.Items),
		AttackerMagicCrit:      magicCritChance(player),
		AttackerMagicHit:       player.InitBonus.MagicHit,
		AttackerFlatDmg:        flatMagicDamage(player),
		TargetMR:               int(handler.TotalMR(target)),
		TargetFireRes:          int(target.FireRes),
		TargetWaterRes:         int(target.WaterRes),
		TargetWindRes:          int(target.WindRes),
		TargetEarthRes:         int(target.EarthRes),
		TargetMP:               int(target.MP),
	}
}

// magicCritChance 是玩家的攻擊魔法爆擊率（%），基本是一成（Java: L1Magic.calcMagicDiceDamage）。
func magicCritChance(player *world.PlayerInfo) int {
	const base = 10
	return base + int(player.MagicCritical) + player.InitBonus.MagicCrit
}

// flatMagicDamage 是攻擊魔法與奇古獸固定多的傷害：創角智力，以及幻覺：化身。
func flatMagicDamage(player *world.PlayerInfo) int {
	damage := player.InitBonus.MagicDmg
	if player.HasBuff(skillIllusionAvatar) {
		damage += illusionAvatarBonus
	}
	return damage
}

// applySkillDamageToPlayer 讓攻擊魔法打中玩家一下：扣掉減傷、播放畫面、扣血，回傳造成的傷害。
func (s *SkillSystem) applySkillDamageToPlayer(sess *net.Session, player, target *world.PlayerInfo, skill *data.SkillInfo, dmg int32, nearby []*world.PlayerInfo) int32 {
	dmg = s.reduceSkillDamage(player, target, skill, dmg, nearby)
	showAttackSkill(player, target, skill, dmg, nearby)
	return s.hurtPlayerWithSkill(sess, player, target, dmg)
}

// showAttackSkill 播放攻擊魔法打中玩家的畫面。
func showAttackSkill(player, target *world.PlayerInfo, skill *data.SkillInfo, dmg int32, nearby []*world.PlayerInfo) {
	gfxID := cmp.Or(max(0, skill.CastGfx), int32(skill.ActionID))
	useType := byte(6)
	if skill.Area > 0 {
		useType = 8
	}
	handler.BroadcastToPlayers(nearby, handler.BuildUseAttackSkill(player.CharID, target.CharID,
		int16(dmg), player.Heading, gfxID, useType,
		player.X, player.Y, target.X, target.Y))
}

// reduceSkillDamage 是攻擊魔法扣掉玩家身上各種減傷之後的傷害。疼痛的歡愉不受減傷影響，但是屏障與鏡反射擋得住。
func (s *SkillSystem) reduceSkillDamage(player, target *world.PlayerInfo, skill *data.SkillInfo, dmg int32, nearby []*world.PlayerInfo) int32 {
	if dmg <= 0 || playerDamageBlockedBySkm0LikeJava(target) {
		return 0
	}
	if skill.SkillID != skillJoyOfPain {
		dmg = guardPlayer(target, dmg)
		dmg = applyDragonEyeMagicDamageReductionLikeYiwei(target, dmg, world.RandInt(100), nearby)
	}
	return s.applyCounterMirrorMagicDamage(player, target, dmg, world.RandInt(100), nearby)
}

// hurtPlayerWithSkill 結算攻擊魔法對玩家的傷害：變粉名、叫醒、扣血與死亡，回傳造成的傷害。
func (s *SkillSystem) hurtPlayerWithSkill(sess *net.Session, player, target *world.PlayerInfo, dmg int32) int32 {
	dmg = fadeMagic(target, dmg)
	if player.AttackView {
		handler.SendDamageNumbers(sess, target.CharID, dmg)
	}
	if dmg <= 0 {
		return 0
	}
	woundPlayer(s.deps, player, target, dmg)
	return dmg
}

// woundPlayer 結算玩家對玩家的傷害：變粉名、叫醒、扣血與死亡。
func woundPlayer(deps *handler.Deps, attacker, target *world.PlayerInfo, damage int32) {
	if deps.PvP != nil {
		deps.PvP.TriggerPinkName(attacker, target)
	}
	if target.Sleeped {
		breakPlayerSleepBySkill(target)
	}
	hurtPlayerBy(deps, target, damage, hitter{player: attacker})
	if target.HP > 0 {
		sendHpUpdate(target.Session, target)
	} else if deps.Death != nil {
		deps.Death.KillPlayerBy(target, attacker)
	}
}

func (s *SkillSystem) applyAreaSkillDamageToNpc(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, npc *world.NpcInfo, nearby []*world.PlayerInfo) {
	if npcNeverHurt(npc) || npcBlocksSkillTargetLikeJava(npc, skill.SkillID) {
		return
	}
	ctx := s.skillContextOnNpc(player, npc, skill)
	npc.RemoveDebuff(skillEraseMagic) // 魔法消除挨了攻擊魔法就解除，這一下仍以降低後的魔防計算
	res := s.deps.Scripting.CalcSkillDamage(ctx)
	dmg := int32(res.Damage)
	if dmg < 0 {
		dmg = 0
	}
	if npcRejectsDamageWhileHiddenLikeJava(npc) {
		dmg = 0
	}
	dmg = playerDamageToNpc(player, npc, dmg)
	if dmg > 0 && !(skill.DamageValue == 0 && skill.DamageDice == 0) {
		dmg = s.applyNpcKirtasMirrorMagicDamageLikeJava(player, npc, dmg, nearby)
	}
	// 副本武器需求檢查（火龍窟「必須裝備真死亡騎士烈炎之劍」）：玩家技能對副本怪傷害同樣受限。
	if dmg > 0 && npc.WeaponRequired != 0 {
		var equippedID int32
		if wpn := player.Equip.Weapon(); wpn != nil {
			equippedID = wpn.ItemID
		}
		if !npc.CanReceiveDamageFrom(equippedID) {
			dmg = 0
			handler.SendSystemMessage(sess, "你的武器無法傷害這個敵人。")
		}
	}
	if skill.CastGfx > 0 {
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(npc.ID, skill.CastGfx))
	}
	if player.AttackView {
		handler.SendDamageNumbers(sess, npc.ID, dmg)
	}
	npc.HP -= dmg
	if npc.HP < 0 {
		npc.HP = 0
	}
	AddPlayerHateLikeJava(s.deps.World, npc, player, dmg)
	TryNpcHideOnDamageLikeJava(npc, s.deps.World)
	hpRatio := int16(0)
	if npc.MaxHP > 0 {
		hpRatio = int16((npc.HP * 100) / npc.MaxHP)
	}
	handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, hpRatio))
	if npc.HP <= 0 {
		handleNpcDeath(npc, player, nearby, s.deps)
	}
}

func breakPlayerSleepBySkill(target *world.PlayerInfo) {
	target.Sleeped = false
	target.RemoveBuff(62)
	target.RemoveBuff(66)
	target.RemoveBuff(103)
	handler.SendParalysis(target.Session, handler.SleepRemove)
}

const ()

// burningSlashDamage 套用燃燒擊砍（182）一次性 +10 傷害並消耗 buff。
// Java `L1AttackPc.calcBuffDamage` 第 2434-2438 行：
//
//	if (_pc.hasSkillEffect(BURNING_SLASH)) {
//	    dmg += 10.0D;
//	    _pc.sendPacketsX10(new S_EffectLocation(_targetX, _targetY, 6591));
//	    _pc.killSkillEffectTimer(BURNING_SLASH);
//	}
//
// `calcBuffDamage` 前置條件（同函數第 2408-2416 行）：weaponType 不為 bow(20)、gauntlet(62)、ki-koru(17)
// — 對齊以 `isRangedWeaponType` 早返回排除 bow/gauntlet（Go 暫無 ki-koru 類型）。
// 視覺特效廣播由呼叫方負責（需要 targetX/Y 與 nearby）。
//
// 回傳 (新傷害, 是否消耗 buff)；caller 若 consumed=true 應廣播 S_EffectLocation。
func burningSlashDamage(deps *handler.Deps, attacker *world.PlayerInfo, damage int32, weaponType string) (int32, bool) {
	if attacker == nil || damage <= 0 {
		return damage, false
	}
	if isRangedWeaponType(weaponType) || isKiringku(weaponType) {
		return damage, false
	}
	if !attacker.HasBuff(182) {
		return damage, false
	}
	damage += 10
	if deps != nil {
		handler.RemoveBuffAndRevert(attacker, 182, deps)
	}
	return damage, true
}

// ========================================================================
//  攻擊技能
// ========================================================================

// skillDamageOnPlayer、skillDamageOnNpc 是玩家的攻擊技能打一個目標的傷害，還沒扣目標的減傷。
// 骷髏毀壞是用手上的武器打一下，其他的都是魔法。
func (s *SkillSystem) skillDamageOnPlayer(player, target *world.PlayerInfo, skill *data.SkillInfo, nearby []*world.PlayerInfo) scripting.SkillDamageResult {
	if skill.SkillID == skillBoneBreak {
		strike, weaponType := meleeOnPlayer(player, target, s.deps.Items)
		damage, _ := swing(player, strike, weaponType, target.CharID, int(handler.TotalMR(target)), nearby)
		return boneBreakDamage(weaponType, damage)
	}
	return s.deps.Scripting.CalcSkillDamage(s.buildPlayerSkillDamageContext(player, target, skill))
}

func (s *SkillSystem) skillDamageOnNpc(player *world.PlayerInfo, npc *world.NpcInfo, skill *data.SkillInfo) scripting.SkillDamageResult {
	if skill.SkillID == skillBoneBreak {
		nearby := s.deps.World.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
		strike, weaponType := meleeOnNpc(player, npc, s.deps.Items)
		damage, _ := swing(player, strike, weaponType, npc.ID, npc.CurrentMR(), nearby)
		return boneBreakDamage(weaponType, damage)
	}
	return s.deps.Scripting.CalcSkillDamage(s.skillContextOnNpc(player, npc, skill))
}

// boneBreakDamage 讓骷髏毀壞打中時多 10 點；拿奇古獸時固定 10 點（l1j-tw L1Attack 的 BONE_BREAK）。
func boneBreakDamage(weaponType string, damage int32) scripting.SkillDamageResult {
	switch {
	case damage <= 0:
		damage = 0
	case isKiringku(weaponType):
		damage = boneBreakBonus
	default:
		damage += boneBreakBonus
	}
	return scripting.SkillDamageResult{Damage: int(damage), HitCount: 1}
}

// skillContextOnNpc 是玩家的攻擊魔法打怪物的計算資料。
func (s *SkillSystem) skillContextOnNpc(player *world.PlayerInfo, npc *world.NpcInfo, skill *data.SkillInfo) scripting.SkillDamageContext {
	return scripting.SkillDamageContext{
		SkillID:                int(skill.SkillID),
		DamageValue:            skill.DamageValue,
		DamageDice:             skill.DamageDice,
		DamageDiceCount:        skill.DamageDiceCount,
		SkillLevel:             skill.SkillLevel,
		Attr:                   skill.Attr,
		AttackerINT:            int(player.Intel),
		AttackerWIS:            int(player.Wis),
		AttackerSP:             int(player.SP),
		AttackerHP:             int(player.HP),
		AttackerMP:             int(player.MP),
		AttackerMaxHP:          int(player.MaxHP),
		AttackerWeaponMagicDmg: weaponMagicDmgMod(player, s.deps.Items),
		AttackerMagicCrit:      magicCritChance(player),
		AttackerMagicHit:       player.InitBonus.MagicHit,
		AttackerFlatDmg:        flatMagicDamage(player),
		TargetMR:               npc.CurrentMR(),
		TargetFireRes:          int(npc.FireRes),
		TargetWaterRes:         int(npc.WaterRes),
		TargetWindRes:          int(npc.WindRes),
		TargetEarthRes:         int(npc.EarthRes),
		TargetMP:               int(npc.MP),
	}
}

// executeAttackSkill 處理傷害型技能（目標為 NPC）。
func (s *SkillSystem) executeAttackSkill(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, targetID int32) {
	ws := s.deps.World

	npc := ws.GetNpc(targetID)
	if npc == nil || npc.Dead {
		if target := ws.GetByCharID(targetID); target != nil {
			// Owner: skill_damage.go
			s.executeAttackSkillOnPlayer(sess, player, skill, target)
		} else if c := findCompanion(ws, targetID); c != nil {
			s.executeAttackSkillOnCompanion(sess, player, skill, c)
		} else if door := ws.GetDoor(targetID); door != nil {
			s.executeAttackSkillOnGate(sess, player, skill, door)
		}
		return
	}
	if npc.MapID != player.MapID || npc.ShowID != player.ShowID {
		return
	}
	if npcBlocksSkillTargetLikeJava(npc, skill.SkillID) {
		return
	}

	// 距離檢查
	if chebyshevDist(player.X, player.Y, npc.X, npc.Y) > attackSkillReach(skill)+2 {
		return
	}

	// LOS 檢查（Java: L1SkillUse — glanceCheck）
	// 攻擊型技能需要視線，buff/heal 技能豁免
	if !s.canSkillReachTarget(player, skill, npc.MapID, npc.X, npc.Y) {
		s.sendCastFail(sess)
		return
	}
	if npc.HiddenStatus == world.NpcHiddenSink && skillCanRevealSinkHiddenLikeJava(skill.SkillID) {
		npcAppearOnGroundLikeJava(npc, ws, player)
	}

	player.Heading = CalcHeading(player.X, player.Y, npc.X, npc.Y)

	// 起死回生術 (18)：對不死族 NPC 機率即死
	if skill.SkillID == skillTurnUndead {
		s.executeTurnUndead(sess, player, skill, npc)
		return
	}

	// 三重矢（132）：對齊 Java `TRIPLE_ARROW.start()` for-loop 3 次 `cha.onAction(srcpc)`，
	// 走完整 L1AttackPc 弓箭流程：每發獨立命中骰、武器/箭矢/DEX_DMG/buff 加成、扣箭矢。
	// 不套用 ConfigSkill.TRIPLE_ARROW_DMG=5 倍率（Go 設計刻意捨棄該倍率以維持遊戲平衡）。
	// 廣播 4394（加速封包）+ 11764（特效動畫）對應 Java skillmode 第 45-46 行收尾。
	if skill.SkillID == 132 && s.deps.Combat != nil {
		for i := 0; i < 3; i++ {
			s.deps.Combat.ExecuteRangedAttackOnNpc(player, npc.ID)
			if npc.Dead {
				break
			}
		}
		casterNearby := s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID)
		handler.BroadcastToPlayers(casterNearby, handler.BuildSkillEffect(player.CharID, 4394))
		handler.BroadcastToPlayers(casterNearby, handler.BuildSkillEffect(player.CharID, 11764))
		return
	}

	type hitTarget struct {
		npc      *world.NpcInfo
		dmg      int32
		hitCount int
		drainMP  int32
	}

	res := s.skillDamageOnNpc(player, npc, skill)

	hits := []hitTarget{{npc: npc, dmg: int32(res.Damage), hitCount: res.HitCount, drainMP: int32(res.DrainMP)}}

	// 極光雷電（17）：Bresenham 直線目標（Java: getVisibleLineObjects）
	if skill.SkillID == 17 {
		lineNpcs := ws.GetNpcsAlongLine(player.X, player.Y, npc.X, npc.Y, player.MapID)
		for _, other := range lineNpcs {
			if other.ID == npc.ID || other.ShowID != player.ShowID || npcNeverHurt(other) {
				continue
			}
			if npcBlocksSkillTargetLikeJava(other, skill.SkillID) {
				continue
			}
			if !s.canSkillReachTarget(player, skill, other.MapID, other.X, other.Y) {
				continue
			}
			r := s.deps.Scripting.CalcSkillDamage(s.skillContextOnNpc(player, other, skill))
			hits = append(hits, hitTarget{npc: other, dmg: int32(r.Damage), hitCount: r.HitCount, drainMP: int32(r.DrainMP)})
		}
	} else if skill.Area > 0 {
		allNpcs := ws.GetNearbyNpcsInShow(npc.X, npc.Y, npc.MapID, player.ShowID)
		for _, other := range allNpcs {
			if other.ID == npc.ID || other.Dead || npcNeverHurt(other) {
				continue
			}
			if npcBlocksSkillTargetLikeJava(other, skill.SkillID) {
				continue
			}
			if chebyshevDist(npc.X, npc.Y, other.X, other.Y) > int32(skill.Area) {
				continue
			}
			if !s.canSkillReachTarget(player, skill, other.MapID, other.X, other.Y) {
				continue
			}
			r := s.deps.Scripting.CalcSkillDamage(s.skillContextOnNpc(player, other, skill))
			hits = append(hits, hitTarget{npc: other, dmg: int32(r.Damage), hitCount: r.HitCount, drainMP: int32(r.DrainMP)})
		}
	}

	nearby := ws.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID)

	if skill.SkillID == skillFoeSlayer {
		s.executeFoeSlayerOnNpc(sess, player, skill, npc, nearby)
		return
	}

	isPhysicalSkill := skill.SkillID == skillBoneBreak || skill.DamageValue == 0 && skill.DamageDice == 0
	directedAreaSkill := skill.Area > 0
	gfxID := int32(skill.CastGfx)
	if gfxID <= 0 {
		gfxID = int32(skill.ActionID)
	}

	useType := byte(6)
	if directedAreaSkill {
		rangeTargets := make([]handler.RangeSkillTarget, 0, len(hits))
		for _, t := range hits {
			rangeTargets = append(rangeTargets, handler.RangeSkillTarget{
				ObjectID: t.npc.ID,
				Hit:      t.dmg > 0,
				Damage:   t.dmg,
			})
		}
		handler.BroadcastToPlayers(nearby, handler.BuildRangeSkill(
			player.CharID,
			player.X,
			player.Y,
			player.Heading,
			gfxID,
			byte(skill.ActionID),
			handler.RangeSkillTypeDir,
			rangeTargets,
		))
	}

	for i, t := range hits {
		t.npc.RemoveDebuff(skillEraseMagic) // 魔法消除挨了攻擊魔法就解除，傷害已經算好了
		hitsToApply := t.hitCount
		if hitsToApply < 1 {
			hitsToApply = 1
		}

		// 副本武器需求檢查（火龍窟「必須裝備真死亡騎士烈炎之劍」）：
		// AoE / 多 hit 技能對每個副本怪目標檢查一次，不符則該目標所有 hit 傷害歸 0。
		blockDmg := false
		if t.npc.WeaponRequired != 0 {
			var equippedID int32
			if wpn := player.Equip.Weapon(); wpn != nil {
				equippedID = wpn.ItemID
			}
			if !t.npc.CanReceiveDamageFrom(equippedID) {
				blockDmg = true
			}
		}

		for h := 0; h < hitsToApply; h++ {
			dmg := t.dmg
			if blockDmg || npcRejectsDamageWhileHiddenLikeJava(t.npc) {
				dmg = 0
			}
			dmg = playerDamageToNpc(player, t.npc, dmg)
			if dmg > 0 && !isPhysicalSkill {
				dmg = s.applyNpcKirtasMirrorMagicDamageLikeJava(player, t.npc, dmg, nearby)
			}

			if directedAreaSkill {
				// S_RangeSkill 已一次帶出方向範圍攻擊的施法與命中特效。
			} else if isPhysicalSkill {
				atkData := handler.BuildAttackPacket(player.CharID, t.npc.ID, dmg, player.Heading)
				handler.BroadcastToPlayers(nearby, atkData)
				if skill.CastGfx > 0 {
					effData := handler.BuildSkillEffect(t.npc.ID, skill.CastGfx)
					handler.BroadcastToPlayers(nearby, effData)
				}
			} else {
				if i == 0 {
					// 主目標：完整攻擊技能封包（含施法動畫）
					handler.BroadcastToPlayers(nearby, handler.BuildUseAttackSkill(player.CharID, t.npc.ID,
						int16(dmg), player.Heading, gfxID, useType,
						int32(player.X), int32(player.Y), int32(t.npc.X), int32(t.npc.Y)))
				} else {
					// AoE 次要目標：只顯示命中特效，不重播施法動畫
					if gfxID > 0 {
						handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(t.npc.ID, gfxID))
					}
				}
			}

			// 浮動傷害數字（技能攻擊，魔防抵抗時顯示 MISS）
			if player.AttackView {
				handler.SendDamageNumbers(sess, t.npc.ID, dmg)
			}
			if npcNeverHurt(t.npc) {
				continue // 血量本來就是 0，往下走會被當成打倒
			}

			t.npc.HP -= dmg
			if t.npc.HP < 0 {
				t.npc.HP = 0
			}

			// 受傷時解除睡眠
			if t.npc.Sleeped {
				BreakNpcSleep(t.npc, ws)
			}

			if h == 0 {
				t.npc.MP = max(0, t.npc.MP-t.drainMP)
			}

			// 技能傷害累加仇恨
			AddPlayerHateLikeJava(ws, t.npc, player, dmg)
			TryNpcHideOnDamageLikeJava(t.npc, ws)

			hpRatio := int16(0)
			if t.npc.MaxHP > 0 {
				hpRatio = int16((t.npc.HP * 100) / t.npc.MaxHP)
			}
			hpData := handler.BuildHpMeter(t.npc.ID, hpRatio)
			handler.BroadcastToPlayers(nearby, hpData)

			if t.npc.HP <= 0 {
				handleNpcDeath(t.npc, player, nearby, s.deps)
				break
			}
		}
	}

	// 吸血系技能：傷害轉為治療（Java: CHILL_TOUCH / VAMPIRIC_TOUCH — heal = this._dmg）
	if skill.SkillID == 28 || skill.SkillID == 10 {
		totalDmg := int32(0)
		for _, t := range hits {
			totalDmg += int32(t.dmg)
		}
		if totalDmg > 0 {
			player.HP += totalDmg
			if player.HP > player.MaxHP {
				player.HP = player.MaxHP
			}
			sendHpUpdate(sess, player)
		}
	}

	// 凍結類攻擊技能：傷害後 MR 判定凍結（Java: setFrozen + S_Poison 灰色）
	// 50=冰矛圍籬, 30=岩牢, 80=冰雪颶風（Java: skill 22 寒冰氣息無凍結效果）
	if skill.SkillID == 50 || skill.SkillID == 30 || skill.SkillID == 80 {
		for _, t := range hits {
			if t.npc.Dead || t.npc.Paralyzed || t.npc.HasDebuff(22) || t.npc.HasDebuff(30) || t.npc.HasDebuff(50) || t.npc.HasDebuff(80) {
				continue
			}
			if s.rollNpcStatus(player, t.npc, skill) {
				dur := skill.BuffDuration
				if dur <= 0 {
					switch skill.SkillID {
					case 50:
						dur = 16
					case 30:
						dur = 10
					case 80:
						dur = 16
					}
				}
				t.npc.Paralyzed = true
				t.npc.AddDebuff(skill.SkillID, (dur+1)*5)
				handler.BroadcastToPlayers(nearby, handler.BuildPoison(t.npc.ID, 2))
			}
		}
	}

	// 奪命之雷（192）：傷害後束縛怪物，期間不能移動也不能攻擊（l1j-tw L1SkillUse THUNDER_GRAB：setParalyzed(true)）。
	// 已經被束縛（4000）的不受影響；重複打中時加上剩下的秒數，最多 4 秒。
	if skill.SkillID == 192 {
		for _, t := range hits {
			if t.npc.Dead || t.npc.Paralyzed {
				continue
			}
			if t.npc.HasDebuff(4000) {
				continue
			}
			if s.rollNpcStatus(player, t.npc, skill) {
				bindSec := world.RandInt(4) + 1
				if rem, ok := t.npc.ActiveDebuffs[192]; ok && rem > 0 {
					bindSec += rem / 5
				}
				if bindSec > 4 {
					bindSec = 4
				}
				t.npc.Paralyzed = true
				t.npc.AddDebuff(192, bindSec*5)
				nearby := s.deps.World.GetNearbyPlayersInShow(t.npc.X, t.npc.Y, t.npc.MapID, 0, t.npc.ShowID)
				handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(t.npc.ID, 4184))
				s.spawnThunderGrabGroundEffect(player, t.npc.X, t.npc.Y, t.npc.MapID, bindSec)
			}
		}
	}

	// 骷髏毀壞（208）：打中之後有機會暈眩
	if skill.SkillID == skillBoneBreak {
		for _, t := range hits {
			if t.dmg <= 0 || t.npc.Dead || t.npc.Paralyzed {
				continue
			}
			if s.rollNpcStatus(player, t.npc, skill) {
				dur := world.RandInt(2) + 1 // 1-2 秒
				t.npc.Paralyzed = true
				t.npc.AddDebuff(208, dur*5)
				nearby := s.deps.World.GetNearbyPlayersInShow(t.npc.X, t.npc.Y, t.npc.MapID, 0, t.npc.ShowID)
				handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(t.npc.ID, boneBreakGfx))
			}
		}
	}

	// 混亂（202）：傷害後沉默 NPC。
	// Java `skillmode/CONFUSION.java:22-30`：對 cha 設 `L1SkillId.SILENCE (=64), integer*1000ms`，
	// 並非設 CONFUSION(202) 本身。Go 原本 `AddDebuff(202)` 是符號性的——其他系統檢查 silence
	// 都看 skillSilence(64)，202 不會啟動沉默語義。本步改為 64 對齊 Java；保留「已沉默不刷新」守衛。
	if skill.SkillID == 202 {
		for _, t := range hits {
			if t.npc.Dead || npcNeverHurt(t.npc) || t.npc.HasDebuff(64) {
				continue
			}
			dur := skill.BuffDuration
			if dur <= 0 {
				dur = 8
			}
			t.npc.AddDebuff(64, dur*5)
		}
	}
}

// executeTurnUndead 起死回生術（skill 18）— 對不死族 NPC 機率即死。
// Java 參考: L1SkillUse.java TYPE_CURSE 分支，undeadType == 1 || 3 時 _dmg = currentHp。
// GFX：不走攻擊動畫，走 ActionGfx + SkillEffect（Java 明確排除 Turn Undead 的 S_UseAttackSkill）。
func (s *SkillSystem) executeTurnUndead(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, npc *world.NpcInfo) {
	ws := s.deps.World
	nearby := ws.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)

	// 施法動畫（Java: S_DoActionGFX）
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(player.CharID, byte(skill.ActionID)))

	// 前置判定：目標必須是不死族（Java: undeadType == 1 || 3 且 isTU == true）
	if !canTurnUndeadNpc(npc) {
		// 非不死族：施法動畫播放但不造成傷害
		return
	}

	// 目標特效（Java: S_SkillSound(targetId, castGfx=754)）
	if skill.CastGfx > 0 {
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(npc.ID, skill.CastGfx))
	}

	if !s.rollNpcStatus(player, npc, skill) {
		s.sendCastFail(sess)
		return
	}

	// 成功：傷害 = 目標當前 HP（即死）
	dmg := npc.HP
	npc.HP = 0

	// 受傷時解除睡眠
	if npc.Sleeped {
		BreakNpcSleep(npc, ws)
	}

	// 即死傷害累加仇恨
	AddPlayerHateLikeJava(ws, npc, player, dmg)

	hpData := handler.BuildHpMeter(npc.ID, 0)
	handler.BroadcastToPlayers(nearby, hpData)

	_ = dmg // 即死傷害值，用於 handleNpcDeath 的經驗計算
	handleNpcDeath(npc, player, nearby, s.deps)
}

func canTurnUndeadNpc(npc *world.NpcInfo) bool {
	if npc == nil {
		return false
	}
	if npc.UndeadType != 0 && npc.UndeadType != 1 && npc.UndeadType != 3 {
		return false
	}
	if npc.TurnUndeadableSet {
		return npc.TurnUndeadable
	}
	return npc.Undead
}

// weaponMagicDmgMod 是裝備中武器的魔法傷害加成，例如橡木魔法杖（Java: getMagicDmgModifier）。
func weaponMagicDmgMod(player *world.PlayerInfo, items *data.ItemTable) int {
	wpn := player.Equip.Weapon()
	if wpn == nil || items == nil {
		return 0
	}
	if info := items.Get(wpn.ItemID); info != nil {
		return info.MagicDmgMod
	}
	return 0
}

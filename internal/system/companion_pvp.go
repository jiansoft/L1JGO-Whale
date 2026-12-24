package system

import (
	"slices"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

const (
	meleeReach  = 2
	rangedReach = 10
)

// weaponReach 是玩家近戰打得到的距離：武器資料的射程多 1 格（l1j-tw L1Attack.calcHit），空手或拿弓揮打算 1 格的武器。
func weaponReach(player *world.PlayerInfo, items *data.ItemTable) int32 {
	if wpn := player.Equip.Weapon(); wpn != nil {
		if info := items.Get(wpn.ItemID); info != nil && info.Range > 1 {
			return int32(info.Range) + 1
		}
	}
	return meleeReach
}

// attackCompanion 讓玩家用手上的武器打別人的寵物或召喚獸一下；打不到的、自己的都不理會。
// 傷害用玩家打怪物的公式，最後只剩八分之一；有一方在安全區時只有動作（l1j-tw L1PetInstance.onAction）。
func (s *CombatSystem) attackCompanion(player *world.PlayerInfo, targetID int32, ranged bool) {
	reach := weaponReach(player, s.deps.Items)
	if ranged {
		reach = rangedReach
	}
	c := findCompanion(s.deps.World, targetID)
	if c == nil || c.ownerID == player.CharID || c.showID != player.ShowID ||
		!s.canPhysicalAttackReachTarget(player, c.mapID, c.x, c.y) || chebyshevDist(player.X, player.Y, c.x, c.y) > reach {
		return
	}
	player.Heading = CalcHeading(player.X, player.Y, c.x, c.y)
	nearby := companionViewersAt(s.deps.World, c.x, c.y, c.mapID, c.showID)
	show := func(damage int32, effect byte) {
		for _, viewer := range nearby {
			if ranged {
				handler.SendArrowAttackPacket(viewer.Session, player.CharID, c.id, damage, player.Heading, player.X, player.Y, c.x, c.y)
			} else {
				handler.SendMeleeAttackPacket(viewer.Session, player.CharID, c.id, damage, player.Heading, effect)
			}
		}
	}
	if eitherInSafetyZone(s.deps, c.mapID, player.X, player.Y, c.x, c.y) {
		show(0, 0)
		return
	}

	body := c.fullBody(s.deps.Npcs)
	var damage int32
	var effect byte
	weaponType := "bow"
	if ranged {
		arrow, ok := s.takeArrow(player)
		if !ok {
			return
		}
		if result := s.deps.Scripting.CalcRangedAttack(s.rangedContextOnNpc(player, body, arrow)); result.IsHit {
			damage = strikerGaleRangedDamageToNpc(body, int32(result.Damage))
		}
	} else {
		ctx, held := s.meleeContextOnNpc(player, body)
		weaponType = held
		if result := s.deps.Scripting.CalcMeleeAttack(ctx); result.IsHit {
			damage, effect = armorBreakDamage(body, int32(result.Damage), weaponType), result.Effect
		}
	}
	damage = darkElfPhysicalDamage(player, damage, weaponType)
	damage = elfMeleeDamage(player, damage, weaponType)
	damage = braveAuraDamage(player, damage)
	damage = applyDollRandomDamageAdd(player, damage)
	if damage > 0 {
		if boosted, used := burningSlashDamage(s.deps, player, damage, weaponType); used {
			damage = boosted
			handler.BroadcastToPlayers(nearby, buildEffectLocation(c.x, c.y, 6591))
		}
		if wpn := player.Equip.Weapon(); wpn != nil {
			damage += processWeaponSkillProc(player, body, wpn.ItemID, nearby, s.deps)
		}
		damage += processDollSkillProc(player, body, nearby, s.deps)
	}
	damage = playerDamageToCompanion(s.deps, c, reduceNpcPhysicalDamage(body, damage))
	if damage == 0 {
		effect = 0
	}

	show(damage, effect)
	if player.AttackView {
		handler.SendDamageNumbers(player.Session, c.id, damage)
	}
	if damage == 0 {
		return
	}
	if !ranged {
		s.applyDragonKnightWeaknessFromMelee(player, c.id)
	}
	damageWeaponDurability(player, body, s.deps)
	woundCompanion(s.deps, c, player.CharID, damage)
	companionsJoin(s.deps.World, player, c.id)
}

// playerDamageToCompanion 是玩家對寵物、召喚獸的最後傷害；凍結中的不會受傷。
func playerDamageToCompanion(deps *handler.Deps, c *companion, damage int32) int32 {
	if damage <= 0 || npcDamageBlockedBySkm0LikeJava(c.body) {
		return 0
	}
	return companionPvPDamage(deps, damage, c.x, c.y, c.mapID)
}

// executeAttackSkillOnCompanion 讓玩家對別人的寵物或召喚獸施放攻擊魔法。
func (s *SkillSystem) executeAttackSkillOnCompanion(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, c *companion) {
	if c.ownerID == player.CharID || c.mapID != player.MapID || c.showID != player.ShowID ||
		chebyshevDist(player.X, player.Y, c.x, c.y) > attackSkillReach(skill)+2 {
		return
	}
	if skill.SkillID == skillTurnUndead || !s.canSkillReachTarget(player, skill, c.mapID, c.x, c.y) { // 起死回生術對寵物無效
		s.sendCastFail(sess)
		return
	}
	player.Heading = CalcHeading(player.X, player.Y, c.x, c.y)
	nearby := companionViewersAt(s.deps.World, c.x, c.y, c.mapID, c.showID)

	switch skill.SkillID {
	case 132: // 三重矢
		for range 3 {
			s.deps.Combat.ExecuteRangedAttackOnNpc(player, c.id)
		}
		casterNearby := companionViewersAt(s.deps.World, player.X, player.Y, player.MapID, player.ShowID)
		handler.BroadcastToPlayers(casterNearby, handler.BuildSkillEffect(player.CharID, 4394))
		handler.BroadcastToPlayers(casterNearby, handler.BuildSkillEffect(player.CharID, 11764))
		return
	case skillFoeSlayer:
		defer clearDragonKnightWeakness(player)
		body := c.fullBody(s.deps.Npcs)
		before := *c.hp
		for range foeSlayerHitCount {
			damage := s.skillDamageAllowed(player, c, s.calcFoeSlayerNpcHitDamage(player, body))
			s.broadcastFoeSlayerAttack(player, c.id, damage, nearby)
			woundCompanion(s.deps, c, player.CharID, damage)
		}
		woundCompanion(s.deps, c, player.CharID, s.skillDamageAllowed(player, c, foeSlayerRandomBonus(skill)))
		s.broadcastFoeSlayerEffects(player.CharID, c.id, nearby)
		if *c.hp > 0 && *c.hp < before {
			s.applyFoeSlayerNpcStun(body, skill, nearby)
		}
		companionsJoin(s.deps.World, player, c.id)
		return
	}

	s.strikeCompanionWithSkill(sess, player, skill, c, nearby)
	if skill.Area > 0 {
		s.spreadAttackSkill(sess, player, skill, c.x, c.y, c.id, nearby)
	}
}

// attackSkillReach 是攻擊魔法的射程；三重矢照弓箭的射程，沒有設定的算近戰。
func attackSkillReach(skill *data.SkillInfo) int32 {
	switch {
	case skill.SkillID == 132:
		return rangedReach
	case skill.Ranged <= 0:
		return meleeReach
	}
	return int32(skill.Ranged)
}

// strikeCompanionWithSkill 讓攻擊魔法打中寵物或召喚獸，並播放命中的畫面。
func (s *SkillSystem) strikeCompanionWithSkill(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, c *companion, nearby []*world.PlayerInfo) {
	gfx := skill.CastGfx
	if gfx <= 0 {
		gfx = int32(skill.ActionID)
	}
	useType := byte(6)
	if skill.Area > 0 {
		useType = 8
	}
	damage := s.hurtCompanionWithSkill(sess, player, skill, c, nearby)
	for _, viewer := range nearby {
		handler.SendUseAttackSkill(viewer.Session, player.CharID, c.id, int16(damage), player.Heading, gfx, useType, player.X, player.Y, c.x, c.y)
	}
}

// hurtCompanionWithSkill 結算攻擊魔法對寵物或召喚獸的傷害、吸血與附帶狀態，回傳造成的傷害。
func (s *SkillSystem) hurtCompanionWithSkill(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, c *companion, nearby []*world.PlayerInfo) int32 {
	body := c.fullBody(s.deps.Npcs)
	result := s.deps.Scripting.CalcSkillDamage(s.skillContextOnNpc(player, body, skill))
	damage := int32(result.Damage)
	if skill.SkillID == skillFinalBurn {
		damage = player.MP
	}
	damage = s.skillDamageAllowed(player, c, damage*int32(max(1, result.HitCount)))
	if player.AttackView {
		handler.SendDamageNumbers(sess, c.id, damage)
	}
	if damage == 0 {
		return 0
	}
	woundCompanion(s.deps, c, player.CharID, damage)
	*c.mp = max(0, *c.mp-int32(result.DrainMP))
	if skill.SkillID == 10 || skill.SkillID == 28 { // 寒冷戰慄、吸血鬼之吻
		player.HP = min(player.MaxHP, player.HP+damage)
		sendHpUpdate(sess, player)
	}

	status, seconds := attackSkillStatus(skill)
	if status == 0 || *c.hp <= 0 || companionHeld(body) || !s.rollNpcStatus(player, body, skill) {
		return damage
	}
	body.AddDebuff(status, seconds*statusTicksPerSec)
	if isFreezeDebuff(status) {
		handler.BroadcastToPlayers(nearby, handler.BuildPoison(c.id, 2))
	}
	return damage
}

// skillDamageAllowed 是魔法對寵物、召喚獸的最後傷害；有一方在安全區時是 0。
func (s *SkillSystem) skillDamageAllowed(player *world.PlayerInfo, c *companion, damage int32) int32 {
	if eitherInSafetyZone(s.deps, c.mapID, player.X, player.Y, c.x, c.y) {
		return 0
	}
	return playerDamageToCompanion(s.deps, c, damage)
}

// companionsInBlast 是範圍攻擊魔法會波及的、別人的寵物與召喚獸；mainID 是已經另外打過的主要目標。
func (s *SkillSystem) companionsInBlast(player *world.PlayerInfo, skill *data.SkillInfo, x, y, mainID int32) []*companion {
	return slices.DeleteFunc(nearbyCompanions(s.deps.World, x, y, player.MapID, player.ShowID), func(c *companion) bool {
		return c.id == mainID || c.ownerID == player.CharID || chebyshevDist(x, y, c.x, c.y) > int32(skill.Area) ||
			!s.canSkillReachTarget(player, skill, c.mapID, c.x, c.y)
	})
}

// castStatusOnCompanion 處理玩家對寵物、召喚獸施放的狀態與解除技能，回傳有沒有處理。
// 成功率、持續時間與畫面都和對怪物施放時相同。
func (s *SkillSystem) castStatusOnCompanion(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, c *companion) bool {
	switch own := c.ownerID == player.CharID; {
	case own && !slices.Contains(companionCures, skill.SkillID):
		return false // 治療等技能走一般流程
	case own:
	case skill.SkillID == skillCancelMagic || slices.Contains(companionStatuses, skill.SkillID):
		if eitherInSafetyZone(s.deps, c.mapID, player.X, player.Y, c.x, c.y) {
			s.sendCastFail(sess)
			return true
		}
	case skill.Type&(skillTypeProbability|skillTypeCurse) != 0:
		s.sendCastFail(sess)
		return true
	default:
		return false
	}
	body := c.fullBody(s.deps.Npcs)
	s.executeNpcDebuffSkill(sess, player, skill, body)
	*c.weaponBroken = body.WeaponBroken
	if skill.SkillID == skillCancelMagic { // 衝擊之暈之類相消不掉的狀態，也會恢復行動
		for _, id := range slices.Concat(sleepStatuses, holdStatuses) {
			body.RemoveDebuff(id)
		}
	}
	return true
}

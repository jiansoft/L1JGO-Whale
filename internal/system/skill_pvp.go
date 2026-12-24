package system

// skill_pvp.go — 玩家對玩家施放攻擊魔法與有害狀態的共用規則
// （l1j-tw L1SkillUse.isTarget、L1Magic.calcProbabilityMagic）。

import (
	"slices"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

const (
	friendlySpellRange = 20 // 治癒與輔助魔法的距離
	defaultStatusRange = 10 // 技能資料與客戶端說明都沒有寫距離時
	spellReachSlack    = 2  // 施法時雙方可能正在移動，多容許的格數

	joltChanceMin  = 30 // 混亂的沉默、骷髏毀壞的昏迷，成功率在 30～40% 之間
	joltChanceSpan = 11

	msgDizzy    uint16 = 297 // 你感覺些微地暈眩。
	msgConfused uint16 = 986 // 突然感覺到混亂。
)

var (
	// harmfulStatuses 是會危害別的玩家的狀態技能：要擲骰，安全區內無效。
	// 不能用技能資料的類型判斷，幻術士的輔助魔法也標成詛咒。
	harmfulStatuses = []int32{
		skillPoisonCurse, 20, skillWeaponBreak, 29, skillMummyCurse, 39, skillDarkness, skillCancelMagic, 47, 56,
		skillSilence, skillFogOfSleep, 71, 76, skillShockStun, skillDarkBlind, skillArmorBreak, 133, 152, skillEraseMagic,
		npcEarthBindSkillID, skillAreaOfSilence, 167, 173, 174, 183, 188, 193, skillPhantasm, 217,
	}
	// barrierPiercing 是對方開著絕對屏障時仍然有效的有害狀態，其他的都沒有作用。
	barrierPiercing = []int32{
		20, skillWeaponBreak, 29, skillDarkness, skillCancelMagic, 47, 56, skillSilence, skillFogOfSleep, 71, 76, 152, skillEraseMagic,
	}
	// freezeStatuses 是把人凍住的攻擊魔法：冰矛圍籬、冰雪颶風、寒冰噴吐。
	freezeStatuses = []int32{npcIceLanceSkillID, npcFreezingBlizzardID, skillFreezingBreath}

	// statusRoll 替狀態技能擲骰，回傳 0～n-1；測試會換成固定的數字。
	statusRoll = world.RandInt
)

// inSafetyZone 回報施法者或目標是否在安全區。這時候攻擊魔法打不痛人，有害的狀態也不會生效。
func (s *SkillSystem) inSafetyZone(caster, target *world.PlayerInfo) bool {
	return eitherInSafetyZone(s.deps, target.MapID, caster.X, caster.Y, target.X, target.Y)
}

// allied 回報兩個玩家是不是同血盟或同隊伍。
func (s *SkillSystem) allied(a, b *world.PlayerInfo) bool {
	return sameClan(a, b) || sameParty(s.deps.World, a, b)
}

// warFoe 回報對方是不是正在和施法者交戰的血盟，而且站在攻城戰的範圍內。
// 以施法者為中心的範圍魔法只會波及這些人。
func (s *SkillSystem) warFoe(caster, other *world.PlayerInfo, x, y int32, mapID int16) bool {
	return other != nil && caster.ClanID != 0 && other.ClanID != 0 && caster.ClanID != other.ClanID &&
		s.deps.War != nil && s.deps.War.IsWar(caster.ClanName, other.ClanName) && s.isInAnyCastleWarArea(x, y, mapID)
}

// statusReaches 回報目標在不在狀態技能的距離內，-1 代表整個畫面。
func statusReaches(skill *data.SkillInfo, x, y, targetX, targetY int32) bool {
	reach := int32(skill.Ranged)
	switch {
	case reach < 0:
		return npcTargetInScreenLikeJava(x, y, targetX, targetY)
	case reach > 0:
	case skill.SkillID == skillDarkBlind: // 技能資料沒有寫，照客戶端的說明
		reach = 3
	case skill.SkillID == skillArmorBreak:
		reach = 1
	default:
		reach = defaultStatusRange
	}
	return chebyshevDist(x, y, targetX, targetY) <= reach+spellReachSlack
}

// canTargetPlayer 回報狀態技能能不能對這個玩家施放：有害的要在射程內而且中間沒有牆，治癒與輔助只看距離。
func (s *SkillSystem) canTargetPlayer(sess *net.Session, caster, target *world.PlayerInfo, skill *data.SkillInfo) bool {
	if target.Dead || target.MapID != caster.MapID || target.ShowID != caster.ShowID {
		return false
	}
	dist := chebyshevDist(caster.X, caster.Y, target.X, target.Y)
	switch {
	case !slices.Contains(harmfulStatuses, skill.SkillID):
		return dist <= friendlySpellRange
	case isGMInvisible(target):
		return false
	case skill.SkillID == skillShockStun:
		return !target.AbsoluteBarrier && dist <= shockStunRange(skill) && !s.shockStunLineOfSightBlocked(caster, target.X, target.Y)
	case !statusReaches(skill, caster.X, caster.Y, target.X, target.Y):
		return false
	case !s.canSkillReachTarget(caster, skill, target.MapID, target.X, target.Y):
		s.sendCastFail(sess)
		return false
	}
	return true
}

// statusLands 對玩家施放有害的狀態技能並擲骰，回傳有沒有生效；沒有生效時只有施法的動作，並告訴施法者失敗。
func (s *SkillSystem) statusLands(sess *net.Session, caster, target *world.PlayerInfo, skill *data.SkillInfo) bool {
	if skill.SkillID == skillShockStun { // 不論暈不暈都會砍一刀，不用另外播動作
		s.queueShockStunOnAction(sess, target.CharID)
		s.shockStunSafetyZoneBlocked(sess, caster.MapID, caster.X, caster.Y, target.MapID, target.X, target.Y)
		return s.rollPlayerStatus(caster, target, skill) && !target.HasBuff(npcIceLanceSkillID)
	}
	landed := s.rollPlayerStatus(caster, target, skill)
	if landed && !s.tryCounterMagic(target, skill.SkillID) {
		return true
	}
	if !landed && skill.SkillID == skillFogOfSleep {
		handler.SendServerMessage(target.Session, msgDizzy)
	}
	nearby := s.deps.World.GetNearbyPlayersInShow(caster.X, caster.Y, caster.MapID, 0, caster.ShowID)
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(caster.CharID, byte(skill.ActionID)))
	s.sendCastFail(sess)
	return false
}

// spreadStatus 讓沉睡之霧、集體緩速術波及主要目標周圍的人、怪物，以及別人的寵物與召喚獸，各自擲骰。
func (s *SkillSystem) spreadStatus(sess *net.Session, caster, main *world.PlayerInfo, skill *data.SkillInfo, x, y int32) {
	reaches := func(mapID int16, tx, ty int32) bool {
		return chebyshevDist(x, y, tx, ty) <= int32(skill.Area) && s.canSkillReachTarget(caster, skill, mapID, tx, ty)
	}
	nearby := s.deps.World.GetNearbyPlayersInShow(x, y, caster.MapID, 0, caster.ShowID)
	for _, p := range nearby {
		if p != caster && p != main && !p.Dead && !isGMInvisible(p) && reaches(p.MapID, p.X, p.Y) {
			s.afflictBystander(caster, p, skill, nearby)
		}
	}
	single := *skill
	single.Area = 0
	for _, npc := range s.deps.World.GetNearbyNpcsInShow(x, y, caster.MapID, caster.ShowID) {
		if !npc.Dead && npc.Impl == "L1Monster" && !npcBlocksSkillTargetLikeJava(npc, skill.SkillID) && reaches(npc.MapID, npc.X, npc.Y) {
			s.executeNpcDebuffSkill(sess, caster, &single, npc)
		}
	}
	if !slices.Contains(companionStatuses, skill.SkillID) { // 集體緩速術對寵物一定失敗
		return
	}
	for _, c := range s.companionsInBlast(caster, skill, x, y, main.CharID) {
		s.castStatusOnCompanion(sess, caster, &single, c)
	}
}

// afflictBystander 讓範圍狀態技能波及的一個玩家擲骰，中了就套用。
func (s *SkillSystem) afflictBystander(caster, target *world.PlayerInfo, skill *data.SkillInfo, nearby []*world.PlayerInfo) {
	if !s.rollPlayerStatus(caster, target, skill) {
		if skill.SkillID == skillFogOfSleep {
			handler.SendServerMessage(target.Session, msgDizzy)
		}
		return
	}
	if s.tryCounterMagic(target, skill.SkillID) || slowSkillTargetBlockedLikeYiwei(target, skill.SkillID) ||
		s.handleOppositeMoveSpeedSkill(target, skill.SkillID) {
		return
	}
	s.applyBuffEffect(target, skill)
	if skill.CastGfx > 0 {
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
	}
	s.sendYiweiPostCastStatusRefresh(target)
}

// rollPlayerStatus 擲骰決定有害的狀態對玩家是否生效。魔法相消術對同血盟與同隊伍的人一定成功，其他的在安全區都會失敗。
// 不論成敗，挨了咒語的人都會醒來，身上的魔法消除也會解除。
func (s *SkillSystem) rollPlayerStatus(caster, target *world.PlayerInfo, skill *data.SkillInfo) bool {
	if skill.SkillID == skillCancelMagic && s.allied(caster, target) {
		return true
	}
	landed := !s.inSafetyZone(caster, target) && !shrugsOff(target, skill.SkillID) &&
		(caster.AccessLevel >= gmAccessLevel || statusRoll(100) < playerStatusChance(caster, target, skill))
	if skill.SkillID != skillEraseMagic {
		s.clearShockStunEraseMagic(target)
	}
	if skill.SkillID != skillFogOfSleep {
		s.clearShockStunSleepEffects(target)
	}
	return landed
}

// shrugsOff 回報目標目前的狀態會不會讓有害的技能完全無效：被大地屏障凍住的只怕壞物術與魔法相消術，
// 開著絕對屏障的只怕 barrierPiercing。
func shrugsOff(target *world.PlayerInfo, skillID int32) bool {
	if target.HasBuff(npcEarthBindSkillID) && skillID != skillWeaponBreak && skillID != skillCancelMagic {
		return true
	}
	return target.AbsoluteBarrier && !slices.Contains(barrierPiercing, skillID)
}

// playerStatusChance 是狀態技能對玩家的成功率（%）：先扣掉目標對這種狀態的耐性，才套用上限。
func playerStatusChance(caster, target *world.PlayerInfo, skill *data.SkillInfo) int {
	if skill.SkillID == skillArmorBreak {
		return armorBreakChance(caster, target.Level)
	}
	chance := rawStatusChance(playerStatusCaster(caster), int(target.Level), int(handler.TotalMR(target)), skill)
	return min(chance-statusResist(target, skill.SkillID), maxStatusChance)
}

// jolts 擲骰決定混亂與骷髏毀壞附帶的狀態是否生效，成功率 30～40%，不看等級與抗魔
// （l1j-tw L1BuffUtil 的 CONFUSION、L1Attack 的 BONE_BREAK）。
func jolts(target *world.PlayerInfo, skillID int32) bool {
	return !shrugsOff(target, skillID) && statusRoll(100) < joltChance()
}

// joltChance 是混亂與骷髏毀壞附帶狀態的成功率（%）。
func joltChance() int { return joltChanceMin - 1 + world.RandInt(joltChanceSpan) }

// markAggressor 讓攻擊一般玩家的人變成粉名。
func (s *SkillSystem) markAggressor(attacker, victim *world.PlayerInfo) {
	if s.deps.PvP != nil {
		s.deps.PvP.TriggerPinkName(attacker, victim)
	}
}

// takePlayerMana 扣掉玩家的魔力，回傳實際扣掉的量。
func takePlayerMana(target *world.PlayerInfo, amount int32) int32 {
	taken := max(0, min(amount, target.MP))
	if taken > 0 {
		target.MP -= taken
		sendMpUpdate(target.Session, target)
	}
	return taken
}

// freezePlayerWithSkill 擲骰決定冰矛圍籬、冰雪颶風、寒冰噴吐能不能把打中的玩家凍住。
func (s *SkillSystem) freezePlayerWithSkill(caster, target *world.PlayerInfo, skill *data.SkillInfo) {
	if target.Dead || !slices.Contains(freezeStatuses, skill.SkillID) {
		return
	}
	if s.rollPlayerStatus(caster, target, skill) {
		s.freezePlayer(caster, target, skill)
	}
	if skill.SkillID == skillFreezingBreath {
		s.CancelInvisibility(target)
	}
}

// freezePlayer 把玩家凍在冰裡：不能行動，也不會受傷。
func (s *SkillSystem) freezePlayer(caster, target *world.PlayerInfo, skill *data.SkillInfo) {
	if target.Paralyzed || playerEncased(target) || target.HasBuff(30) {
		return
	}
	seconds := max(1, skill.BuffDuration)
	if old := target.AddBuff(&world.ActiveBuff{SkillID: skill.SkillID, TicksLeft: seconds * statusTicksPerSec, SetParalyzed: true}); old != nil {
		s.revertBuffStats(target, old)
	}
	target.Paralyzed = true
	handler.SendParalysis(target.Session, handler.FreezeApply)
	broadcastPlayerPoison(target, 2, s.deps)
	s.spawnFreezingBreathGroundEffect(caster, target.X, target.Y, target.MapID, seconds) // 冰塊
}

// playerEncased 回報玩家是否被冰或大地屏障包住，這段時間不能行動也不會受傷。
func playerEncased(p *world.PlayerInfo) bool {
	return p.HasBuff(npcEarthBindSkillID) || slices.ContainsFunc(freezeStatuses, p.HasBuff)
}

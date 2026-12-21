package system

import (
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// ---------- 加速/勇敢效果 ----------

// ApplyHaste 套用加速效果（移動+攻擊速度）。
// Java ref: Potion.useGreenPotion → setSkillEffect(STATUS_HASTE, time*1000) + setMoveSpeed(1)
func (s *ItemUseSystem) ApplyHaste(sess *net.Session, player *world.PlayerInfo, durationSec int, gfxID int32) {
	// 移除衝突加速/減速 buff
	for _, conflictID := range []int32{43, 54, handler.SkillStatusHaste} {
		handler.RemoveBuffAndRevert(player, conflictID, s.deps)
	}

	buff := &world.ActiveBuff{
		SkillID:      handler.SkillStatusHaste,
		TicksLeft:    durationSec * 5,
		SetMoveSpeed: 1,
	}
	old := player.AddBuff(buff)
	if old != nil {
		s.deps.Skill.RevertBuffStats(player, old)
	}

	player.MoveSpeed = 1
	player.HasteTicks = buff.TicksLeft

	sendSpeedPacket(sess, player.CharID, 1, uint16(durationSec))
	nearby := s.itemUseViewers(player, sess.ID)
	for _, other := range nearby {
		sendSpeedPacket(other.Session, player.CharID, 1, 0)
	}
	s.BroadcastEffect(sess, player, gfxID)
}

// BroadcastEffect 向自己和附近玩家廣播特效。
func (s *ItemUseSystem) BroadcastEffect(sess *net.Session, player *world.PlayerInfo, gfxID int32) {
	sendEffectOnPlayer(sess, player.CharID, gfxID)
	nearby := s.itemUseViewers(player, sess.ID)
	for _, other := range nearby {
		sendEffectOnPlayer(other.Session, player.CharID, gfxID)
	}
}

// ---------- 內部 buff 方法 ----------

// applyBrave 套用勇敢藥水效果。
// Java ref: Potion.buff_brave → setSkillEffect(skillId, time*1000) + setBraveSpeed(type)
func (s *ItemUseSystem) applyBrave(sess *net.Session, player *world.PlayerInfo, durationSec int, braveType byte, gfxID int32) {
	for _, conflictID := range []int32{
		handler.SkillStatusBrave, handler.SkillStatusElfBrave,
		52,   // HOLY_WALK 神聖疾走
		101,  // MOVING_ACCELERATION 行走加速
		150,  // WIND_WALK 風之疾走
		186,  // BLOODLUST 血之渴望
		1026, // STATUS_BRAVE2 超級加速
	} {
		handler.RemoveBuffAndRevert(player, conflictID, s.deps)
	}

	skillID := handler.SkillStatusBrave
	if braveType == 3 {
		skillID = handler.SkillStatusElfBrave
	}

	buff := &world.ActiveBuff{
		SkillID:       skillID,
		TicksLeft:     durationSec * 5,
		SetBraveSpeed: braveType,
	}
	old := player.AddBuff(buff)
	if old != nil {
		s.deps.Skill.RevertBuffStats(player, old)
	}

	player.BraveSpeed = braveType
	player.BraveTicks = buff.TicksLeft

	sendBravePacket(sess, player.CharID, braveType, uint16(durationSec))
	nearby := s.itemUseViewers(player, sess.ID)
	for _, other := range nearby {
		sendBravePacket(other.Session, player.CharID, braveType, 0)
	}
	handler.BroadcastVisualUpdate(sess, player, s.deps)
	s.BroadcastEffect(sess, player, gfxID)
}

// applyWisdom 套用慎重藥水效果（SP 加成）。
// Java ref: Potion.useWisdomPotion → addSp(2) + setSkillEffect(STATUS_WISDOM_POTION, time*1000)
func (s *ItemUseSystem) applyWisdom(sess *net.Session, player *world.PlayerInfo, durationSec int, sp int16, gfxID int32) {
	alreadyHas := player.HasBuff(handler.SkillStatusWisdomPotion)
	if alreadyHas {
		handler.RemoveBuffAndRevert(player, handler.SkillStatusWisdomPotion, s.deps)
	}

	buff := &world.ActiveBuff{
		SkillID:   handler.SkillStatusWisdomPotion,
		TicksLeft: durationSec * 5,
		DeltaSP:   sp,
	}
	old := player.AddBuff(buff)
	if old != nil {
		s.deps.Skill.RevertBuffStats(player, old)
	}

	player.SP += sp
	player.WisdomSP = sp
	player.WisdomTicks = buff.TicksLeft

	handler.SendWisdomPotionIcon(sess, uint16(durationSec))
	handler.SendPlayerStatus(sess, player)
	s.BroadcastEffect(sess, player, gfxID)
}

// applyBluePotion 套用藍色藥水效果（MP 回復加速）。
// Java ref: Potion.useBluePotion → setSkillEffect(STATUS_BLUE_POTION, time*1000)
func (s *ItemUseSystem) applyBluePotion(sess *net.Session, player *world.PlayerInfo, durationSec int, gfxID int32) {
	handler.RemoveBuffAndRevert(player, handler.SkillStatusBluePotion, s.deps)

	buff := &world.ActiveBuff{
		SkillID:   handler.SkillStatusBluePotion,
		TicksLeft: durationSec * 5,
	}
	player.AddBuff(buff)

	handler.SendBluePotionIcon(sess, uint16(durationSec))
	handler.SendServerMessage(sess, 1007) // "你感覺到魔力恢復速度加快"
	s.BroadcastEffect(sess, player, gfxID)
}

// applyEvaBreath 套用水中呼吸效果。
// Java ref: Potion.useBlessOfEva — 持續時間疊加，上限 7200 秒。
func (s *ItemUseSystem) applyEvaBreath(sess *net.Session, player *world.PlayerInfo, durationSec int, gfxID int32) {
	totalSec := durationSec
	existing := player.GetBuff(handler.SkillStatusUnderwaterBreath)
	if existing != nil {
		remainingSec := existing.TicksLeft / 5
		totalSec += remainingSec
		if totalSec > 7200 {
			totalSec = 7200
		}
		handler.RemoveBuffAndRevert(player, handler.SkillStatusUnderwaterBreath, s.deps)
	}

	buff := &world.ActiveBuff{
		SkillID:   handler.SkillStatusUnderwaterBreath,
		TicksLeft: totalSec * 5,
	}
	player.AddBuff(buff)

	sendEvaBreathIcon(sess, player.CharID, uint16(totalSec))
	s.BroadcastEffect(sess, player, gfxID)
}

// applyThirdSpeed 套用三段加速效果。
// Java ref: Potion.ThirdSpeed → STATUS_THIRD_SPEED (1027)
func (s *ItemUseSystem) applyThirdSpeed(sess *net.Session, player *world.PlayerInfo, durationSec int, gfxID int32) {
	handler.RemoveBuffAndRevert(player, handler.SkillStatusThirdSpeed, s.deps)

	buff := &world.ActiveBuff{
		SkillID:   handler.SkillStatusThirdSpeed,
		TicksLeft: durationSec * 5,
	}
	player.AddBuff(buff)

	sendLiquorPacket(sess, 8)             // 1.15x 角色大小視覺
	handler.SendServerMessage(sess, 1065) // "將發生神秘的奇蹟力量"
	s.BroadcastEffect(sess, player, gfxID)
}

// applyBlindPotion 套用自我施加的致盲詛咒。
// Java ref: Potion.useBlindPotion → CURSE_BLIND。
func (s *ItemUseSystem) applyBlindPotion(sess *net.Session, player *world.PlayerInfo, durationSec int) {
	// Java Potion.useBlindPotion：已有闇盲咒術就重設，否則解除黑闇之影（40）。
	if player.HasBuff(handler.SkillCurseBlind) {
		handler.RemoveBuffAndRevert(player, handler.SkillCurseBlind, s.deps)
	} else if player.HasBuff(skillDarkness) {
		handler.RemoveBuffAndRevert(player, skillDarkness, s.deps)
	}

	buff := &world.ActiveBuff{
		SkillID:   handler.SkillCurseBlind,
		TicksLeft: durationSec * 5,
	}
	player.AddBuff(buff)

	// 致盲遮罩是專用封包 S_CurseBlind（opcode 47），不是多功能封包的子類型；有漂浮之眼時是 2。
	blindType := uint16(1)
	if player.HasBuff(skillStatusFloatingEye) {
		blindType = 2
	}
	handler.SendCurseBlind(sess, blindType)
}

// skillDarkness 是黑闇之影（Java L1SkillId.DARKNESS）。
const skillDarkness int32 = 40

// ---------- 內部輔助函式 ----------

// checkBraveClassRestrict 檢查玩家職業是否符合勇敢藥水限制。
func checkBraveClassRestrict(classType int16, restrict string) bool {
	switch restrict {
	case "knight":
		return classType == 1
	case "elf":
		return classType == 2
	case "crown":
		return classType == 0
	case "notDKIL":
		return classType != 5 && classType != 6
	case "DKIL":
		return classType == 5 || classType == 6
	default:
		return true
	}
}

// enchantScrollBless 回傳卷軸的祝福分類（0=祝福, 1=普通, 2=詛咒，對齊 Java/DB 慣例）。
// 值來自物品實例的 Bless 欄位（DB character_items.bless），直接使用。
func enchantScrollBless(_ int32, bless int) int {
	return bless
}

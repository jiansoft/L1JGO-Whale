package system

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// 龍騎士覺醒（Java L1Awake）：安塔瑞斯 185、法利昂 190、瓦拉卡斯 195。
// 沒有時間限制，直到再次施放同一個覺醒或 MP 不足才解除；期間固定變身 6894，每 4 秒扣 8 MP。
// 能力值加成在 internal/combat/buffs.go（安塔瑞斯 MaxHP+127／AC-12、法利昂 MR 與四屬性 +30、瓦拉卡斯六項能力值 +5）。

const (
	awakenAntharas int32 = 185
	awakenFafurion int32 = 190
	awakenValakas  int32 = 195

	awakenPolyID     int32 = 6894
	awakenDrainTicks       = 20 // Java INTERVAL_BY_AWAKE 4000 ms
	awakenDrainMP    int32 = 8

	magmaBreathSkill int32 = 184
	magmaArrowSkill  int32 = 189
	tyrantEyeSkill   int32 = 194 // 暴龍之眼：任何一種覺醒狀態下才能用

	msgAwakenBlocked uint16 = 1385 // 目前狀態中無法使用覺醒魔法
)

func isAwakenSkill(skillID int32) bool {
	return skillID == awakenAntharas || skillID == awakenFafurion || skillID == awakenValakas
}

// awakeSkillID 回傳玩家目前的覺醒技能（沒有時為 0）。
func awakeSkillID(p *world.PlayerInfo) int32 {
	for _, id := range []int32{awakenAntharas, awakenFafurion, awakenValakas} {
		if p.HasBuff(id) {
			return id
		}
	}
	return 0
}

// awakenBlocksSkill 照 Java L1SkillUse.checkUseSkill 的判斷式（含原本的運算子優先順序）：
// 安塔瑞斯、法利昂覺醒中只能施放同一個覺醒；瓦拉卡斯覺醒中另外允許岩漿噴吐與岩漿之箭。
// 暴龍之眼反過來，沒有覺醒就不能用（客戶端說明的使用條件）。
func awakenBlocksSkill(p *world.PlayerInfo, skillID int32) bool {
	awake := awakeSkillID(p)
	if skillID == tyrantEyeSkill {
		return awake == 0
	}
	return (awake == awakenAntharas && skillID != awakenAntharas) ||
		(awake == awakenFafurion && skillID != awakenFafurion) ||
		(awake == awakenValakas && skillID != awakenValakas &&
			skillID != magmaBreathSkill && skillID != magmaArrowSkill)
}

// castAwaken 施放覺醒：再次施放同一個覺醒就解除；已有其他覺醒時不動作（Java L1Awake.start）。
func (s *SkillSystem) castAwaken(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo) {
	current := awakeSkillID(player)
	if current != 0 && current != skill.SkillID {
		return
	}
	if skill.CastGfx > 0 {
		nearby := s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID)
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(player.CharID, skill.CastGfx))
	}
	if current == skill.SkillID {
		s.removeBuffAndRevert(player, skill.SkillID)
		handler.SendPlayerStatus(sess, player)
		return
	}
	permanent := *skill
	permanent.BuffDuration = 1 // 只用來建立 buff；之後改成 MP 扣除週期
	s.applyBuffEffect(player, &permanent)
	if buff := player.ActiveBuffs[skill.SkillID]; buff != nil {
		buff.TicksLeft = awakenDrainTicks
	}
	if s.deps.Polymorph != nil {
		s.deps.Polymorph.DoPoly(player, awakenPolyID, 0, 0)
	}
	handler.SendPlayerStatus(sess, player)
}

// tickAwakenDrain 覺醒的計時到了：死亡時不扣，MP 足夠扣 8 點並重新計時；不足就歸零並解除覺醒。
// 回傳 true 表示覺醒仍持續。
func (s *SkillSystem) tickAwakenDrain(p *world.PlayerInfo, buff *world.ActiveBuff) bool {
	if p.Dead {
		buff.TicksLeft = awakenDrainTicks
		return true
	}
	if p.MP >= awakenDrainMP {
		p.MP -= awakenDrainMP
		buff.TicksLeft = awakenDrainTicks
		sendMpUpdate(p.Session, p)
		return true
	}
	p.MP = 0
	sendMpUpdate(p.Session, p)
	return false
}

// undoAwakenPoly 覺醒解除時恢復外觀；已死亡就不送外觀封包（Java L1Awake.undoPoly 的 !isDead）。
func (s *SkillSystem) undoAwakenPoly(p *world.PlayerInfo) {
	if p.TempCharGfx != awakenPolyID {
		return
	}
	if p.Dead || s.deps.Polymorph == nil {
		p.TempCharGfx, p.PolyID = 0, 0
		return
	}
	s.deps.Polymorph.UndoPoly(p)
}

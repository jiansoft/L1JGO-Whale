package system

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

const (
	skillConfusion  = int32(202)
	skillMindBreak  = int32(207)
	skillArmBreaker = int32(213)

	skillSilence = int32(64)
)

func (s *SkillSystem) applyIllusionistStatusAttackEffect(target *world.PlayerInfo, skill *data.SkillInfo) {
	if target == nil || skill == nil || target.Dead {
		return
	}
	switch skill.SkillID {
	case skillConfusion:
		if jolts(target, skill.SkillID) {
			s.applyConfusionSilence(target, skill)
			handler.SendServerMessage(target.Session, msgConfused)
		}
	case skillArmBreaker:
		s.CancelInvisibility(target)
	}
}

func (s *SkillSystem) applyConfusionSilence(target *world.PlayerInfo, skill *data.SkillInfo) {
	if target.Silenced || target.HasBuff(skillSilence) {
		target.Silenced = true
		return
	}
	dur := skill.BuffDuration
	if dur <= 0 {
		dur = 8
	}
	buff := &world.ActiveBuff{
		SkillID:     skillSilence,
		TicksLeft:   dur * 5,
		SetSilenced: true,
	}
	old := target.AddBuff(buff)
	if old != nil {
		s.revertBuffStats(target, old)
	}
	target.Silenced = true
}

const (
	skillBoneBreak = int32(208)
	skillJoyOfPain = int32(218)

	boneBreakBonus = 10
	boneBreakGfx   = 6552 // 原本的 13119 超過客戶端的上限，會讓客戶端閃退
)

// applyIllusionistControlAttackEffect 骷髏毀壞打中玩家後，有機會讓人昏迷。
func (s *SkillSystem) applyIllusionistControlAttackEffect(target *world.PlayerInfo, skill *data.SkillInfo) {
	if !target.Dead && skill.SkillID == skillBoneBreak && jolts(target, skill.SkillID) {
		s.applyBoneBreakParalysis(target)
	}
}

func (s *SkillSystem) applyBoneBreakParalysis(target *world.PlayerInfo) {
	// Java `BONE_BREAK.start():24` 只在「目標未持 208 buff 且 isProbability」時生效。
	// Go 額外守衛 `target.Paralyzed` 避免覆蓋其他更高優先狀態（與 192/87 一致）。
	if target.Paralyzed || target.HasBuff(skillBoneBreak) {
		return
	}
	durTicks := (world.RandInt(2) + 1) * 5
	buff := &world.ActiveBuff{
		SkillID:      skillBoneBreak,
		TicksLeft:    durTicks,
		SetParalyzed: true,
	}
	old := target.AddBuff(buff)
	if old != nil {
		s.revertBuffStats(target, old)
	}
	target.Paralyzed = true
	// Java `BONE_BREAK.start():29` 對 PC 送 `S_Paralysis(5, true)` —— TYPE_STUN (5) 對應
	// wire byte 0x16（StunApply），並非 ParalysisApply(0x02)。S_Paralysis.java:79-85 切換顯示
	// 「衝擊之暈」效果而非「身體完全麻痺」訊息。
	handler.SendParalysis(target.Session, handler.StunApply)
	nearby := s.deps.World.GetNearbyPlayersInShow(target.X, target.Y, target.MapID, 0, target.ShowID)
	handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, boneBreakGfx))
}

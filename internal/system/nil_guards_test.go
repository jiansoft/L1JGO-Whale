package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 缺少參與者（nil 或空）時，輔助函式要安全地回傳空值，不可 panic。
func TestNpcHelpersHandleMissingParticipants(t *testing.T) {
	var ai *NpcAISystem
	empty := &NpcAISystem{}
	npc := &world.NpcInfo{}
	p := &world.PlayerInfo{}

	if got := ai.npcNearbyPlayersLikeJava(npc); got != nil {
		t.Error("nil 系統沒有附近玩家")
	}
	if got := empty.npcNearbyPlayersLikeJava(npc); got != nil {
		t.Error("沒有世界沒有附近玩家")
	}
	if got := nearbyNpcViewersFromState(nil, npc, 0, 0, 1); got != nil {
		t.Error("沒有世界沒有觀看者")
	}
	if got := ai.npcPhysicalSkillAreaTargetsLikeJava(npc, p, 1, 0); got != nil {
		t.Error("範圍高度為零沒有目標")
	}
	if ai.npcHasMoveDirectionToTargetLikeJava(nil, p) || ai.npcHasMoveDirectionToTargetLikeJava(npc, nil) {
		t.Error("缺少 NPC 或目標不可有移動方向")
	}
	if ai.npcHasTargetSightLikeJava(nil, p) || ai.npcHasTargetSightLikeJava(npc, nil) {
		t.Error("缺少 NPC 或目標不可有視線")
	}
	if tgt, ok := empty.npcMobSkillCompanionTargetLikeJava(npc, 50); tgt != nil || ok {
		t.Error("沒有世界沒有同伴目標")
	}
	if empty.executeNpcSelfSkill(nil, 1, 0, 10) || empty.executeNpcSkill(nil, p, 1, 0, 0, 0) || empty.executeNpcSkill(npc, nil, 1, 0, 0, 0) {
		t.Error("缺少 NPC 或目標不可施法")
	}
	if got := npcStepCandidatesToward(nil, 1, 1); got != nil {
		t.Error("沒有 NPC 沒有候選步")
	}
}

func TestItemUseHelpersHandleMissingDeps(t *testing.T) {
	var s *ItemUseSystem
	p := &world.PlayerInfo{}
	if got := s.itemUseViewers(p, 0); got != nil {
		t.Error("nil 系統沒有觀看者")
	}
	if s.itemUseLineOfSightBlockedLikeJava(p, 1, 1) {
		t.Error("沒有地圖資料不可視為被擋")
	}
	if got := applyPlayerPotionHealingModifiersLikeJava(nil, 7); got != 7 {
		t.Errorf("nil 玩家不修正治療量：%d", got)
	}
	if got := applyPlayerPotionHealingModifiersLikeJava(p, 0); got != 0 {
		t.Errorf("零治療量不修正：%d", got)
	}
	if npcMobSkillReuseDelayTicksLikeJava(0) != 0 || npcMobSkillReuseDelayTicksLikeJava(1) != 1 || npcMobSkillReuseDelayTicksLikeJava(401) != 3 {
		t.Error("重用延遲換算 tick 錯誤")
	}
}

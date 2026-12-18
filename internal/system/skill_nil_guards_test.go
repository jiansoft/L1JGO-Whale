package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// 技能入口收到不完整的參數（沒有施法者、目標或技能資料）時要直接略過。
func TestSkillEntryPointsIgnoreIncompleteArguments(t *testing.T) {
	s := &SkillSystem{}
	var none *SkillSystem
	player := &world.PlayerInfo{}
	skill := &data.SkillInfo{}
	npc := &world.NpcInfo{}

	s.castMagicScrollSkill(nil, player, skill, 0, 0, 0, time.Now())
	none.castMagicScrollSkill(nil, player, skill, 0, 0, 0, time.Now())
	s.executeShapeChangePlayer(nil, nil, player, skill)
	s.executeShapeChangePlayer(nil, player, nil, skill)
	s.executeShapeChangeNpc(nil, nil, skill, npc, nil)
	s.applyElementalFallDownToPlayer(nil, player, skill)
	s.applyElementalFallDownToPlayer(player, player, skill) // ElfAttr == 0
	applyElementalFallDownToNpc(nil, npc, 10)
	applyElementalFallDownToNpc(player, npc, 10)
	setElementalResDelta(1, nil, 5)
	s.applyAreaOfSilence(nil, skill, nil)
	s.applyAreaOfSilence(player, nil, nil)
	applyShapeChangeToNpc(nil, 1, 10)
	applyShapeChangeToNpc(npc, 0, 10)

	if s.canSkillReachTarget(nil, skill, 1, 0, 0) || s.canSkillReachTarget(player, nil, 1, 0, 0) {
		t.Error("缺少施法者或技能不可到達目標")
	}
	if shapeChangeProbability(nil, 1, 1) || hasPolymorphControlRing(nil) {
		t.Error("沒有施法者不可變身成功")
	}
	if fireBlessWeaponAllowed(nil, nil) || fireBlessWeaponAllowed(player, nil) {
		t.Error("缺少玩家或道具表不可附魔")
	}
	if canTurnUndeadNpc(nil) || canTurnUndeadNpc(&world.NpcInfo{UndeadType: 2}) {
		t.Error("非不死系不可被 Turn Undead")
	}
	if ok, _ := checkBookmarkTeleportMapRule(5, nil, player); !ok {
		t.Error("沒有地圖資料時不限制傳送")
	}
}

func TestSummonEntryPointsIgnoreIncompleteArguments(t *testing.T) {
	var none *SummonSystem
	sum := &SummonSystem{}
	player := &world.PlayerInfo{}
	skill := &data.SkillInfo{}

	none.broadcastSummonCastVisual(player, skill, 0)
	sum.broadcastSummonCastVisual(player, skill, 0)
	sum.ExecuteElementalSummon(nil, nil, skill)
	sum.ExecuteElementalSummon(nil, player, nil)
	if sum.returnToNatureSucceeds(nil, skill, nil) || sum.returnToNatureSucceeds(player, nil, nil) || sum.returnToNatureSucceeds(player, skill, nil) {
		t.Error("缺少施法者、技能或召喚物不可成功")
	}
}

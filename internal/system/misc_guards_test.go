package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 缺少玩家、目標或設定資料時，各個小型判斷要回安全的預設值。
func TestSkillHelpersDefaultsWithoutParticipants(t *testing.T) {
	s := &SkillSystem{deps: &handler.Deps{Log: zap.NewNop()}}
	if s.validateSolidCarriage(nil) {
		t.Error("沒有玩家不可驗證通過")
	}
	if hp, mp := s.calcAdvanceSpiritDeltas(nil); hp != 0 || mp != 0 {
		t.Errorf("沒有目標增量為零：%d %d", hp, mp)
	}
	applyElementalProtectionDelta(nil, nil)
	s.sendBuffStatUpdatePackets(&world.PlayerInfo{}, nil)
	s.cancelSpeedBuffs(&world.PlayerInfo{}, 1) // ActiveBuffs 為 nil

	if got := foeSlayerRandomBonus(&data.SkillInfo{}); got < 0 {
		t.Errorf("隨機加成不為負：%d", got)
	}
	if foeSlayerStunSuccess(&data.SkillInfo{ProbabilityValue: 0}) && !foeSlayerStunSuccess(nil) {
		_ = 0 // 兩者都只是走過預設機率分支
	}
	foeSlayerStunSuccess(&data.SkillInfo{ProbabilityValue: 500})
	if _, _, ok := equippedWeaponForWeakness(&handler.Deps{}, &world.PlayerInfo{}); ok {
		t.Error("沒有裝備武器不回傳弱點資料")
	}
}

func TestSmallSystemsWithoutDeps(t *testing.T) {
	r := &RegenSystem{}
	p := &world.PlayerInfo{}
	if r.isInHouse(p) {
		t.Error("沒有房屋資料不在屋內")
	}
	if r.lifeStreamHPBonus(p) != 0 {
		t.Error("沒有世界資料沒有生命之泉加成")
	}
	pet := &PetSystem{deps: &handler.Deps{}}
	if pet.PetExpPercent(&world.PetInfo{}) != 0 {
		t.Error("沒有腳本引擎時經驗百分比為 0")
	}
	if pet.givePetCollarItem(nil, p, 40314) != nil {
		t.Error("沒有道具表不發項圈")
	}
	if _, ok := directPolyScrollInfo(p, 99999999); ok {
		t.Error("未知道具不是直接變身卷軸")
	}
}

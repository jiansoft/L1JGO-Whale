package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/data/datatest"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func TestUnequipWeaponRemovesWeaponDependentBuffsLikeJava(t *testing.T) {
	items, err := datatest.Items()
	if err != nil {
		t.Fatalf("讀取道具 YAML 失敗: %v", err)
	}
	ws := world.NewState()
	player := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 1,
		Session:   newSkillTestSession(t, 1),
		CharID:    1001,
		Name:      "weapon-buff-player",
		X:         100,
		Y:         100,
		MapID:     4,
		AC:        10,
	})
	weapon := &world.InvItem{ObjectID: 5001, ItemID: 1, Name: "dagger", Bless: 1, Equipped: true}
	player.Equip.Set(world.SlotWeapon, weapon)
	player.CurrentWeapon = world.WeaponVisualID("dagger")
	skill := newSkillBuffTestSystem(t, ws)
	equip := NewEquipSystem(&handler.Deps{
		World: ws,
		Items: items,
		Skill: skill,
		Log:   zap.NewNop(),
	})
	skill.applyBuffEffect(player, &data.SkillInfo{SkillID: 91, BuffDuration: 120})
	skill.applyBuffEffect(player, &data.SkillInfo{SkillID: 155, BuffDuration: 120})
	_ = drainSkillTestPackets(player.Session)

	equip.UnequipSlot(player.Session, player, world.SlotWeapon)

	if player.HasBuff(91) || !player.HasBuff(155) {
		t.Fatalf("卸下武器只解除反擊屏障，烈炎氣息不限武器：反擊屏障=%v 烈炎氣息=%v", player.HasBuff(91), player.HasBuff(155))
	}
	if player.AC != 10 {
		t.Fatalf("反擊屏障不影響防禦，AC=%d", player.AC)
	}
}

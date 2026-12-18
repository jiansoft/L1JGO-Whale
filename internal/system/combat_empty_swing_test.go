package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 玩家攻擊封包的目標不存在或已死亡時，照 Java 朝封包座標空揮：本人與旁人都收到攻擊動作。
// 目標還活著或是系統內部的攻擊要求，不走空揮。
func TestCombatSwingAtEmptyTarget(t *testing.T) {
	ws := world.NewState()
	maps := newSkillLOSTestMap(t)
	attacker := addSkillTestPlayer(ws, &world.PlayerInfo{CharID: 1, Name: "a", X: 100, Y: 100, MapID: 900,
		SessionID: 1, Session: newSkillTestSession(t, 1), Heading: 0})
	viewer := addSkillTestPlayer(ws, &world.PlayerInfo{CharID: 2, Name: "b", X: 101, Y: 100, MapID: 900,
		SessionID: 2, Session: newSkillTestSession(t, 2)})
	s := NewCombatSystem(&handler.Deps{World: ws, MapData: maps})
	swing := func(target int32) bool {
		drainSkillTestPackets(attacker.Session)
		drainSkillTestPackets(viewer.Session)
		ok := s.swingAtEmptyTarget(handler.AttackRequest{AttackerSessionID: 1, TargetID: target, TargetX: 102, TargetY: 100, FromClient: true})
		return ok
	}

	if !swing(999999) {
		t.Fatal("不存在的目標要空揮")
	}
	if attacker.Heading != 2 {
		t.Fatalf("要轉向封包座標（東），heading=%d", attacker.Heading)
	}
	if !hasOpcodePacket(drainSkillTestPackets(attacker.Session), packet.S_OPCODE_ATTACK) ||
		!hasOpcodePacket(drainSkillTestPackets(viewer.Session), packet.S_OPCODE_ATTACK) {
		t.Fatal("本人與旁人都要收到攻擊動作")
	}

	npc := &world.NpcInfo{ID: world.NextNpcID(), Impl: "L1Monster", MapID: 900, X: 102, Y: 100, HP: 0, MaxHP: 10, Dead: true}
	ws.AddNpc(npc)
	if !swing(npc.ID) {
		t.Fatal("已死亡的怪物要空揮")
	}
	npc.Dead, npc.HP = false, 10
	if swing(npc.ID) {
		t.Fatal("活著的怪物走一般攻擊流程")
	}
	if swing(viewer.CharID) {
		t.Fatal("活著的玩家走一般攻擊流程")
	}
	pet := &world.PetInfo{ID: world.NextNpcID(), MapID: 900, X: 102, Y: 100, HP: 5, MaxHP: 5}
	ws.AddPet(pet)
	sum := &world.SummonInfo{ID: world.NextNpcID(), MapID: 900, X: 102, Y: 100, HP: 5, MaxHP: 5}
	ws.AddSummon(sum)
	if swing(pet.ID) || swing(sum.ID) {
		t.Fatal("活著的寵物、召喚獸走一般攻擊流程")
	}

	attacker.Paralyzed = true
	if swing(999999) {
		t.Fatal("麻痺時交給一般流程拒絕")
	}
	attacker.Paralyzed = false

	// Update：玩家封包的空揮不進一般流程；內部要求照舊。
	s.QueueAttack(handler.AttackRequest{AttackerSessionID: 1, TargetID: 999999, TargetX: 100, TargetY: 99, IsMelee: true, FromClient: true})
	s.QueueAttack(handler.AttackRequest{AttackerSessionID: 1, TargetID: 999999, IsMelee: false})
	s.Update(0)
	if attacker.Heading != 0 {
		t.Fatalf("Update 要處理玩家封包的空揮（朝北），heading=%d", attacker.Heading)
	}
}

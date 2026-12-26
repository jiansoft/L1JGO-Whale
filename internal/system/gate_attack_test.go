package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// gate 在攻方旁邊放一道門，hp 是 0 代表打不壞。
func (s *siege) gate(hp int32) *world.DoorInfo {
	door := &world.DoorInfo{
		ID: world.NextDoorID(), DoorID: 1, GfxID: 89, X: duelX, Y: duelY - 1, MapID: s.attacker.MapID,
		HP: hp, MaxHP: hp, OpenStatus: world.DoorActionClose,
	}
	s.deps.World.AddDoor(door)
	return door
}

// 城門打得壞：血越少裂得越開，倒下後就能通行；血是 0 的門怎麼打都沒有用。
func TestCastleGateBreaks(t *testing.T) {
	s := newSiege(t)
	s.deps.World.UpdatePosition(s.attacker.SessionID, duelX, duelY, 4, 0)
	s.arm(t, s.attacker)
	hit := func(door *world.DoorInfo) { s.strike(s.attacker, door.ID, door.X, door.Y, false) }

	solid := s.gate(0)
	for range 30 {
		hit(solid)
	}
	if solid.Dead || solid.HP != 0 {
		t.Fatalf("打不壞的門變成 %+v", solid)
	}
	s.deps.World.RemoveDoor(solid.ID)

	door := s.gate(3000)
	cracked := false
	for range 3000 {
		if hit(door); door.Dead {
			break
		}
		cracked = cracked || door.DmgStatus != 0
	}
	if !door.Dead || !cracked {
		t.Fatalf("城門應該先裂開再倒下：倒下=%v 裂開=%v 剩 %d 血", door.Dead, cracked, door.HP)
	}
	if !door.IsPassable() {
		t.Error("倒下的城門應該可以通行")
	}
	hp := door.HP
	if hit(door); door.HP != hp {
		t.Error("倒下的城門不用再打")
	}
	if handler.RepairGate(door, s.deps); door.Dead || door.HP != door.MaxHP || door.IsPassable() {
		t.Errorf("修好的城門應該滿血並關上：%+v", door)
	}
}

// 太遠的門打不到；弓箭要有箭才射得出去。
func TestCastleGateTakesArrows(t *testing.T) {
	s := newSiege(t)
	s.deps.World.UpdatePosition(s.attacker.SessionID, duelX, duelY+5, 4, 0)
	door := s.gate(3000)
	s.strike(s.attacker, door.ID, door.X, door.Y, false)
	if door.HP != 3000 {
		t.Fatal("空手打不到六格外的城門")
	}
	s.combat.ExecuteRangedAttackOnNpc(s.attacker, door.ID)
	if door.HP != 3000 {
		t.Fatal("沒有箭射不出去")
	}
	const silverArrow = 40744
	bow := s.attacker.Inv.AddItem(180, 1, "短弓", 0, 0, false, 1)
	bow.Equipped = true
	s.attacker.Equip.Set(world.SlotWeapon, bow)
	arrows := s.attacker.Inv.AddItem(silverArrow, 500, "銀箭", 0, 0, true, 1)
	for range 300 {
		s.strike(s.attacker, door.ID, door.X, door.Y, true)
	}
	if door.HP >= 3000 || arrows.Count >= 500 {
		t.Errorf("箭應該射得到城門：剩 %d 血、%d 支箭", door.HP, arrows.Count)
	}
}

// 攻擊魔法打得到城門，起死回生術沒有效果。
func TestCastleGateTakesSpells(t *testing.T) {
	const energyBolt, sunburst, turnUndead, tripleArrow = 4, 46, 18, 132
	s := newSiege(t)
	s.deps.World.UpdatePosition(s.attacker.SessionID, duelX, duelY+1, 4, 0)
	door := s.gate(3000)
	cast := func(skillID int32) int32 {
		before := door.HP
		s.attacker.MP, s.attacker.MaxMP = 1000, 1000
		s.skill.executeAttackSkillOnGate(s.attacker.Session, s.attacker, s.deps.Skills.Get(skillID), door)
		s.drain()
		return before - door.HP
	}
	for _, id := range []int32{energyBolt, sunburst} {
		if cast(id) <= 0 {
			t.Errorf("魔法 %d 應該傷得到城門", id)
		}
	}
	s.arm(t, s.attacker)
	s.attacker.MP, s.attacker.MaxMP = 1000, 1000
	before := door.HP
	if s.cast(s.attacker, energyBolt, door.ID); door.HP >= before {
		t.Error("從客戶端對城門施法應該有效")
	}
	if cast(turnUndead) != 0 {
		t.Error("起死回生術對城門沒有效果")
	}
	s.attacker.Inv.AddItem(40744, 500, "銀箭", 0, 0, true, 1)
	total := int32(0)
	for range 50 {
		total += cast(tripleArrow)
	}
	if total <= 0 {
		t.Error("三重矢應該射得到城門")
	}
	s.deps.World.UpdatePosition(s.attacker.SessionID, duelX, duelY+40, 4, 0)
	if cast(energyBolt) != 0 {
		t.Error("太遠的城門打不到")
	}
}

// 客戶端點皇冠送的是攻擊封包：盟主站在旁邊點下去就占領城堡。
func TestClickingCrownTakesCastle(t *testing.T) {
	s := newSiege(t)
	pt := s.deps.Castles.Get(1).Tower
	s.npc(t, guardianTower, pt.X, pt.Y)
	s.info.WarTime = time.Now().Add(-time.Minute)
	s.castle.warEnd[1] = s.info.WarTime.Add(2 * time.Hour)
	NewCastleWarTickSystem(s.castle).Update(time.Second)
	s.declare()
	towers, _ := s.towersIn(1)
	s.breakTower(t, towers[0])
	_, crowns := s.towersIn(1)
	if len(crowns) != 1 {
		t.Fatalf("塔倒下後應該有一個皇冠，實際 %d", len(crowns))
	}
	s.deps.World.UpdatePosition(s.attacker.SessionID, pt.X, pt.Y+1, 4, 0)
	s.strike(s.attacker, crowns[0].ID, pt.X, pt.Y, false)
	if s.red.HasCastle != 1 || s.blue.HasCastle != 0 {
		t.Errorf("點皇冠後攻方城堡 %d、守方城堡 %d，應為 1 與 0", s.red.HasCastle, s.blue.HasCastle)
	}
}

// 門裂開與倒下時，附近的人要收到動作封包。
func TestGateDamageIsShown(t *testing.T) {
	s := newSiege(t)
	s.deps.World.UpdatePosition(s.attacker.SessionID, duelX, duelY, 4, 0)
	door := s.gate(6000)
	s.drain()
	damageGate(s.deps, door, 0)
	damageGate(s.deps, door, 5000)
	damageGate(s.deps, door, 5000)
	actions := 0
	for _, raw := range drainSkillTestPackets(s.attacker.Session) {
		if raw[0] == packet.S_OPCODE_ACTION {
			actions++
		}
	}
	if actions != 2 {
		t.Errorf("裂開與倒下應各通知一次，實際 %d 次", actions)
	}
}

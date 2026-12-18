package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 寵物「攻擊指定」選好目標：怪物目標在攻擊或警戒態勢才採用，
// 玩家等非怪物目標回「請選擇正確的對象」（328），別人的寵物不能指揮。
func TestHandleSelectTarget(t *testing.T) {
	deps := newFlowDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	other, _ := newPlayer(t, deps, 2, "乙")
	mob := &world.NpcInfo{ID: world.NextNpcID(), Impl: "L1Monster", MapID: p.MapID, X: p.X + 1, Y: p.Y, HP: 10, MaxHP: 10}
	deps.World.AddNpc(mob)
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, X: p.X, Y: p.Y, MapID: p.MapID,
		HP: 10, MaxHP: 10, Status: world.PetStatusAggressive}
	deps.World.AddPet(pet)
	pick := func(petID, targetID int32) {
		handler.HandleSelectTarget(sess, request(petID, byte(0), targetID), deps)
	}

	pick(pet.ID, mob.ID)
	if pet.AggroTarget != mob.ID {
		t.Fatalf("攻擊態勢要採用怪物目標 aggro=%d", pet.AggroTarget)
	}

	pet.AggroTarget = 0
	pet.Status = world.PetStatusDefensive
	pick(pet.ID, mob.ID)
	if pet.AggroTarget != 0 {
		t.Fatal("防禦態勢不接受指定目標")
	}

	pet.Status = world.PetStatusAlert
	pick(pet.ID, mob.ID)
	if pet.AggroTarget != mob.ID {
		t.Fatal("警戒態勢要接受指定目標")
	}

	drain(sess)
	pet.AggroTarget = 0
	pick(pet.ID, other.CharID)
	if pet.AggroTarget != 0 || !contains(drain(sess), 71, []byte{0x48, 0x01}) {
		t.Fatal("玩家目標要回 328")
	}

	foreign := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: other.CharID, MapID: p.MapID, Status: world.PetStatusAggressive}
	deps.World.AddPet(foreign)
	pick(foreign.ID, mob.ID)
	if foreign.AggroTarget != 0 {
		t.Fatal("不能指揮別人的寵物")
	}
}

// 封包不完整、主人死亡或傳送中、寵物不在主人的地圖或副本時都不採用目標。
func TestHandleSelectTargetRejects(t *testing.T) {
	deps := newFlowDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	mob := &world.NpcInfo{ID: world.NextNpcID(), Impl: "L1Monster", MapID: p.MapID, X: p.X + 1, Y: p.Y, HP: 10, MaxHP: 10}
	deps.World.AddNpc(mob)
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, X: p.X, Y: p.Y, MapID: p.MapID,
		HP: 10, MaxHP: 10, Status: world.PetStatusAggressive}
	deps.World.AddPet(pet)
	pick := func() {
		handler.HandleSelectTarget(sess, request(pet.ID, byte(0), mob.ID), deps)
	}

	handler.HandleSelectTarget(sess, request(pet.ID, byte(0)), deps)
	if pet.AggroTarget != 0 {
		t.Fatal("封包不完整不可採用目標")
	}

	cases := []struct {
		name  string
		setup func()
		reset func()
	}{
		{"主人死亡", func() { p.Dead = true }, func() { p.Dead = false }},
		{"主人傳送中", func() { p.HasTeleport = true }, func() { p.HasTeleport = false }},
		{"不同副本", func() { pet.ShowID = p.ShowID + 1 }, func() { pet.ShowID = p.ShowID }},
		{"不同地圖", func() { pet.MapID = p.MapID + 1 }, func() { pet.MapID = p.MapID }},
	}
	for _, c := range cases {
		c.setup()
		pick()
		c.reset()
		if pet.AggroTarget != 0 {
			t.Fatalf("%s：不可採用目標", c.name)
		}
	}

	pick()
	if pet.AggroTarget != mob.ID {
		t.Fatal("條件都符合時要採用目標")
	}
}

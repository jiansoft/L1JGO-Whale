package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func TestKeyedDoors(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	add := func(doorID int32) *world.DoorInfo {
		door := &world.DoorInfo{ID: world.NextDoorID(), DoorID: doorID, X: p.X, Y: p.Y, MapID: p.MapID, OpenStatus: world.DoorActionClose}
		deps.World.AddDoor(door)
		return door
	}
	click := func(door *world.DoorInfo) {
		handler.HandleOpen(sess, request(uint16(0), uint16(0), door.ID), deps)
		drain(sess)
	}
	crystal, gold, silver := add(5001), add(6006), add(6007)
	for _, door := range []*world.DoorInfo{crystal, gold, silver} {
		if click(door); door.IsPassable() {
			t.Errorf("沒有鑰匙不該打開門 %d", door.DoorID)
		}
	}
	give(t, deps, p, 40163, 1)
	give(t, deps, p, 40163, 1) // 鑰匙不能疊放
	click(gold)
	click(gold) // 開著的時候不再用掉鑰匙
	if !gold.IsPassable() || total(p, 40163) != 1 {
		t.Errorf("黃金鑰匙應該用掉一把打開門：開=%v 剩 %d 把", gold.IsPassable(), total(p, 40163))
	}
	give(t, deps, p, 40313, 1)
	if click(silver); !silver.IsPassable() || total(p, 40313) != 0 {
		t.Error("銀鑰匙應該打開另一道門")
	}
}

func TestAtonement(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	npc := addNpc(t, deps, 70530, p.X, p.Y)
	for _, c := range []struct {
		name          string
		lawful, count int32
		gold          int32
		left          int32
	}{
		{"正義值不夠", 29999, 8, 700000, 8},
		{"PK 次數不到五次", 30000, 4, 700000, 4},
		{"錢不夠", 30000, 8, 699999, 8},
		{"減少五次", 30000, 8, 700000, 3},
	} {
		p.Inv = world.NewInventory()
		give(t, deps, p, world.AdenaItemID, c.gold)
		p.Lawful, p.PKCount = c.lawful, c.count
		handler.HandleNpcAction(sess, request(npc.ID, "pk"), deps)
		drain(sess)
		if p.PKCount != c.left {
			t.Errorf("%s：PK 次數剩 %d，應該是 %d", c.name, p.PKCount, c.left)
		}
		if paid := total(p, world.AdenaItemID) != c.gold; paid != (c.left != c.count) {
			t.Errorf("%s：付錢=%v", c.name, paid)
		}
	}
}

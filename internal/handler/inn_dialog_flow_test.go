package handler_test

// 旅館 NPC：租房與會議廳、用鑰匙進房、退房退款。

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

func TestInnRoomAndHall(t *testing.T) {
	deps := newServerDeps(t)
	const innNpc, npcObj, keyItem = int32(70012), int32(700), int32(40312)
	rooms := map[int32]*persist.InnRoom{}
	for i := range int32(16) {
		rooms[i] = &persist.InnRoom{NpcID: innNpc, RoomNumber: i, Hall: i >= 8}
	}
	deps.InnRooms[innNpc] = rooms
	deps.ItemCreate = nil
	deps.World.AddNpc(&world.NpcInfo{ID: npcObj, NpcID: innNpc, Name: "旅館主人", X: 33000, Y: 33000, MapID: 4})

	p, sess := newPlayer(t, deps, 1, "甲")
	p.X, p.Y, p.Str, p.Con = 33000, 33000, 18, 18
	give(t, deps, p, world.AdenaItemID, 100_000)

	act := func(action string) {
		p.X, p.Y, p.MapID, p.ShowID = 33000, 33000, 4, 0
		handler.HandleNpcAction(sess, request(npcObj, action), deps)
		drain(sess)
	}
	rent := func(amount int32) {
		handler.HandleInnRental(sess, request(int32(npcObj), amount, byte(0), "inn2"), p, deps)
		drain(sess)
	}

	for class, action := range map[int16]string{1: "room", 0: "hall"} {
		p.ClassType = class
		before := total(p, world.AdenaItemID)
		act(action)
		if p.PendingInnNpcObjID != npcObj {
			t.Fatalf("%s：應開啟租用視窗", action)
		}
		rent(0)
		act(action)
		rent(9) // 超過上限
		if total(p, keyItem) != 0 {
			t.Fatalf("%s：超量不應給鑰匙", action)
		}
		act(action)
		rent(8)
		if total(p, keyItem) != 8 || total(p, world.AdenaItemID) != before-2400 {
			t.Fatalf("%s：鑰匙 %d 金幣 %d", action, total(p, keyItem), before-total(p, world.AdenaItemID))
		}
		act(action) // 已租用
		if p.PendingInnNpcObjID != 0 {
			t.Fatalf("%s：已租用不可再租", action)
		}

		handler.HandleNpcAction(sess, request(npcObj, "enter"), deps)
		drain(sess)
		if p.MapID == 4 {
			t.Fatalf("%s：應能用鑰匙進房", action)
		}

		act("return")
		if total(p, keyItem) != 0 || total(p, world.AdenaItemID) != before-2400+220 {
			t.Fatalf("%s：退房後鑰匙 %d 金幣 %d", action, total(p, keyItem), total(p, world.AdenaItemID))
		}
		act("return") // 沒有租房
		act("enter")
	}

	// 非王族不能租會議廳；沒錢租不了房
	p.ClassType = 1
	act("hall")
	if p.PendingInnNpcObjID != 0 {
		t.Fatal("非王族不可租會議廳")
	}
	p.Inv = world.NewInventory()
	act("room")
	rent(1)
	if total(p, keyItem) != 0 {
		t.Fatal("沒錢不應拿到鑰匙")
	}
}

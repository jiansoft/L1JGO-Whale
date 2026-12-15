package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 各種實體進入視野時記錄下來，走遠後移除；隱身的人從畫面消失。
func TestVisibilityTracksEveryEntityKind(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")
	w.inField(t, p)
	ws := w.deps.World
	ws.UpdatePosition(other.SessionID, p.X+1, p.Y, p.MapID, 0)
	p.Known = world.NewKnownEntities()
	other.PoisonType, other.CurseType = 1, 1

	id := world.NextNpcID
	ws.AddSummon(&world.SummonInfo{ID: id(), OwnerCharID: 2, NpcID: 45005, X: p.X, Y: p.Y + 1, MapID: p.MapID})
	ws.AddDoll(&world.DollInfo{ID: id(), OwnerCharID: 2, X: p.X, Y: p.Y + 1, MapID: p.MapID})
	ws.AddHierarch(&world.HierarchInfo{ID: id(), OwnerCharID: 2, X: p.X, Y: p.Y + 1, MapID: p.MapID})
	ws.AddFollower(&world.FollowerInfo{ID: id(), OwnerCharID: 2, NpcID: 45005, X: p.X, Y: p.Y + 1, MapID: p.MapID})
	ws.AddPet(&world.PetInfo{ID: id(), OwnerCharID: 2, NpcID: highWolf, X: p.X, Y: p.Y + 1, MapID: p.MapID})
	ws.AddGroundItem(&world.GroundItem{ID: id(), ItemID: world.AdenaItemID, Count: 1, X: p.X, Y: p.Y, MapID: p.MapID})
	corpse := w.npc(t, 45005, p.X+2, p.Y)
	corpse.Dead, corpse.DeleteTimer = true, 100

	sys := NewVisibilitySystem(ws, w.deps)
	run := func() {
		sys.Update(0)
		sys.Update(0) // 每兩個 tick 做一次
		w.drain()
	}
	seen := func() []int {
		k := p.Known
		return []int{len(k.Players), len(k.Npcs), len(k.Summons), len(k.Dolls), len(k.Hierarchs), len(k.Followers), len(k.Pets), len(k.GroundItems)}
	}
	run()
	run() // 持續在視野內只更新位置
	for i, n := range seen() {
		if n == 0 {
			t.Errorf("第 %d 類實體沒有被看見：%v", i, seen())
		}
	}

	other.PoisonType, other.CurseType = 4, 0
	delete(p.Known.Players, other.CharID)
	run()
	other.Invisible = true
	run()
	if len(p.Known.Players) != 0 {
		t.Error("隱身的玩家應從畫面移除")
	}
	other.Invisible = false
	run()

	ws.UpdatePosition(p.SessionID, p.X+200, p.Y, p.MapID, 0)
	run()
	for i, n := range seen() {
		if n != 0 {
			t.Errorf("走遠後第 %d 類實體仍在清單：%v", i, seen())
		}
	}
}

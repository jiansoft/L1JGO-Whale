package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 水晶洞窟：打倒冰之女王禁衛兵，對應的門才會開；重生時關上。
func TestCrystalCaveDoors(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	respawn := NewNpcRespawnSystem(w.deps.World, nil, w.deps)
	door := &world.DoorInfo{ID: world.NextDoorID(), DoorID: 5003, X: sweepX, Y: sweepY, MapID: sweepMap, OpenStatus: world.DoorActionClose}
	other := &world.DoorInfo{ID: world.NextDoorID(), DoorID: 5004, X: sweepX, Y: sweepY, MapID: sweepMap, OpenStatus: world.DoorActionClose}
	w.deps.World.AddDoor(door)
	w.deps.World.AddDoor(other)
	guard := w.npc(t, 46145, sweepX+3, sweepY)
	guard.SpawnMapID, guard.RespawnDelay = sweepMap, 60
	handleNpcDeath(guard, p, []*world.PlayerInfo{p}, w.deps)
	if !door.IsPassable() || other.IsPassable() {
		t.Fatalf("只有對應的門該打開：%v %v", door.IsPassable(), other.IsPassable())
	}
	w.drain()
	p.X += 200 // 玩家看得到時不重生
	w.deps.World.UpdatePosition(p.SessionID, p.X, p.Y, sweepMap, 0)
	guard.DeleteTimer, guard.RespawnTimer = 0, 1
	respawn.Update(time.Millisecond)
	if guard.Dead || door.IsPassable() {
		t.Errorf("禁衛兵重生後門要關上：倒下=%v 門開著=%v", guard.Dead, door.IsPassable())
	}
}

// 每一道門都有一個同地圖的禁衛兵，不然打倒了也不會開。
func TestCrystalDoorsHaveGuards(t *testing.T) {
	doors, err := data.LoadDoorTable("../../data/yaml/door_gfx.yaml", "../../data/yaml/door_spawn.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spawns, err := data.LoadSpawnList("../../data/yaml/spawn_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	guarded := map[[2]int32]bool{}
	for _, s := range spawns {
		guarded[[2]int32{handler.CrystalDoorOf(s.NpcID), int32(s.MapID)}] = true
	}
	found := 0
	for _, d := range doors.Spawns() {
		if d.ID >= 5001 && d.ID <= 5010 {
			if found++; !guarded[[2]int32{d.ID, int32(d.MapID)}] {
				t.Errorf("門 %d（地圖 %d）沒有禁衛兵", d.ID, d.MapID)
			}
		}
	}
	if found != 10 {
		t.Errorf("水晶洞窟應該有 10 道門，找到 %d", found)
	}
}

// 用鑰匙打開的門，時間到會自動關上。
func TestKeyedDoorClosesByItself(t *testing.T) {
	w := newFullWorld(t)
	door := &world.DoorInfo{ID: world.NextDoorID(), DoorID: 6006, X: sweepX, Y: sweepY, MapID: sweepMap, OpenStatus: world.DoorActionOpen}
	w.deps.World.AddDoor(door)
	door.CloseAfter(2)
	respawn := NewNpcRespawnSystem(w.deps.World, nil, w.deps)
	respawn.Update(time.Millisecond)
	if !door.IsPassable() {
		t.Error("時間還沒到")
	}
	respawn.Update(time.Millisecond)
	if door.IsPassable() {
		t.Error("時間到了該關上")
	}
}

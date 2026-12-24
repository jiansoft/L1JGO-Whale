package system

import (
	"encoding/binary"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// meters 取出血條封包：物件編號 → 百分比。
func meters(packets [][]byte) map[int32]uint16 {
	out := map[int32]uint16{}
	for _, p := range packets {
		if p[0] == packet.S_OPCODE_HP_METER {
			out[int32(binary.LittleEndian.Uint32(p[1:]))] = binary.LittleEndian.Uint16(p[5:])
		}
	}
	return out
}

func TestHPBars(t *testing.T) {
	w := newFullWorld(t)
	ws := w.deps.World
	gm, mate, other := w.player(t, 1, "甲"), w.player(t, 2, "隊友"), w.player(t, 3, "乙")
	other.HP, other.MaxHP = 250, 1000
	ws.Parties.CreateParty(gm.CharID, mate.CharID, world.PartyTypeNormal)
	monster := w.npc(t, 45005, gm.X+1, gm.Y+1)
	monster.HP, monster.MaxHP = 50, 100
	corpse := w.npc(t, 45005, gm.X+2, gm.Y+1)
	corpse.Dead = true
	merchant := w.npc(t, 45005, gm.X+3, gm.Y+1)
	merchant.Impl = "L1Merchant"
	add := func(owner int32) (sum *world.SummonInfo, pet *world.PetInfo) {
		sum = &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: owner, X: gm.X, Y: gm.Y + 1, MapID: gm.MapID, HP: 3, MaxHP: 10}
		pet = &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: owner, X: gm.X, Y: gm.Y + 1, MapID: gm.MapID, HP: 4, MaxHP: 10}
		ws.AddSummon(sum)
		ws.AddPet(pet)
		return sum, pet
	}
	mySummon, myPet := add(gm.CharID)
	summon, pet := add(other.CharID)

	sys := NewVisibilitySystem(ws, w.deps)
	look := func() map[int32]uint16 { // 實體的外觀封包很多，先讓它們進入視野再看血條
		sys.updateHPBars(gm)
		return meters(drainSkillTestPackets(gm.Session))
	}
	for id := range map[int32]bool{monster.ID: true, corpse.ID: true, merchant.ID: true} {
		gm.Known.Npcs[id] = world.KnownPos{}
	}
	gm.Known.Players[mate.CharID], gm.Known.Players[other.CharID] = world.KnownPos{}, world.KnownPos{}
	gm.Known.Summons[mySummon.ID], gm.Known.Summons[summon.ID] = world.KnownPos{}, world.KnownPos{}
	gm.Known.Pets[myPet.ID], gm.Known.Pets[pet.ID] = world.KnownPos{}, world.KnownPos{}

	expect := func(when string, want map[int32]uint16) {
		t.Helper()
		got := look()
		if len(got) != len(want) {
			t.Fatalf("%s：送出 %v，應為 %v", when, got, want)
		}
		for id, ratio := range want {
			if got[id] != ratio {
				t.Fatalf("%s：送出 %v，應為 %v", when, got, want)
			}
		}
	}
	expect("沒有開啟", nil)
	gm.HPBars = true
	expect("開啟", map[int32]uint16{monster.ID: 50, other.CharID: 25, summon.ID: 30, pet.ID: 40})
	expect("血量沒變", nil)
	monster.HP = 20
	expect("怪物受傷", map[int32]uint16{monster.ID: 20})
	monster.Dead = true
	delete(gm.Known.Pets, pet.ID)
	expect("死亡與離開畫面", map[int32]uint16{monster.ID: 0xFF, pet.ID: 0xFF})
	ws.Parties.AddMember(gm.CharID, other.CharID)
	expect("加入隊伍後由隊伍系統更新", nil)
	if _, tracked := gm.Known.HPBars[other.CharID]; tracked {
		t.Fatal("隊友不該留在血條紀錄裡")
	}
	gm.HPBars = false
	expect("關閉", map[int32]uint16{summon.ID: 0xFF})
	expect("關閉後", nil)
}

func TestShowTraps(t *testing.T) {
	w := newFullWorld(t)
	gm := w.player(t, 1, "甲")
	w.deps.TrapMgr = world.NewTrapManager(&data.TrapData{
		Templates: map[int32]*data.TrapTemplate{1: {TrapID: 1, Type: 4}},
		Spawns:    []data.TrapSpawn{{TrapID: 1, MapID: int32(gm.MapID), X: gm.X + 1, Y: gm.Y, Count: 1}},
	}, nil)
	trap := w.deps.TrapMgr.GetTrapsInScreen(gm.X, gm.Y, gm.MapID)[0]
	sys := NewVisibilitySystem(w.deps.World, w.deps)
	expect := func(when string, put, removed bool) {
		t.Helper()
		sys.updateTrapVisibility(gm)
		var gotPut, gotRemoved bool
		for _, p := range drainSkillTestPackets(gm.Session) {
			switch p[0] {
			case packet.S_OPCODE_PUT_OBJECT:
				gotPut = int32(binary.LittleEndian.Uint32(p[5:])) == trap.ID && binary.LittleEndian.Uint16(p[9:]) == trapGroundGfx
			case packet.S_OPCODE_REMOVE_OBJECT:
				gotRemoved = int32(binary.LittleEndian.Uint32(p[1:])) == trap.ID
			}
		}
		if gotPut != put || gotRemoved != removed {
			t.Fatalf("%s：顯示=%v 移除=%v，應為 %v %v", when, gotPut, gotRemoved, put, removed)
		}
	}
	expect("沒有開啟", false, false)
	gm.ShowTraps = true
	expect("開啟", true, false)
	expect("已經顯示", false, false)
	trap.X++
	expect("重生到別的位置要先移除", false, true)
	expect("再顯示", true, false)
	w.deps.TrapMgr.DisableTrap(trap)
	expect("觸發後消失", false, true)
	trap.Alive = true
	expect("重生", true, false)
	gm.ShowTraps = false
	expect("關閉", false, true)
}

// 視野系統要真的呼叫 GM 的顯示功能，傳送後也會重新送出。
func TestVisibilitySystemRunsGMViews(t *testing.T) {
	w := newFullWorld(t)
	gm := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")
	gm.HPBars = true
	sys := NewVisibilitySystem(w.deps.World, w.deps)
	for range 2 {
		gm.Known.Reset()
		sys.Update(0)
		sys.Update(0)
		w.drain()
		if gm.Known.HPBars[other.CharID] != 50 {
			t.Fatalf("血條紀錄 %v", gm.Known.HPBars)
		}
	}
}

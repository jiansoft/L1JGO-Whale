package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 怪物追出活動範圍就傳回出生點；沒有設定的不受限；怨靈不能離開墓園。
func TestNpcRoamLimit(t *testing.T) {
	const soldierGhost int32 = 45912
	for _, tt := range []struct {
		name         string
		npcID        int32
		homeX, homeY int32
		limit        int32
		away         int32 // 開始時離出生點幾格，下一步會再遠一格
		back         bool
	}{
		{"剛走出範圍", highWolf, duelX, duelY, 5, 5, true},
		{"還在範圍內", highWolf, duelX, duelY, 5, 4, false},
		{"沒有限制", highWolf, duelX, duelY, 0, 12, false},
		{"怨靈在墓園外", soldierGhost, duelX, duelY, 0, 1, true},
	} {
		w := newFullWorld(t)
		p := w.player(t, 1, "甲")
		p.HP, p.MaxHP = 30000, 30000
		npc := w.npc(t, tt.npcID, tt.homeX, tt.homeY)
		npc.RoamLimit, npc.HP = tt.limit, npc.MaxHP-1
		x := tt.homeX + tt.away
		w.deps.World.UpdateNpcPosition(npc.ID, x, tt.homeY, 2)
		w.place(p, x+6, tt.homeY)
		npc.AggroTarget = p.SessionID
		AddHate(npc, p.SessionID, 100)
		for range 30 {
			w.npcAI.Update(0)
			w.drain()
			if npc.X != x || npc.Y != tt.homeY {
				break
			}
		}
		if back := npc.X == tt.homeX && npc.Y == tt.homeY; back != tt.back {
			t.Errorf("%s：走一步後在 (%d,%d)，傳回出生點=%v，應為 %v", tt.name, npc.X, npc.Y, back, tt.back)
		}
		if npc.HP != npc.MaxHP-1 {
			t.Errorf("%s：傳回出生點不補血", tt.name)
		}
	}
	inside := &world.NpcInfo{NpcID: soldierGhost, X: 32600, Y: 32660, MapID: graveMap}
	if strayed(inside) {
		t.Error("怨靈在墓園內不應傳回")
	}
}

// 標記成站著不動的怪物與 NPC 旁邊有人也不走動。
func TestNpcStandStill(t *testing.T) {
	for _, npcID := range []int32{45005, 70005} { // 青蛙、會走動的一般 NPC
		for _, still := range []bool{true, false} {
			w := newFullWorld(t)
			p := w.player(t, 1, "甲")
			w.place(p, duelX+3, duelY)
			npc := w.npc(t, npcID, duelX, duelY)
			npc.StandStill, npc.Agro = still, false
			if npc.MoveSpeed == 0 {
				npc.MoveSpeed = 640
			}
			moved := false
			for range 600 {
				w.npcAI.Update(0)
				w.drain()
				moved = moved || npc.X != duelX || npc.Y != duelY
			}
			if moved == still {
				t.Errorf("NPC %d：站著不動=%v，走動了=%v", npcID, still, moved)
			}
		}
	}
}

// 重生的隨從跟隊長有一樣的活動限制。
func TestMinionInheritsRoam(t *testing.T) {
	w := newFullWorld(t)
	leader := w.npc(t, highWolf, duelX, duelY)
	leader.RoamLimit, leader.StandStill = 60, true
	mob := NewNpcRespawnSystem(w.deps.World, w.deps.MapData, w.deps).createMinion(w.deps.Npcs.Get(highWolf), duelX+1, duelY, leader)
	if mob.RoamLimit != 60 || !mob.StandStill {
		t.Errorf("隨從 %d %v", mob.RoamLimit, mob.StandStill)
	}
}

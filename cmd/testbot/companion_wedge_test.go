package main

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// 旁邊站著 NPC 時，伺服器不讓人走過去，要繞開；正式伺服器上有兩隻一直往 NPC 身上走，出不來。
func TestLeavesTheWallAroundNPC(t *testing.T) {
	now := time.Now()
	for at, npc := range map[point]point{{33105, 33378}: {33106, 33377}, {33080, 33369}: {33080, 33368}} {
		b := fighter(t, 8, 120)
		b.onTerrain(t)
		b.mode, b.mapID, b.at = modeFree, 4, at
		b.actors[9001] = actor{at: npc}
		for range wedgeReach {
			if _, _, ok := b.unwedge(now); !ok {
				break
			}
			if b.at == npc {
				t.Errorf("%v：走到 NPC 站的 %v", at, npc)
			}
		}
		if len(b.wayOut) > 0 || !b.crew.lands.joined(b.crew.maps, b.mapID, b.at, b.nearestTown().at) {
			t.Errorf("%v：繞過 NPC 走到 %v，還是走不到村莊", at, b.at)
		}
	}
}

// 陷在牆裡：有卷軸就回村，沒有就走回旁邊能走的地方；正式伺服器上真的有人站在這些格子裡。
func TestLeavesTheWall(t *testing.T) {
	now := time.Now()
	for _, at := range []place{
		{400, point{32560, 32714}}, {4, point{33178, 33183}}, {4, point{33137, 33369}}, {4, point{33091, 33393}}, {4, point{32601, 32767}},
		{4, point{32746, 32463}}, {4, point{32632, 32800}}, {4, point{32750, 32416}}, {4, point{32745, 32464}}, {4, point{33105, 33378}},
		{4, point{32643, 32543}}, {4, point{32606, 33172}}, {4, point{32748, 32457}}, {4, point{32751, 32416}}, {4, point{32629, 32758}},
		{4, point{33080, 33369}}, {4, point{32745, 32662}}, {4, point{33077, 33370}}, {4, point{32749, 32416}}, {4, point{32748, 32429}}, {4, point{32740, 32418}},
	} {
		b := fighter(t, 10, 200)
		b.onTerrain(t)
		b.mode, b.mapID, b.at = modeFree, at.mapID, at.at
		if first, _ := b.roam(now); first == nil || first.RawBytes()[0] != packet.C_OPCODE_MOVE || b.wayAt != (place{b.mapID, b.at}) {
			t.Errorf("%v：最優先的事是離開牆裡", at)
		}
		b.at, b.wayOut = at.at, nil
		steps := 0
		for ; (b.boxed(b.at) || len(b.wayOut) > 0) && steps <= wedgeReach; steps++ {
			from := b.at
			pkt, _, _ := b.unwedge(now)
			if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_MOVE || b.at.distance(from) != 1 {
				t.Errorf("%v：應該走一步", at)
				break
			}
		}
		if town := b.nearestTown(); b.boxed(b.at) || town.mapID == b.mapID && !b.crew.lands.joined(b.crew.maps, b.mapID, b.at, town.at) {
			t.Errorf("%v：走了 %d 步到 %v，還是走不到村莊", at, steps, b.at)
		}
		if _, _, ok := b.unwedge(now); ok {
			t.Errorf("%v：已經出來了", at)
		}
		b.at = at.at
		b.give(t, 77, homeScrollID, 1, "")
		if pkt, _, _ := b.unwedge(now); used(pkt) != 77 {
			t.Errorf("%v：有卷軸就用卷軸", at)
		}
		if pkt, _, _ := b.unwedge(now); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_MOVE {
			t.Errorf("%v：卷軸剛用過，先用走的", at)
		}
	}
}

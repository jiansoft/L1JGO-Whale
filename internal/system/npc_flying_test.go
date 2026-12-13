package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 飛行中的怪物（風龍等）要在玩家靠近 1 格內時降落，否則永遠看不到也打不到。
func TestFlyingNpcLandsWhenPlayerIsAdjacent(t *testing.T) {
	for _, tc := range []struct {
		name  string
		dist  int32
		hp    int32
		lands bool
	}{
		{"相鄰且滿血", 1, 100, true},
		{"距離 2 格", 2, 100, false},
		{"受傷中", 1, 99, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := world.NewState()
			player := addSkillTestPlayer(ws, &world.PlayerInfo{
				SessionID: 1, Session: newSkillTestSession(t, 1), CharID: 1001, Name: "target",
				X: 100 + tc.dist, Y: 100, MapID: 900, Known: world.NewKnownEntities(),
			})
			npc := &world.NpcInfo{
				ID: 2001, NpcID: 45681, GfxID: 2544, Impl: "L1Monster", Name: "lindvior",
				X: 100, Y: 100, MapID: 900, HP: tc.hp, MaxHP: 100,
			}
			ApplyNpcInitialHideLikeJava(npc)
			ws.AddNpc(npc)
			if got := world.NpcFlyingByte(npc); got != 2 {
				t.Fatalf("空中的飛行旗標 = %d，應為 2", got)
			}

			s := NewVisibilitySystem(ws, &handler.Deps{World: ws})
			if got := s.approachHiddenNpc(player, npc); got != tc.lands {
				t.Fatalf("降落 = %v，應為 %v", got, tc.lands)
			}
			if !tc.lands {
				return
			}
			if npc.HiddenStatus != world.NpcHiddenNone || world.NpcFlyingByte(npc) != 1 || npc.AggroTarget != player.SessionID {
				t.Fatalf("降落後 HiddenStatus=%d 飛行旗標=%d AggroTarget=%d", npc.HiddenStatus, world.NpcFlyingByte(npc), npc.AggroTarget)
			}
			packets := drainSkillTestPackets(player.Session)
			if len(packets) != 2 || packets[0][0] != packet.S_OPCODE_ACTION || packets[0][5] != 45 {
				t.Fatalf("應先送降落動作 45 再送 NPC pack，實際 %v", packets)
			}
		})
	}
}

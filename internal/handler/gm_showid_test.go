package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// GM 指令只作用、只通知 GM 所在的副本（ShowID）：召喚的怪物放在同一副本；
// 擊殺不會殺到別的副本的怪物；變身、隱身等廣播不會送給別的副本的玩家。
func TestGMCommandsRespectShowID(t *testing.T) {
	deps := newServerDeps(t)
	gm, gmSess := newPlayer(t, deps, 1, "管理員")
	gm.AccessLevel, gm.ShowID = 200, 7
	same, sameSess := newPlayer(t, deps, 2, "同副本")
	same.ShowID = 7
	other, otherSess := newPlayer(t, deps, 3, "別副本")
	other.ShowID = 8
	for _, p := range []*world.PlayerInfo{same, other} {
		deps.World.UpdatePosition(p.SessionID, gm.X+1, gm.Y, gm.MapID, 0)
	}
	run := func(text string) {
		drain(sameSess)
		drain(otherSess)
		handler.HandleGMCommand(gmSess, gm, text, deps)
		drain(gmSess)
	}

	run(".spawn 45005 1")
	var spawned *world.NpcInfo
	for _, n := range deps.World.NpcList() {
		if n.NpcID == 45005 {
			spawned = n
		}
	}
	if spawned == nil || spawned.ShowID != 7 {
		t.Fatalf("召喚的怪物要在 GM 的副本：%+v", spawned)
	}
	if len(drain(otherSess)) != 0 {
		t.Fatal("別副本的玩家不可看到召喚")
	}

	foreign := &world.NpcInfo{ID: world.NextNpcID(), NpcID: 45005, Impl: "L1Monster", MapID: gm.MapID, X: gm.X + 1, Y: gm.Y, HP: 10, MaxHP: 10, ShowID: 8}
	deps.World.AddNpc(foreign)
	run(".killall")
	if !spawned.Dead || foreign.Dead {
		t.Fatalf("只擊殺同副本的怪物：同=%v 別=%v", spawned.Dead, foreign.Dead)
	}

	run(".invisible")
	sameGot, otherGot := drain(sameSess), drain(otherSess)
	if !hasOpcode(sameGot, packet.S_OPCODE_REMOVE_OBJECT) || hasOpcode(otherGot, packet.S_OPCODE_REMOVE_OBJECT) {
		t.Fatal("隱身只通知同副本的玩家")
	}
	run(".invisible")
}

func hasOpcode(packets [][]byte, op byte) bool {
	for _, pk := range packets {
		if len(pk) > 0 && pk[0] == op {
			return true
		}
	}
	return false
}

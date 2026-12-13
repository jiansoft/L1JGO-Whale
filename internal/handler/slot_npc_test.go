package handler

import (
	"encoding/binary"
	"testing"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

func TestTalkToSlotNpcAsksForNextRingSlot(t *testing.T) {
	ws := world.NewState()
	player := addMovementShowIDPlayer(ws, &world.PlayerInfo{
		CharID: 1, Name: "p", X: 100, Y: 100, MapID: 4, SessionID: 1,
		Session: newMovementShowIDTestSession(t, 1),
	})
	ws.AddNpc(&world.NpcInfo{ID: 200_000_001, NpcID: slotNpcID, X: 101, Y: 100, MapID: 4})
	talk := binary.LittleEndian.AppendUint32([]byte{0}, 200_000_001)
	deps := &Deps{World: ws}

	for _, tt := range []struct {
		done  []int32
		asked int16
		level int32
	}{
		{nil, 3312, 76},
		{[]int32{79}, 3313, 81},
		{[]int32{79, 80}, 0, 0}, // 全部開通後只回訊息，不再詢問
	} {
		player.PendingYesNoType, player.PendingYesNoData = 0, 0
		for _, q := range tt.done {
			player.SetQuestStep(q, 255)
		}
		HandleNpcTalk(player.Session, packet.NewReader(talk), deps)
		if player.PendingYesNoType != tt.asked || player.PendingYesNoData != tt.level {
			t.Fatalf("done=%v asked=%d level=%d", tt.done, player.PendingYesNoType, player.PendingYesNoData)
		}
	}
}

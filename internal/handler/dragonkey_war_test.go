package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/system"
)

// 龍之鑰匙在攻城戰區域內回「沒有任何事情發生」（79），不開龍門選單。
func TestDragonKeyRefusedInWarArea(t *testing.T) {
	deps := newFlowDeps(t)
	castles, err := data.LoadCastleTable("../../data/yaml/castles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	deps.Castles = castles
	deps.DragonSlayer = system.NewDragonSlayerSystem(deps)
	p, sess := newPlayer(t, deps, 1, "甲")
	key := give(t, deps, p, 47010, 1)
	p.MapID, p.X, p.Y = 4, 33100, 32730 // 肯特城攻城範圍
	drain(sess)

	handler.HandleDragonKeyUse(sess, p, key, deps)
	pkts := drain(sess)
	if len(pkts) != 1 || pkts[0][0] != packet.S_OPCODE_MESSAGE_CODE || pkts[0][1] != 79 {
		t.Fatalf("應只回 79：%v", pkts)
	}
}

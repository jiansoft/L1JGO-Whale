package handler_test

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 旅館門（說話之島旅館 32600,32931 → 房間地圖 16384）：有有效鑰匙才傳送，依鑰匙種類到房間或會議室；
// 沒有鑰匙、鑰匙過期就當一般走路（Java Dungeon.checkInnKey）。不同地圖的旅館 NPC 不能用 enter。
func TestInnDoorNeedsValidKey(t *testing.T) {
	deps := newServerDeps(t)
	deps.Portals = must[*data.PortalTable](t)(data.LoadPortalTable("../../data/yaml/portal_list.yaml"))
	const innNpc = int32(70012)
	deps.InnRooms[innNpc] = map[int32]*persist.InnRoom{
		0: {NpcID: innNpc, RoomNumber: 0, KeyID: 9001},
		8: {NpcID: innNpc, RoomNumber: 8, KeyID: 9002, Hall: true},
	}
	p, sess := newPlayer(t, deps, 1, "旅客")
	walk := func() {
		deps.World.UpdatePosition(p.SessionID, 32599, 32931, 0, 0)
		w := packet.NewWriterWithOpcode(packet.C_OPCODE_MOVE)
		w.WriteH(32599)
		w.WriteH(32931)
		w.WriteC(2) // 向東走進門格
		p.LastMoveTime = 0
		handler.HandleMove(sess, packet.NewReader(w.RawBytes()), deps)
		drain(sess)
	}
	enter := func() {
		deps.World.UpdatePosition(p.SessionID, 32600, 32931, 0, 0)
		handler.HandleEnterPortal(sess, request(uint16(32600), uint16(32931)), deps)
		drain(sess)
	}
	at := func(x, y int32, m int16) bool { return p.X == x && p.Y == y && p.MapID == m }

	walk()
	if !at(32600, 32931, 0) {
		t.Fatalf("沒有鑰匙應當一般走路：(%d,%d,%d)", p.X, p.Y, p.MapID)
	}
	enter()
	if !at(32600, 32931, 0) {
		t.Fatal("沒有鑰匙不可經傳送門進房")
	}

	key := give(t, deps, p, 40312, 1)
	key.InnNpcID, key.InnKeyID, key.InnDueTime = innNpc, 9001, time.Now().Add(-time.Minute).Unix()
	walk()
	if p.MapID != 0 {
		t.Fatal("過期鑰匙不可進房")
	}
	key.InnDueTime = time.Now().Add(time.Hour).Unix()
	walk()
	if !at(32745, 32803, 16384) {
		t.Fatalf("房間鑰匙應傳送到房間：(%d,%d,%d)", p.X, p.Y, p.MapID)
	}
	key.InnKeyID, key.InnHall = 9002, true
	enter()
	if !at(32743, 32808, 16896) {
		t.Fatalf("會議室鑰匙應傳送到會議室：(%d,%d,%d)", p.X, p.Y, p.MapID)
	}

	// 旅館 NPC 在別張地圖：座標相同也不能 enter
	deps.World.AddNpc(&world.NpcInfo{ID: 800, NpcID: innNpc, Name: "旅館主人", X: 33000, Y: 33000, MapID: 5})
	deps.World.UpdatePosition(p.SessionID, 33000, 33000, 4, 0)
	handler.HandleNpcAction(sess, request(int32(800), "enter"), deps)
	if p.MapID != 4 {
		t.Fatal("不同地圖的 NPC 不能 enter")
	}
}

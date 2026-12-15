package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
)

// 走進固定傳送點與隨機傳送點會直接傳送；交易對象離線時取消交易；台版方向要先解碼。
func TestMoveIntoPortals(t *testing.T) {
	deps := newServerDeps(t)
	deps.Portals = must[*data.PortalTable](t)(data.LoadPortalTable("../../data/yaml/portal_list.yaml"))
	deps.RandomPortals = must[*data.RandomPortalTable](t)(data.LoadRandomPortalTable("../../data/yaml/portal_random_list.yaml"))
	p, sess := newPlayer(t, deps, 1, "甲")
	ws := deps.World
	step := func(heading byte) {
		p.LastMoveTime = 0
		raw := heading
		if deps.Config.Server.Language == 3 {
			raw ^= 0x49
		}
		handler.HandleMove(sess, request(uint16(0), uint16(0), raw), deps)
		drain(sess)
	}

	// 固定傳送點：TI → TIC1F（0,32477,32851）→（1,32669,32802）；從南邊往北走一步
	ws.UpdatePosition(p.SessionID, 32477, 32852, 0, 0)
	p.MoveSpeed = 1
	step(0)
	if p.MapID != 1 || p.X != 32669 || p.Y != 32802 {
		t.Fatalf("應被傳到 TIC1F：地圖 %d (%d,%d)", p.MapID, p.X, p.Y)
	}

	// 隨機傳送點：鬼屋起始區（5140,32769,32869）
	ws.UpdatePosition(p.SessionID, 32769, 32870, 5140, 0)
	step(0)
	if p.MapID != 5140 || p.Y == 32870 || p.Y == 32869 {
		t.Fatalf("應被隨機傳到中間區：地圖 %d (%d,%d)", p.MapID, p.X, p.Y)
	}

	// 交易對象已不在線上：移動時取消交易
	deps.Config.Server.Language = 3
	ws.UpdatePosition(p.SessionID, 33442, 32797, 4, 0)
	p.TradePartnerID = 987654
	step(2)
	if p.TradePartnerID != 0 {
		t.Fatal("交易對象不在線上時應取消交易")
	}
}

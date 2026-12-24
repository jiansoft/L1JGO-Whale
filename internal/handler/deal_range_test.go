package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
)

// depotSpy 數倉庫收到幾次要求。
type depotSpy struct {
	handler.WarehouseManager
	calls int
}

func (s *depotSpy) OpenWarehouse(*l1net.Session, *world.PlayerInfo, int32, int16) { s.calls++ }

func (s *depotSpy) HandleWarehouseOp(*l1net.Session, *packet.Reader, byte, int, *world.PlayerInfo) {
	s.calls++
}

// 買賣、倉庫、擺攤與修武器都要站在對方 5 格內，而且在同一張地圖、同一個副本。
func TestDealsNeedToStandNearby(t *testing.T) {
	deps := newServerDeps(t)
	deps.PrivShop = system.NewPrivateShopSystem(deps)
	spy := &depotSpy{}
	deps.Warehouse = spy
	p, sess := newPlayer(t, deps, 1, "甲")
	seller, ss := newPlayer(t, deps, 2, "乙")
	p.Level, p.Str, p.Con, p.WarehousePassword = 50, 50, 50, 123456
	give(t, deps, p, world.AdenaItemID, 1_000_000)
	npc := npcAt(deps, 7300, 70014, "L1Merchant", p) // 收購也販賣治癒藥水
	npc.X, npc.Y = seller.X, seller.Y
	goods := give(t, deps, seller, 40010, 100)
	handler.HandleShop(ss, request(byte(0), uint16(1), goods.ObjectID, int32(10), int32(100), uint16(0)), deps)
	if !seller.PrivateShop {
		t.Fatal("測試前提：乙應已擺攤")
	}

	sword := give(t, deps, p, 35, 1)
	adena := func() int32 { return total(p, world.AdenaItemID) }
	deals := map[string]func() bool{
		"買東西": func() bool {
			before := adena()
			handler.HandleBuySell(sess, request(npc.ID, byte(0), uint16(1), int32(0), int32(1)), deps)
			return adena() < before
		},
		"賣東西": func() bool {
			potion, before := give(t, deps, p, 40010, 1), adena()
			handler.HandleBuySell(sess, request(npc.ID, byte(1), uint16(1), potion.ObjectID, int32(1)), deps)
			return adena() > before
		},
		"跟擺攤的人買": func() bool {
			before := adena()
			handler.HandleQueryPrivateShop(sess, request(byte(0), seller.CharID), deps)
			handler.HandleBuySell(sess, request(seller.CharID, byte(0), uint16(1), int32(0), int32(1)), deps)
			return adena() < before
		},
		"存倉庫": func() bool {
			before := spy.calls
			handler.HandleBuySell(sess, request(npc.ID, byte(2), uint16(1), int32(1), int32(1)), deps)
			return spy.calls > before
		},
		"修武器": func() bool {
			sword.Durability = 3
			handler.HandleSelectList(sess, request(sword.ObjectID, npc.ID), deps)
			return sword.Durability == 0
		},
		"輸入倉庫密碼": func() bool {
			before := spy.calls
			handler.HandleWarehousePassword(sess, request(append(append([]any{byte(1)}, password(123456)...), npc.ID)...), deps)
			return spy.calls > before
		},
	}
	for _, spot := range []struct {
		name          string
		dx, dy        int32
		mapID, showID int32
		want          bool
	}{
		{"旁邊", 1, 0, 4, 0, true},
		{"斜角 5 格", 5, -5, 4, 0, true},
		{"6 格", 6, 0, 4, 0, false},
		{"上下 6 格", 0, 6, 4, 0, false},
		{"別張地圖", 1, 0, 5, 0, false},
		{"別的副本", 1, 0, 4, 9, false},
	} {
		deps.World.UpdatePosition(p.SessionID, npc.X+spot.dx, npc.Y+spot.dy, int16(spot.mapID), 0)
		p.ShowID = spot.showID
		for name, deal := range deals {
			if got := deal(); got != spot.want {
				t.Errorf("站在%s%s：成功=%v，應為 %v", spot.name, name, got, spot.want)
			}
			drain(sess)
			drain(ss)
		}
	}

	// 走遠之後按取消，血盟倉庫仍要解除鎖定
	before := spy.calls
	if handler.HandleBuySell(sess, request(npc.ID, byte(5), uint16(0)), deps); spy.calls != before+1 {
		t.Error("取消倉庫視窗不受距離限制")
	}
}

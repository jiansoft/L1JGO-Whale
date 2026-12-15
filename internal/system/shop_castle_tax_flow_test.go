package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 城堡範圍內的商店：玩家付原價＋城堡稅＋戰爭稅；城堡稅扣掉一成國稅歸城主，國稅歸亞丁，戰爭稅的一成歸狄亞得。
func TestShopCastleTaxGoesToTreasuries(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.Str, p.Con = 100, 100
	castle := w.deps.Castle.(*CastleSystem)
	for _, id := range []int32{4, 7, 8} {
		castle.castles[id] = &handler.CastleInfo{CastleID: id, TaxRate: 10}
	}
	cfg := w.deps.Castles.Get(4)
	if cfg == nil {
		t.Fatal("沒有奇巖城設定")
	}
	npc := w.npc(t, 70017, cfg.WarArea.X1+1, cfg.WarArea.Y1+1)
	npc.MapID = cfg.WarArea.Map
	shop := NewShopSystem(w.deps)
	give(t, w.deps, p, world.AdenaItemID, 10_000)

	// 原價 1000：城堡稅 100（國稅 10）、戰爭稅 150（狄亞得 15）→ 付 1250
	shop.BuyFromNpc(p.Session, dwords(1, 1), 1, p, flowShop, npc)
	w.drain()
	if got := total(p, world.AdenaItemID); got != 10_000-1250 {
		t.Fatalf("應付 1250，剩 %d", got)
	}
	if castle.castles[4].PublicMoney != 90 || castle.castles[7].PublicMoney != 10 || castle.castles[8].PublicMoney != 15 {
		t.Fatalf("奇巖=%d 亞丁=%d 狄亞得=%d", castle.castles[4].PublicMoney, castle.castles[7].PublicMoney, castle.castles[8].PublicMoney)
	}

	// 亞丁城自己的商店：國稅併入城堡稅
	aden := w.deps.Castles.Get(7)
	npc.X, npc.Y, npc.MapID = aden.WarArea.X1+1, aden.WarArea.Y1+1, aden.WarArea.Map
	shop.BuyFromNpc(p.Session, dwords(1, 1), 1, p, flowShop, npc)
	if castle.castles[7].PublicMoney != 10+100 {
		t.Fatalf("亞丁城應拿到全部城堡稅：%d", castle.castles[7].PublicMoney)
	}

	// 花光金幣時金幣從背包移除
	p.Inv.FindByItemID(world.AdenaItemID).Count = 1250
	npc.X, npc.Y, npc.MapID = cfg.WarArea.X1+1, cfg.WarArea.Y1+1, cfg.WarArea.Map
	shop.BuyFromNpc(p.Session, dwords(1, 1), 1, p, flowShop, npc)
	if p.Inv.FindByItemID(world.AdenaItemID) != nil {
		t.Fatal("金幣用完應移除")
	}
}

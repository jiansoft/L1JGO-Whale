package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// newTaxedShops 讓八座城的稅率各不相同（11～18%），才看得出商店算到哪一座。
func newTaxedShops(t *testing.T) (*fullWorld, *CastleSystem) {
	t.Helper()
	w := newFullWorld(t)
	castle := w.deps.Castle.(*CastleSystem)
	for id := range int32(8) {
		castle.castles[id+1] = &handler.CastleInfo{CastleID: id + 1, TaxRate: 11 + id}
	}
	return w, castle
}

// 商店的城堡稅看商人屬於哪個村莊，不看商人站在哪裡（l1j-tw L1CastleLocation.getCastleIdByNpcid）。
func TestVillageShopsPayTheirCastle(t *testing.T) {
	w, _ := newTaxedShops(t)
	shop := w.deps.Shop.(*ShopSystem)
	for _, tt := range []struct {
		name   string
		npcID  int32
		castle int32
	}{
		{"肯特", 70016, 1}, {"古魯丁", 70024, 1}, {"燃柳", 70079, 2}, {"銀騎士", 70073, 3}, {"風木", 70072, 3},
		{"沙漠綠洲", 70071, 3}, {"說話之島", 70010, 4}, {"奇岩", 70030, 4}, {"海音", 70082, 5}, {"威頓", 70045, 6},
		{"歐瑞", 70063, 6}, {"象牙塔", 70066, 6}, {"亞丁", 70047, 7}, {"歐姆地監", 70092, 8},
	} {
		npc := &world.NpcInfo{NpcID: tt.npcID, X: 1, Y: 1}
		if id, rate := shop.castleTax(npc); id != tt.castle || rate != 10+tt.castle {
			t.Errorf("%s的商人算到城堡 %d、稅率 %d，應為城堡 %d", tt.name, id, rate, tt.castle)
		}
	}

	// 不屬於任何村莊的商人，站在城堡裡也不收城堡稅
	area := w.deps.Castles.Get(4).WarArea
	stray := &world.NpcInfo{NpcID: 70017, X: area.X1 + 1, Y: area.Y1 + 1, MapID: area.Map}
	if id, rate := shop.castleTax(stray); id != 0 || rate != 0 {
		t.Fatalf("不屬於村莊的商人算到城堡 %d、稅率 %d", id, rate)
	}
	w.deps.Castles = nil
	if id, _ := shop.castleTax(&world.NpcInfo{NpcID: 70030}); id != 0 {
		t.Fatal("沒有城堡資料時不收城堡稅")
	}
}

// 在村莊商店買東西：玩家多付城堡稅與戰爭稅；城堡稅扣掉一成國稅歸城主，國稅歸亞丁，戰爭稅的一成歸狄亞得。
func TestShopCastleTaxGoesToTreasuries(t *testing.T) {
	w, castle := newTaxedShops(t)
	p := w.player(t, 1, "甲")
	p.Str, p.Con = 100, 100
	castle.castles[4].TaxRate = 50 // 城主調高稅率

	// buy 送出客戶端的購買封包，買下第一件商品，回傳原價與實付
	buy := func(npc *world.NpcInfo, adena int32) (price, paid int64) {
		t.Helper()
		p.Inv = world.NewInventory()
		give(t, w.deps, p, world.AdenaItemID, adena)
		item := w.deps.Shops.Get(npc.NpcID).SellingItems[0]
		handler.HandleBuySell(p.Session, reqBytes(npc.ID, byte(0), uint16(1), int32(0), int32(1)), w.deps)
		w.drain()
		if countOf(p, item.ItemID) == 0 {
			t.Fatalf("%s 沒買到東西", npc.Name)
		}
		return int64(item.SellingPrice), int64(adena - countOf(p, world.AdenaItemID))
	}
	treasuries := func() [3]int64 {
		return [3]int64{castle.castles[4].PublicMoney, castle.castles[7].PublicMoney, castle.castles[8].PublicMoney}
	}

	giran := w.npc(t, 70030, p.X, p.Y+1)
	price, paid := buy(giran, 1_000_000)
	if want := price + price*(50+warTaxRate)/100; price < 100 || paid != want {
		t.Fatalf("原價 %d 付了 %d，應付 %d", price, paid, want)
	}
	tax := price * 50 / 100
	want := [3]int64{tax - tax/10, tax / 10, price * warTaxRate / 100 / 10}
	if got := treasuries(); got != want {
		t.Fatalf("奇巖、亞丁、狄亞得的金庫 %v，應為 %v", got, want)
	}

	// 亞丁的商店沒有國稅，全部歸亞丁城
	before := treasuries()
	price, _ = buy(w.npc(t, 70047, p.X+1, p.Y+1), 1_000_000)
	if got := treasuries()[1] - before[1]; got != price*17/100 {
		t.Fatalf("亞丁城收到 %d，應為 %d", got, price*17/100)
	}

	// 金庫滿了就不再收，玩家照樣付稅
	castle.castles[4].PublicMoney = maxPublicMoney
	buy(giran, 1_000_000)
	if castle.castles[4].PublicMoney != maxPublicMoney {
		t.Fatalf("金庫超過上限：%d", castle.castles[4].PublicMoney)
	}

	// 剛好付得起時金幣從背包移除
	if buy(giran, int32(paid)); p.Inv.FindByItemID(world.AdenaItemID) != nil {
		t.Fatal("金幣用完應移除")
	}
}

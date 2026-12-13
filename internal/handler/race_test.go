package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
)

type fakeRace struct {
	RaceManager
	price int32
	ok    bool
}

func (f fakeRace) TicketPrice(int32) (int32, bool) { return f.price, f.ok }

func TestPurchasePriceRaceTicket(t *testing.T) {
	ticket := data.RaceTicketID(3, 5)
	raceShop := &data.Shop{PurchasingItems: []*data.ShopItem{{ItemID: data.RaceTicketItemID, PurchasingPrice: 500}}}
	otherShop := &data.Shop{PurchasingItems: []*data.ShopItem{{ItemID: 40308, PurchasingPrice: 1}}}

	tests := []struct {
		name      string
		shop      *data.Shop
		race      RaceManager
		itemID    int32
		wantPrice int32
		wantOK    bool
	}{
		{name: "已開獎的彩券依派彩收購", shop: raceShop, race: fakeRace{price: 1234, ok: true}, itemID: ticket, wantPrice: 1234, wantOK: true},
		{name: "未開獎不收", shop: raceShop, race: fakeRace{}, itemID: ticket},
		{name: "其他商店不收彩券", shop: otherShop, race: fakeRace{price: 1234, ok: true}, itemID: ticket},
		{name: "沒有賽跑系統不收", shop: raceShop, itemID: ticket},
		{name: "一般道具照表", shop: otherShop, itemID: 40308, wantPrice: 1, wantOK: true},
		{name: "表上沒有不收", shop: otherShop, itemID: 40309},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			price, ok := PurchasePrice(tt.shop, tt.itemID, &Deps{Race: tt.race})
			if price != tt.wantPrice || ok != tt.wantOK {
				t.Fatalf("PurchasePrice=%d,%v want %d,%v", price, ok, tt.wantPrice, tt.wantOK)
			}
		})
	}
}

func TestItemTableRaceTicketTemplate(t *testing.T) {
	items, err := data.LoadItemTable("../../data/yaml/weapon_list.yaml", "../../data/yaml/armor_list.yaml", "../../data/yaml/etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	base := items.Get(data.RaceTicketItemID)
	info := items.Get(data.RaceTicketID(12, 7))
	if base == nil || info == nil {
		t.Fatal("找不到彩券樣板")
	}
	if info.Name != base.Name+" 12-7" || info.InvGfx != base.InvGfx || !info.Stackable {
		t.Fatalf("彩券樣板=%+v", info)
	}
	if items.Get(data.RaceTicketID(12, 0)) != nil {
		t.Fatal("選手編號 0 不是彩券")
	}
}

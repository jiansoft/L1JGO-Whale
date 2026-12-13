package handler

import (
	"encoding/binary"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 裝備中與封印的道具不可出現在收購清單，否則一般客戶端就能把它賣掉。

func sellListInventory() (*world.Inventory, *world.InvItem) {
	inv := world.NewInventory()
	inv.AddItem(1, 1, "匕首", 0, 0, false, 1).Equipped = true
	inv.AddItem(1, 1, "匕首", 0, 0, false, 129)
	return inv, inv.AddItem(1, 1, "匕首", 0, 0, false, 1)
}

func TestNpcSellListSkipsProtectedItems(t *testing.T) {
	shops, err := data.LoadShopTable("../../data/yaml/shop_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	npcID, itemID := int32(0), int32(0)
	for id := int32(1); id < 200_000 && npcID == 0; id++ {
		if shop := shops.Get(id); shop != nil && len(shop.PurchasingItems) > 0 {
			npcID, itemID = id, shop.PurchasingItems[0].ItemID
		}
	}
	if npcID == 0 {
		t.Fatal("商店表沒有任何收購設定")
	}
	ws := world.NewState()
	sess := newHandlerTestSession(t, 1)
	inv, plain := sellListInventory()
	for _, it := range inv.Items {
		it.ItemID = itemID
	}
	ws.AddPlayer(&world.PlayerInfo{SessionID: 1, Session: sess, CharID: 1, Name: "甲", Inv: inv, Known: world.NewKnownEntities()})

	handleShopSell(sess, npcID, 9000, &Deps{World: ws, Shops: shops})

	for _, pkt := range drainHandlerTestPackets(sess) {
		if pkt[0] != packet.S_OPCODE_SHOP_SELL_LIST {
			continue
		}
		// [C opcode][D npc][H count]{[D objectID][D price]}
		if n := binary.LittleEndian.Uint16(pkt[5:7]); n != 1 || int32(binary.LittleEndian.Uint32(pkt[7:11])) != plain.ObjectID {
			t.Fatalf("清單應只有未裝備、未封印的那一件，count=%d", n)
		}
		return
	}
	t.Fatal("沒有收到收購清單")
}

func TestPrivateShopBuyListSkipsProtectedItems(t *testing.T) {
	sess := newHandlerTestSession(t, 1)
	inv, plain := sellListInventory()
	viewer := &world.PlayerInfo{CharID: 1, Inv: inv}
	ownerInv := world.NewInventory()
	sample := ownerInv.AddItem(1, 1, "匕首", 0, 0, false, 1)
	owner := &world.PlayerInfo{CharID: 2, Inv: ownerInv, ShopBuyList: []*world.PrivateShopBuy{
		{ItemObjectID: sample.ObjectID, ItemID: 1, BuyTotal: 1, BuyPrice: 10},
	}}

	sendPrivateShopBuyList(sess, viewer, owner, &Deps{})

	packets := drainHandlerTestPackets(sess)
	if len(packets) != 1 {
		t.Fatalf("封包數=%d", len(packets))
	}
	// [C opcode][C type][D owner][H count]{[C order][D objectID]...}
	if got := int32(binary.LittleEndian.Uint32(packets[0][9:13])); got != plain.ObjectID {
		t.Fatalf("應列出未裝備的那一件 got=%d want=%d", got, plain.ObjectID)
	}
}

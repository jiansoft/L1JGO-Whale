package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func TestHandleUseItemRoutesDirectPolyScrollToPolymorphManager(t *testing.T) {
	items, err := data.LoadItemTable(
		"../../data/yaml/weapon_list.yaml",
		"../../data/yaml/armor_list.yaml",
		"../../data/yaml/etcitem_list.yaml",
	)
	if err != nil {
		t.Fatalf("讀取物品資料失敗: %v", err)
	}

	ws := world.NewState()
	sess := &l1net.Session{ID: 1}
	player := &world.PlayerInfo{
		SessionID: sess.ID,
		Session:   sess,
		CharID:    1001,
		Name:      "direct-poly",
		Level:     50,
		Inv:       world.NewInventory(),
	}
	scroll := player.Inv.AddItemWithID(7001, 49220, 1, "妖魔密使變形卷軸", 472, 1000, true, 1)
	ws.AddPlayer(player)
	poly := &capturePolymorphManager{}
	deps := &Deps{World: ws, Items: items, Polymorph: poly, Log: zap.NewNop()}

	HandleUseItem(sess, useItemReader(scroll.ObjectID), deps)

	if poly.directPolyItemID != 49220 {
		t.Fatalf("直接變身卷軸應委派 Polymorph.UseDirectPolyScroll，got=%d", poly.directPolyItemID)
	}
}

func useItemReader(objectID int32) *packet.Reader {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_USE_ITEM)
	w.WriteD(objectID)
	return packet.NewReader(w.Bytes())
}

type captureItemUse struct {
	ItemUseManager
	enchantScrollID int32
}

func (c *captureItemUse) EnchantItem(_ *l1net.Session, _ *packet.Reader, _ *world.PlayerInfo, scroll *world.InvItem, _ *data.ItemInfo) {
	c.enchantScrollID = scroll.ItemID
}

// 飾品強化卷軸（use_type=del）要交給強化流程，而不是被當成沒有用途的道具。
func TestHandleUseItemRoutesAccessoryEnchantScroll(t *testing.T) {
	items, err := data.LoadItemTable("../../data/yaml/weapon_list.yaml", "../../data/yaml/armor_list.yaml", "../../data/yaml/etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ws := world.NewState()
	sess := &l1net.Session{ID: 1}
	player := &world.PlayerInfo{SessionID: sess.ID, Session: sess, CharID: 1001, Name: "acc", Level: 50, Inv: world.NewInventory()}
	scroll := player.Inv.AddItemWithID(7002, 49148, 1, "飾品強化卷軸", 3040, 0, true, 1)
	ws.AddPlayer(player)
	use := &captureItemUse{}
	deps := &Deps{World: ws, Items: items, ItemUse: use, Log: zap.NewNop()}

	HandleUseItem(sess, useItemReader(scroll.ObjectID), deps)

	if use.enchantScrollID != 49148 {
		t.Fatalf("飾品強化卷軸應進入 EnchantItem，got=%d", use.enchantScrollID)
	}
}

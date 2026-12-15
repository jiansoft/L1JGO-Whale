package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// NPC 製作的交易視窗：確認後預覽成品與材料，按下交易確認才真正製作。
func TestCraftThroughTradeWindow(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	var recipes []*data.CraftRecipe
	var npcID int32
	var crafter *world.NpcInfo
	for id := int32(1); id < 200000; id++ {
		if list := deps.ItemMaking.GetByNpcID(id); len(list) >= 2 && deps.Npcs.Get(id) != nil && deps.Npcs.Get(id).Impl != "L1Monster" {
			c := addNpc(t, deps, id, p.X, p.Y+1)
			handler.HandleNpcAction(sess, request(c.ID, "request craft itemblend"), deps)
			drain(sess)
			if p.PendingCraftNpcID == id {
				recipes, npcID, crafter = list, id, c
				break
			}
		}
	}
	if npcID == 0 {
		t.Skip("沒有走原生製作流程的 NPC")
	}
	recipe := deps.ItemMaking.GetByNpcAction(npcID, p.PendingCraftKey)
	for _, m := range recipe.Materials {
		give(t, deps, p, m.ItemID, m.Amount)
	}
	p.Level = int16(max(60, recipe.RequiredLevel))
	before := total(p, recipe.Items[0].ItemID)

	handler.HandleNpcAction(sess, request(crafter.ID, "confirm craft"), deps)
	handler.SendCraftTradeItems(sess, p, deps)
	if pk := drain(sess); !contains(pk, packet.S_OPCODE_TRADE, nil) || !contains(pk, packet.S_OPCODE_TRADEADDITEM, nil) {
		t.Fatal("應開啟交易視窗並列出成品與材料")
	}
	handler.HandleAcceptTrade(sess, request(), deps)
	drain(sess)
	if total(p, recipe.Items[0].ItemID) <= before || p.PendingCraftKey != "" {
		t.Fatalf("交易確認後應完成製作：%d → %d", before, total(p, recipe.Items[0].ItemID))
	}

	// 換了 NPC 或配方不存在時清掉暫存
	p.PendingCraftKey, p.PendingCraftNpcID = recipes[0].Action, npcID+1
	handler.HandleNpcAction(sess, request(crafter.ID, "confirm craft"), deps)
	if p.PendingCraftKey != "" {
		t.Fatal("NPC 不符應清除製作暫存")
	}
	p.PendingCraftKey, p.PendingCraftNpcID = "不存在的配方", npcID
	handler.HandleNpcAction(sess, request(crafter.ID, "confirm craft"), deps)
	if p.PendingCraftKey != "" {
		t.Fatal("配方不存在應清除製作暫存")
	}
	p.PendingCraftKey, p.PendingCraftNpcID = "不存在的配方", npcID
	handler.SendCraftTradeItems(sess, p, deps)
	handler.HandleAcceptTrade(sess, request(), deps)
	drain(sess)
}

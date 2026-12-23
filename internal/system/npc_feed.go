package system

import (
	"slices"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// npcFeeds 是餵給怪物材料後會在牠體內變成成品的配方，打倒牠才能取回（Java: L1NpcInstance.createNewItem）。
var npcFeeds = map[int32][]data.NpcScriptMake{
	45032: { // 布拉伯
		feedRecipe(20, 40508, 150, 40521, 3, 40045, 3),
		feedRecipe(19, 40494, 150, 40521, 3),
		feedRecipe(3, 40494, 50, 40521, 1),
		feedRecipe(100, 88, 4, 40508, 80, 40045, 3),
		feedRecipe(89, 88, 2, 40494, 80),
	},
	81069: {feedRecipe(40542, 40032, 1)}, // 變形怪（法師 45 級試煉）
	45166: {feedRecipe(40726, 40725, 1)}, // 南瓜怪
	45167: {feedRecipe(40726, 40725, 1)},
}

// feedRecipe 建立一份配方；materials 是道具編號與數量的組合。
func feedRecipe(product int32, materials ...int32) data.NpcScriptMake {
	m := data.NpcScriptMake{Items: []data.NpcScriptItem{{ItemID: product, Amount: 1}}}
	for pair := range slices.Chunk(materials, 2) {
		m.Materials = append(m.Materials, data.NpcScriptItem{ItemID: pair[0], Amount: pair[1]})
	}
	return m
}

// FeedNpc 把材料交給怪物。怪物不需要這項道具時回傳 false，道具留在玩家身上。
func (s *NpcScriptSystem) FeedNpc(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, item *world.InvItem, count int32) bool {
	if guardianTrades[npc.NpcID].from != item.ItemID && !npcRefines(npc.NpcID, item.ItemID) {
		return false
	}
	count = min(max(count, 1), item.Count)
	itemID := item.ItemID
	if player.Inv.RemoveItem(item.ObjectID, count) {
		handler.SendRemoveInventoryItem(sess, item.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, item)
	}
	player.Dirty = true
	handler.SendWeightUpdate(sess, player)
	eatItem(npc, itemID, count)
	return true
}

// npcRefines 回報這項道具是不是怪物配方的材料。
func npcRefines(npcID, itemID int32) bool {
	return slices.ContainsFunc(npcFeeds[npcID], func(m data.NpcScriptMake) bool {
		return slices.ContainsFunc(m.Materials, func(mat data.NpcScriptItem) bool { return mat.ItemID == itemID })
	})
}

// eatItem 讓怪物吃下道具，材料湊齊就在體內變成成品。
func eatItem(npc *world.NpcInfo, itemID, count int32) {
	if npc.Fed == nil {
		npc.Fed = make(map[int32]int32)
	}
	npc.Fed[itemID] += count
	for _, m := range npcFeeds[npc.NpcID] {
		product := m.Items[0].ItemID
		short := func(mat data.NpcScriptItem) bool { return npc.Fed[mat.ItemID] < mat.Amount }
		if npc.Fed[product] > 0 || slices.ContainsFunc(m.Materials, short) {
			continue
		}
		for _, mat := range m.Materials {
			npc.Fed[mat.ItemID] -= mat.Amount
		}
		npc.Fed[product] = 1
	}
}

// dropFed 把怪物肚子裡的道具交給打倒牠的玩家。
func (s *ItemUseSystem) dropFed(killer *world.PlayerInfo, npc *world.NpcInfo) {
	for itemID, count := range npc.Fed {
		if count > 0 {
			s.giveDropToPlayer(killer, data.DropItem{ItemID: itemID}, count)
			s.deps.ItemFlow.Record(killer, reasonDrop, npc.Name)
		}
	}
	npc.Fed = nil
}

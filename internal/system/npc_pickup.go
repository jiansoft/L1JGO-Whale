package system

import (
	"slices"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const (
	npcPickupRange = 15 // 只撿這麼多格以內的道具
	npcPickupSteps = 30 // 走這麼多步還拿不到就放棄
	npcPickupRest  = 5  // 撿起來後休息 1 秒
)

// groundItemTTL 是道具在地上留幾個 tick（設定檔 ground_item_expiry），0 = 不會消失。
func groundItemTTL(deps *handler.Deps) int {
	if deps.Config == nil {
		return 0
	}
	return max(0, deps.Config.World.GroundItemExpiry)
}

// tickNpcPickup 讓會撿東西的怪物在沒有目標時走過去撿地上的道具，回報這個 tick 是否已經有動作
// （Java: L1NpcInstance.searchTargetItem、onTargetItem）。
func (s *NpcAISystem) tickNpcPickup(npc *world.NpcInfo) bool {
	if !npc.Behavior.PicksUpItems && npc.PickupID == 0 || npc.MoveSpeed <= 0 {
		return false
	}
	if npc.MoveTimer > 0 {
		return npc.PickupID != 0
	}
	item := s.npcPickupTarget(npc)
	if item == nil {
		return false
	}
	if npc.X == item.X && npc.Y == item.Y {
		s.npcTakeItem(npc, item)
		npc.PickupID, npc.MoveTimer = 0, npcPickupRest
		return true
	}
	oldX, oldY := npc.X, npc.Y
	npcMoveToward(s.world, npc, item.X, item.Y, s.deps.MapData)
	npc.MoveTimer = calcNpcMoveTicks(npc)
	npc.PickupSteps--
	if npc.PickupSteps <= 0 || npc.X == oldX && npc.Y == oldY {
		npc.PickupID = 0
	}
	return true
}

// npcPickupTarget 回傳正要去撿的道具；它已經不在就從附近隨機挑一件。
// 血盟小屋裡的道具與元素石不會自動消失，也不給怪物撿。
func (s *NpcAISystem) npcPickupTarget(npc *world.NpcInfo) *world.GroundItem {
	reachable := func(g *world.GroundItem) bool {
		return g != nil && !g.NoExpire && g.MapID == npc.MapID && g.ShowID == npc.ShowID &&
			chebyshev32(npc.X, npc.Y, g.X, g.Y) <= npcPickupRange
	}
	if g := s.world.GetGroundItem(npc.PickupID); reachable(g) {
		return g
	}
	npc.PickupID = 0
	if !npc.Behavior.PicksUpItems {
		return nil
	}
	items := slices.DeleteFunc(s.world.GetNearbyGroundItemsInShow(npc.X, npc.Y, npc.MapID, npc.ShowID), func(g *world.GroundItem) bool {
		return !reachable(g) || s.deps.MapData != nil && !s.deps.MapData.HasLineOfSight(npc.MapID, npc.X, npc.Y, g.X, g.Y)
	})
	if len(items) == 0 {
		return nil
	}
	item := items[world.RandInt(len(items))]
	npc.PickupID, npc.PickupSteps = item.ID, npcPickupSteps
	return item
}

// npcSwoopForFood 讓受傷後飛在天上的怪物看到地上的藥水或食物時飛下來撿，回報有沒有飛下來
// （Java: L1NpcInstance.searchItemFromAir）。
func npcSwoopForFood(deps *handler.Deps, npc *world.NpcInfo) bool {
	if npc.HiddenStatus != world.NpcHiddenFly || npc.HP >= npc.MaxHP {
		return false
	}
	items := slices.DeleteFunc(deps.World.GetNearbyGroundItemsInShow(npc.X, npc.Y, npc.MapID, npc.ShowID), func(g *world.GroundItem) bool {
		return g.NoExpire || chebyshev32(npc.X, npc.Y, g.X, g.Y) > npcPickupRange
	})
	if len(items) == 0 {
		return false
	}
	item := items[world.RandInt(len(items))]
	if info := deps.Items.Get(item.ItemID); info == nil || info.ItemType != "potion" && info.ItemType != "food" {
		return false
	}
	npc.PickupID, npc.PickupSteps = item.ID, npcPickupSteps
	clearNpcHidden(npc)
	for _, viewer := range npcHiddenViewers(deps.World, npc) {
		handler.SendActionGfx(viewer.Session, npc.ID, motionFlyDown)
		handler.SendNpcPack(viewer.Session, npc)
	}
	return true
}

func (s *NpcAISystem) npcTakeItem(npc *world.NpcInfo, item *world.GroundItem) {
	s.world.RemoveGroundItem(item.ID)
	handler.BroadcastToPlayers(s.npcNearbyPlayersLikeJava(npc), handler.BuildRemoveObject(item.ID))
	if npcRefines(npc.NpcID, item.ItemID) {
		eatItem(npc, item.ItemID, item.Count)
	} else {
		npc.Held = append(npc.Held, world.HeldItem{Item: item, Digest: npc.Behavior.DigestTicks})
	}
	s.logHeldItem("怪物撿走地上的道具", npc, item)
}

// tickNpcDigest 推進消化時間；消化掉的道具就沒了。
func (s *NpcAISystem) tickNpcDigest(npc *world.NpcInfo) {
	if len(npc.Held) == 0 {
		return
	}
	for _, item := range npc.TickDigest() {
		s.logHeldItem("怪物把撿走的道具消化掉了", npc, item)
	}
}

func (s *NpcAISystem) logHeldItem(msg string, npc *world.NpcInfo, item *world.GroundItem) {
	if s.deps.Log == nil {
		return
	}
	s.deps.Log.Info(msg, zap.String("怪物", npc.Name), zap.Int16("地圖", npc.MapID), zap.String("道具", item.Name),
		zap.Int32("數量", item.Count), zap.Int32("丟棄者", item.OwnerID))
}

// dropHeldItems 把怪物撿走的道具原封不動放回牠腳下。
func dropHeldItems(deps *handler.Deps, npc *world.NpcInfo) {
	if len(npc.Held) == 0 {
		return
	}
	viewers := deps.World.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	for _, held := range npc.Held {
		item := held.Item
		item.X, item.Y, item.MapID, item.ShowID, item.TTL = npc.X, npc.Y, npc.MapID, npc.ShowID, groundItemTTL(deps)
		deps.World.AddGroundItem(item)
		for _, viewer := range viewers {
			handler.SendDropItem(viewer.Session, item)
		}
	}
	npc.Held = nil
}

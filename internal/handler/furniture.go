package handler

import (
	"context"
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// --- 家具系統 ---
// Java: com.lineage.data.item_etcitem.furniture.*
// 使用家具道具 → 在血盟小屋內生成/移除對應的 NPC 模型。

// furnitureMap 道具 ID → NPC 模板 ID 對照表。
// Java: 每個 furniture 類別硬編碼 npcId。
var furnitureMap = map[int32]int32{
	41383: 80109, // 巨大兵蟻標本
	41384: 80110, // 熊標本
	41385: 80113, // 蛇女標本
	41386: 80114, // 黑虎標本
	41387: 80115, // 鹿標本
	41388: 80124, // 哈維標本
	41389: 80118, // 青銅騎士
	41390: 80119, // 青銅馬
	41391: 80120, // 燭台
	41392: 80121, // 茶几
	41393: 80126, // 火爐
	41394: 80125, // 火把
	41395: 80111, // 君主用講台
	41396: 80112, // 旗幟
	41397: 80117, // 茶几椅子
	41398: 80116, // 茶几椅子（朝另一邊）
	41399: 80122, // 屏風
	41400: 80123, // 屏風（朝另一邊）
	49065: 80153, // 噴水池
	49066: 80155, // 花園柱子B
	49067: 80154, // 花園柱子A
	49068: 80157, // 屏風D
	49069: 80156, // 屏風C
	49070: 80158, // 花瓶架
	49071: 80159, // 派對蛋糕
	49072: 80160, // 惡魔的銅像
	49073: 80161, // 飛龍的銅像
	49074: 80162, // 黑豹的銅像
	49075: 80163, // 艾莉絲的銅像
	49076: 80164, // 巨大牛人的銅像
}

// IsFurnitureItem 檢查道具是否為家具。
func IsFurnitureItem(itemID int32) bool {
	_, ok := furnitureMap[itemID]
	return ok
}

// furnitureWandID 是移除家俱魔杖。
const furnitureWandID int32 = 41401

// useFurnitureWand 用魔杖收走指定的家具（Java: FurnitureItem.useFurnitureRemovalWand）。
// 只能在自己血盟的小屋裡收，避免拆掉別人的家具。
func useFurnitureWand(player *world.PlayerInfo, wand *world.InvItem, targetID int32, deps *Deps) {
	BroadcastToPlayers(deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID), BuildActionGfx(player.CharID, 17))
	itemObjID := deps.World.FurnitureItem(targetID)
	npc := deps.World.GetNpc(targetID)
	if wand.ChargeCount <= 0 || itemObjID == 0 || npc == nil || !ownsHouseAt(player, npc.X, npc.Y, npc.MapID, deps) {
		SendServerMessage(player.Session, 79)
		return
	}
	removeFurnitureNpc(targetID, itemObjID, deps)
	wand.ChargeCount--
	player.Dirty = true
	sendItemNameUpdate(player.Session, wand, deps.Items.Get(wand.ItemID)) // 名稱後面的剩餘次數
}

// ownsHouseAt 檢查座標是否在玩家血盟的小屋裡。
func ownsHouseAt(player *world.PlayerInfo, x, y int32, mapID int16, deps *Deps) bool {
	clan := deps.World.Clans.GetClan(player.ClanID)
	if clan == nil || deps.Houses == nil {
		return false
	}
	house := deps.Houses.FindHouseAt(x, y, mapID)
	return house != nil && house.HouseID == clan.HasHouse
}

// HandleFurnitureUse 處理家具道具使用（放置/移除切換）。
// Java: furniture.*.execute()
func HandleFurnitureUse(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, deps *Deps) {
	npcTemplateID, ok := furnitureMap[invItem.ItemID]
	if !ok {
		return
	}

	// 必須在血盟小屋範圍內
	if deps.Houses == nil || deps.Houses.FindHouseAt(player.X, player.Y, player.MapID) == nil {
		SendServerMessage(sess, 563) // "你無法在這個地方使用。"
		return
	}

	// 檢查是否已放置（切換移除）
	existingNpcID := deps.World.GetFurnitureNpc(invItem.ObjectID)
	if existingNpcID != 0 {
		// 移除家具
		removeFurnitureNpc(existingNpcID, invItem.ObjectID, deps)
		return
	}

	// Java: heading 必須為 0 或 2
	if player.Heading != 0 && player.Heading != 2 {
		SendServerMessage(sess, 79) // "沒有任何事發生"
		return
	}

	// 生成家具 NPC
	spawnFurnitureNpc(player, invItem.ObjectID, npcTemplateID, deps)
}

// spawnFurnitureNpc 在玩家面前擺出家具並存檔。
func spawnFurnitureNpc(player *world.PlayerInfo, itemObjID, npcTemplateID int32, deps *Deps) {
	f := persist.Furniture{ItemObjID: itemObjID, NpcID: npcTemplateID, X: player.X, Y: player.Y, MapID: player.MapID}
	if player.Heading == 0 {
		f.Y--
	} else if player.Heading == 2 {
		f.X++
	}
	npc := addFurniture(f, player.ShowID, deps)
	if npc == nil {
		return
	}
	storeFurniture(deps, itemObjID, func(ctx context.Context) error { return deps.Furniture.Save(ctx, f) })

	nearby := deps.World.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	for _, viewer := range nearby {
		SendNpcPack(viewer.Session, npc)
	}

	deps.Log.Debug("家具已放置",
		zap.String("player", player.Name),
		zap.Int32("npcID", npcTemplateID),
		zap.Int32("itemObjID", itemObjID),
	)
}

// RestoreFurniture 在啟動時把家具擺回原位，回傳擺了幾件（Java: FurnitureSpawnTable）。
func RestoreFurniture(ctx context.Context, deps *Deps) (int, error) {
	list, err := deps.Furniture.LoadAll(ctx)
	if err != nil {
		return 0, err
	}
	placed := 0
	for _, f := range list {
		if addFurniture(f, 0, deps) != nil {
			placed++
		}
	}
	return placed, nil
}

// storeFurniture 更新家具的存檔；失敗只記錄，影響是重啟後位置不對，要重新擺。
func storeFurniture(deps *Deps, itemObjID int32, write func(ctx context.Context) error) {
	if deps.Furniture == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := write(ctx); err != nil {
		deps.Log.Error("家具存檔失敗", zap.Int32("itemObjID", itemObjID), zap.Error(err))
	}
}

// addFurniture 把家具放進世界，模板不存在時回傳 nil。
func addFurniture(f persist.Furniture, showID int32, deps *Deps) *world.NpcInfo {
	tmpl := deps.Npcs.Get(f.NpcID)
	if tmpl == nil {
		deps.Log.Warn("家具 NPC 模板不存在", zap.Int32("npcID", f.NpcID))
		return nil
	}
	npc := &world.NpcInfo{
		ID:                 world.NextNpcID(),
		NpcID:              tmpl.NpcID,
		Impl:               "L1FurnitureInstance",
		GfxID:              tmpl.GfxID,
		Name:               tmpl.Name,
		NameID:             tmpl.NameID,
		Level:              tmpl.Level,
		X:                  f.X,
		Y:                  f.Y,
		MapID:              f.MapID,
		Heading:            0,
		HP:                 tmpl.HP,
		MaxHP:              tmpl.HP,
		MP:                 tmpl.MP,
		MaxMP:              tmpl.MP,
		ShowID:             showID,
		FurnitureItemObjID: f.ItemObjID,
		RespawnDelay:       0, // 不重生
	}
	deps.World.AddNpc(npc)
	deps.World.AddFurnitureNpc(f.ItemObjID, npc.ID)
	return npc
}

// removeFurnitureNpc 移除家具 NPC 與存檔。
func removeFurnitureNpc(npcObjID, itemObjID int32, deps *Deps) {
	storeFurniture(deps, itemObjID, func(ctx context.Context) error { return deps.Furniture.Delete(ctx, itemObjID) })
	npc := deps.World.GetNpc(npcObjID)
	if npc == nil {
		deps.World.RemoveFurnitureNpc(itemObjID)
		return
	}

	nearby := deps.World.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	removeData := BuildRemoveObject(npc.ID)
	BroadcastToPlayers(nearby, removeData)

	// 從世界移除
	deps.World.RemoveNpc(npc.ID)
	deps.World.RemoveFurnitureNpc(itemObjID)

	deps.Log.Debug("家具已移除",
		zap.Int32("npcObjID", npcObjID),
		zap.Int32("itemObjID", itemObjID),
	)
}

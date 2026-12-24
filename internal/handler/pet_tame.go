package handler

import (
	"math"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"go.uber.org/zap"
)

// HandleGiveItem processes C_GIVE (opcode 45).
// Java: C_GiveItem — 給予 NPC / 寵物 / 召喚獸物品。
// 路由：馴服、寵物裝備、寵物進化、藥水自動使用、一般物品消化。
func HandleGiveItem(sess *net.Session, r *packet.Reader, deps *Deps) {
	targetID := r.ReadD()
	_ = r.ReadH() // x（封包座標，伺服器使用實體座標）
	_ = r.ReadH() // y
	itemObjID := r.ReadD()
	count := r.ReadD()
	if count <= 0 {
		count = 1
	}

	player := deps.World.GetBySession(sess.ID)
	if player == nil || player.Dead {
		return
	}

	invItem := player.Inv.FindByObjectID(itemObjID)
	if invItem == nil || invItem.Count <= 0 {
		return
	}

	// 已裝備的物品不可給予（Java: S_ServerMessage 141）
	if invItem.Equipped {
		sendServerMessage(sess, 141) // 裝備使用中的東西不可以給予他人
		return
	}

	// bless >= 128 不可給予（Java: item.getBless() >= 128）
	if invItem.Bless >= 128 {
		sendServerMessage(sess, 210) // 不可轉移
		return
	}

	// 不可交易的物品不可給予（Java: item.getItem().isTradable()）
	if deps.Items != nil {
		itemInfo := deps.Items.Get(invItem.ItemID)
		if itemInfo != nil && !itemInfo.Tradeable {
			sendServerMessage(sess, 210) // 不可轉移
			return
		}
	}

	// 寵物項圈保護 — 不可給出正在使用的寵物項圈（Java: pet collar check）
	if IsPetCollar(invItem.ItemID) {
		for _, pet := range deps.World.GetPetsByOwner(player.CharID) {
			if pet.ItemObjID == invItem.ObjectID {
				sendServerMessage(sess, 210) // 不可轉移
				return
			}
		}
	}

	// 還擺在盟屋的家具要先收回來，否則會被寵物吃掉
	if deps.World.GetFurnitureNpc(invItem.ObjectID) != 0 {
		sendServerMessage(sess, 66) // 已經使用中。
		return
	}

	// 目標是自己的寵物 → 委派給 PetLife
	if pet := deps.World.GetPet(targetID); pet != nil {
		// 距離檢查（3 格內）— Java 統一在 tradeItem 前檢查
		dx := int32(math.Abs(float64(player.X - pet.X)))
		dy := int32(math.Abs(float64(player.Y - pet.Y)))
		if dx >= 3 || dy >= 3 {
			sendServerMessage(sess, 142) // 太遠了
			return
		}
		if pet.OwnerCharID == player.CharID && deps.PetLife != nil {
			deps.PetLife.GiveToPet(sess, player, pet, invItem)
		}
		return
	}

	// 目標是野生 NPC → 馴服嘗試
	npc := deps.World.GetNpc(targetID)
	if npc == nil || npc.Dead {
		return
	}

	// 距離檢查（3 格內）
	dx := int32(math.Abs(float64(player.X - npc.X)))
	dy := int32(math.Abs(float64(player.Y - npc.Y)))
	if dx >= 3 || dy >= 3 {
		sendServerMessage(sess, 142) // 太遠了
		return
	}

	if deps.NpcScript != nil && deps.NpcScript.FeedNpc(sess, player, npc, invItem, count) {
		return
	}

	// 檢查 NPC + 物品組合是否為馴服嘗試
	petType := deps.PetTypes.Get(npc.NpcID)
	if petType == nil || !petType.CanTame() || invItem.ItemID != petType.TamingItemID || deps.PetLife == nil {
		deps.Log.Debug("給予的道具不能馴服這個 NPC", zap.Int32("npc", npc.NpcID), zap.Int32("道具", invItem.ItemID))
		return
	}
	// 消耗馴服物品
	deps.NpcSvc.ConsumeItem(sess, player, itemObjID, 1)
	deps.PetLife.TameNpc(sess, player, npc)
}

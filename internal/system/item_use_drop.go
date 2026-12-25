package system

import (
	"fmt"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// ---------- 掉落系統 ----------

// lootingRange 自動分配拾取範圍（Java: LOOTING_RANGE = 15 格）。
const lootingRange = 15

// questLyra 是萊拉的圖騰收購委託（Java: L1Quest.QUEST_LYRA）。
const questLyra int32 = 10

// GiveDrops 為擊殺的 NPC 擲骰掉落物品。
// 若擊殺者所在隊伍為自動分配模式（PartyTypeAutoShare），
// 數量夠每人一份的道具平均分，不夠分的按仇恨比例抽一個人（Java: DropTable.dropShare）。
func (s *ItemUseSystem) GiveDrops(killer *world.PlayerInfo, npc *world.NpcInfo) {
	s.dropFed(killer, npc)
	if s.deps.Drops == nil || npc.NoDrop || keepsTreasure(npc) {
		return
	}
	dropList := s.deps.Drops.Get(npc.NpcID)
	if dropList == nil {
		return
	}

	// 收集自動分配候選人
	candidates := s.collectAutoShareCandidates(killer, npc)
	hate := hateWithCompanions(npc, s.deps.World)

	dropRate := s.deps.Config.Rates.DropRate
	goldRate := s.deps.Config.Rates.GoldRate
	// 地圖掉落倍率（Java MapsTable.getDropRate，舊版訓練村為 0）
	mapRate := 1.0
	if s.deps.MapData != nil {
		if info := s.deps.MapData.GetInfo(npc.MapID); info != nil {
			mapRate = info.DropRate
		}
	}

	give := func(receiver *world.PlayerInfo, drop data.DropItem, qty int32) {
		if receiver.Inv.IsFull() {
			receiver = killer
		}
		if receiver.Inv.IsFull() {
			return
		}
		s.giveDropToPlayer(receiver, drop, qty)
		s.deps.ItemFlow.Record(receiver, reasonDrop, npc.Name)
	}

	for _, drop := range dropList {
		chance := drop.Chance
		if drop.ItemID == world.AdenaItemID {
			if goldRate > 0 {
				chance = int(float64(chance) * goldRate)
			}
		} else {
			if dropRate > 0 {
				chance = int(float64(chance) * dropRate)
			}
		}
		chance = int(float64(chance) * mapRate)
		if chance > 1000000 {
			chance = 1000000
		}

		roll := world.RandInt(1000000)
		if roll >= chance {
			continue
		}

		qty := int32(drop.Min)
		if drop.Max > drop.Min {
			qty = int32(drop.Min + world.RandInt(drop.Max-drop.Min+1))
		}
		if qty <= 0 {
			qty = 1
		}

		if drop.ItemID == world.AdenaItemID && goldRate > 0 {
			qty = int32(float64(qty) * goldRate)
			if qty <= 0 {
				qty = 1
			}
		}

		// 選擇接收者：自動分配 → 加權隨機；否則 → killer
		receiver := killer
		if len(candidates) > 1 {
			receiver = weightedRandomByHate(candidates, hate)
		}

		// 圖騰只給接了萊拉的委託、而且獨自打倒怪物的玩家（Java: DropTable.dropShare）
		if drop.ItemID >= 40131 && drop.ItemID <= 40135 && (len(hate) > 1 || receiver.QuestStep(questLyra) != 1) {
			continue
		}

		// 除不盡的部分給抽到的人
		if n := int32(len(candidates)); n > 1 && qty >= n {
			for _, member := range candidates {
				share := qty / n
				if member == receiver {
					share += qty % n
				}
				give(member, drop, share)
			}
			continue
		}
		give(receiver, drop, qty)
	}
}

// collectAutoShareCandidates 收集自動分配候選人（同隊伍、同地圖、拾取範圍內、活人）。
func (s *ItemUseSystem) collectAutoShareCandidates(killer *world.PlayerInfo, npc *world.NpcInfo) []*world.PlayerInfo {
	if killer.PartyID == 0 {
		return nil
	}
	party := s.deps.World.Parties.GetParty(killer.CharID)
	if party == nil || party.PartyType != world.PartyTypeAutoShare {
		return nil
	}

	candidates := make([]*world.PlayerInfo, 0, len(party.Members))
	for _, memberID := range party.Members {
		member := s.deps.World.GetByCharID(memberID)
		if member == nil || member.Dead || member.MapID != npc.MapID {
			continue
		}
		// 檢查與 NPC 的距離（Java: DropShare 用 LOOTING_RANGE）
		dx := member.X - npc.X
		if dx < 0 {
			dx = -dx
		}
		dy := member.Y - npc.Y
		if dy < 0 {
			dy = -dy
		}
		dist := dx
		if dy > dist {
			dist = dy
		}
		if dist <= lootingRange {
			candidates = append(candidates, member)
		}
	}
	return candidates
}

// weightedRandomByHate 按仇恨值加權隨機選擇一個玩家。
// Java: DropShare — 仇恨越高的成員獲得掉落物的機率越大。
func weightedRandomByHate(candidates []*world.PlayerInfo, hateList map[uint64]int32) *world.PlayerInfo {
	if len(candidates) == 0 {
		return nil
	}
	if len(candidates) == 1 {
		return candidates[0]
	}

	// 計算各候選人的仇恨權重
	weights := make([]int32, len(candidates))
	totalWeight := int32(0)
	for i, c := range candidates {
		hate := hateList[c.SessionID]
		if hate <= 0 {
			hate = 1 // 最低權重 1，確保在範圍內的隊員都有機會
		}
		weights[i] = hate
		totalWeight += hate
	}

	if totalWeight <= 0 {
		// fallback：均等分配
		return candidates[world.RandInt(len(candidates))]
	}

	// 加權隨機選擇
	roll := int32(world.RandInt(int(totalWeight)))
	cumulative := int32(0)
	for i, w := range weights {
		cumulative += w
		if roll < cumulative {
			return candidates[i]
		}
	}
	return candidates[len(candidates)-1]
}

// giveDropToPlayer 將掉落物品加入指定玩家背包並發送封包通知。
func (s *ItemUseSystem) giveDropToPlayer(receiver *world.PlayerInfo, drop data.DropItem, qty int32) {
	itemInfo := s.deps.Items.Get(drop.ItemID)
	if itemInfo == nil {
		return
	}

	sendDropNotice := func() {
		if drop.ItemID == world.AdenaItemID {
			handler.SendShowDrop(receiver.Session, handler.ShowDropAdena, qty)
			msg := fmt.Sprintf("獲得 %d 金幣", qty)
			handler.SendGlobalChat(receiver.Session, 9, msg)
			return
		}

		name := itemInfo.Name
		if drop.EnchantLevel > 0 {
			name = fmt.Sprintf("+%d %s", drop.EnchantLevel, name)
		}
		if qty > 1 {
			msg := fmt.Sprintf("獲得 %s (%d)", name, qty)
			handler.SendItemBoard(receiver.Session, uint16(itemInfo.InvGfx), msg)
			handler.SendGlobalChat(receiver.Session, 9, msg)
			return
		}
		msg := fmt.Sprintf("獲得 %s", name)
		handler.SendItemBoard(receiver.Session, uint16(itemInfo.InvGfx), msg)
		handler.SendGlobalChat(receiver.Session, 9, msg)
	}

	if s.deps.ItemCreate != nil {
		opts := ItemCreateOptions{}
		needsOptions := false
		if drop.EnchantLevel != 0 {
			opts.EnchantLvl = int8(drop.EnchantLevel)
			needsOptions = true
		}
		if itemInfo.Category == data.CategoryWeapon || itemInfo.Category == data.CategoryArmor {
			needsOptions = true
			opts.BeforeSend = func(item *world.InvItem) {
				item.Identified = false
			}
		}
		if needsOptions {
			if creator, ok := s.deps.ItemCreate.(interface {
				GiveItemWithOptions(sess *net.Session, player *world.PlayerInfo, itemID, count int32, opts ItemCreateOptions) (*world.InvItem, bool)
			}); ok {
				if _, ok := creator.GiveItemWithOptions(receiver.Session, receiver, drop.ItemID, qty, opts); !ok {
					return
				}
				sendDropNotice()
				return
			}
		} else {
			if _, ok := s.deps.ItemCreate.GiveItem(receiver.Session, receiver, drop.ItemID, qty); !ok {
				return
			}
			sendDropNotice()
			return
		}
	}

	stackable := itemInfo.Stackable || drop.ItemID == world.AdenaItemID
	existing := receiver.Inv.FindByItemID(drop.ItemID)
	wasExisting := existing != nil && stackable

	item := receiver.Inv.AddItem(
		drop.ItemID,
		qty,
		itemInfo.Name,
		itemInfo.InvGfx,
		itemInfo.Weight,
		stackable,
		byte(itemInfo.Bless),
	)
	item.EnchantLvl = int8(drop.EnchantLevel)
	item.UseType = itemInfo.UseTypeID
	// 怪物掉落的裝備預設未鑑定（暗名、無屬性）
	if itemInfo.Category == data.CategoryWeapon || itemInfo.Category == data.CategoryArmor {
		item.Identified = false
	}

	if wasExisting {
		handler.SendItemCountUpdate(receiver.Session, item)
	} else {
		handler.SendAddItem(receiver.Session, item)
	}
	handler.SendWeightUpdate(receiver.Session, receiver)

	// 通知玩家掉落
	sendDropNotice()
}

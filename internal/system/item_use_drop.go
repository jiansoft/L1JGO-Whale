package system

import (
	"fmt"
	"slices"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// ---------- 掉落系統 ----------

// lootingRange 是分得到掉落物的距離（Java: LOOTING_RANGE）。
const lootingRange = 15

const msgPartyLoot = 813 // %0 給 %2 %1，隊友得到掉落物

// questLyra 是萊拉的圖騰收購委託（Java: L1Quest.QUEST_LYRA）。
const questLyra int32 = 10

// dropTaker 是有機會分到掉落物的玩家，仇恨越高越容易抽到。
type dropTaker struct {
	player *world.PlayerInfo
	hate   int
}

// GiveDrops 為擊殺的 NPC 擲骰掉落物品，每一樣各抽一個打過牠的人（Java: DropTable.dropShare）。
func (s *ItemUseSystem) GiveDrops(killer *world.PlayerInfo, npc *world.NpcInfo) {
	takers := s.dropTakers(killer, npc)
	s.dropFed(npc, takers)
	if s.deps.Drops == nil || npc.NoDrop || keepsTreasure(npc) {
		return
	}
	dropList := s.deps.Drops.Get(npc.NpcID)
	if dropList == nil {
		return
	}

	dropRate := s.deps.Config.Rates.DropRate
	goldRate := s.deps.Config.Rates.GoldRate
	// 地圖掉落倍率（Java MapsTable.getDropRate，舊版訓練村為 0）
	mapRate := 1.0
	if s.deps.MapData != nil {
		if info := s.deps.MapData.GetInfo(npc.MapID); info != nil {
			mapRate = info.DropRate
		}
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

		s.shareDrop(npc, takers, drop, qty)
	}
}

// dropTakers 列出打過這隻怪物、還在同一張地圖附近的人。寵物與召喚獸的仇恨算主人的；
// 沒有留下任何仇恨時只有擊殺者。
func (s *ItemUseSystem) dropTakers(killer *world.PlayerInfo, npc *world.NpcInfo) []dropTaker {
	hate := hateWithCompanions(npc, s.deps.World)
	if len(hate) == 0 {
		return []dropTaker{{killer, 1}}
	}
	takers := make([]dropTaker, 0, len(hate))
	for sessionID, points := range hate {
		p := s.deps.World.GetBySession(sessionID)
		if points > 0 && p != nil && p.MapID == npc.MapID && p.ShowID == npc.ShowID &&
			chebyshev32(p.X, p.Y, npc.X, npc.Y) <= lootingRange {
			takers = append(takers, dropTaker{p, int(points)})
		}
	}
	return takers
}

// drawByHate 依仇恨的比例抽一個人；沒有人可抽時回傳 nil。
func drawByHate(takers []dropTaker) *world.PlayerInfo {
	total := 0
	for _, t := range takers {
		total += t.hate
	}
	if total == 0 {
		return nil
	}
	roll := world.RandInt(total)
	for _, t := range takers {
		if roll -= t.hate; roll < 0 {
			return t.player
		}
	}
	return nil
}

// shareDrop 決定一樣掉落物歸誰。抽到的人在自動分配的隊伍、數量又夠每人一份時平均分；
// 附近沒有人可以拿就掉在怪物旁邊。
func (s *ItemUseSystem) shareDrop(npc *world.NpcInfo, takers []dropTaker, drop data.DropItem, qty int32) {
	info := s.deps.Items.Get(drop.ItemID)
	if info == nil {
		return
	}
	lucky := drawByHate(takers)
	// 圖騰只給接了萊拉的委託、而且獨自打倒怪物的玩家
	if drop.ItemID >= 40131 && drop.ItemID <= 40135 && (len(takers) != 1 || lucky.QuestStep(questLyra) != 1) {
		return
	}
	if lucky == nil {
		x, y := besideNpc(npc, s.deps.MapData)
		dropNewItem(s.deps, world.GroundItem{X: x, Y: y, MapID: npc.MapID, ShowID: npc.ShowID}, info, qty, int8(drop.EnchantLevel))
		return
	}
	members := s.autoShareMembers(lucky)
	n := int32(len(members))
	if n < 2 || qty < n {
		s.handOver(npc, lucky, drop, qty, info)
		return
	}
	leftover := members[0] // 除不盡的部分給抽到的人
	if slices.Contains(members, lucky) {
		leftover = lucky
	}
	for _, member := range members {
		share := qty / n
		if member == leftover {
			share += qty % n
		}
		s.handOver(npc, member, drop, share, info)
	}
}

// autoShareMembers 是自動分配的隊伍裡，和 p 同一張地圖而且活著的隊員；不是這種隊伍時回傳 nil。
func (s *ItemUseSystem) autoShareMembers(p *world.PlayerInfo) []*world.PlayerInfo {
	party := s.deps.World.Parties.GetParty(p.CharID)
	if party == nil || party.PartyType != world.PartyTypeAutoShare {
		return nil
	}
	members := make([]*world.PlayerInfo, 0, len(party.Members))
	for _, charID := range party.Members {
		if m := s.deps.World.GetByCharID(charID); m != nil && !m.Dead && m.MapID == p.MapID && m.ShowID == p.ShowID {
			members = append(members, m)
		}
	}
	return members
}

// handOver 把掉落物交給玩家並告訴隊友；背包放不下就掉在腳邊。
func (s *ItemUseSystem) handOver(npc *world.NpcInfo, receiver *world.PlayerInfo, drop data.DropItem, qty int32, info *data.ItemInfo) {
	fits := receiver.Inv.StackFits(drop.ItemID, int64(qty))
	if !fits {
		sendStackLimit(receiver.Session)
	}
	if !fits || !s.giveDropToPlayer(receiver, drop, qty) {
		dropAtFeet(s.deps, receiver, info, qty, int8(drop.EnchantLevel))
		return
	}
	s.deps.ItemFlow.Record(receiver, reasonDrop, npc.Name)

	party := s.deps.World.Parties.GetParty(receiver.CharID)
	if party == nil {
		return
	}
	for _, charID := range party.Members {
		if mate := s.deps.World.GetByCharID(charID); mate != nil && mate != receiver {
			handler.SendServerMessageArgs(mate.Session, msgPartyLoot, npc.Name, dropLabel(info, drop, qty), receiver.Name)
		}
	}
}

// dropLabel 是掉落物顯示的名稱，帶著強化值與數量。
func dropLabel(info *data.ItemInfo, drop data.DropItem, qty int32) string {
	name := info.Name
	if drop.EnchantLevel > 0 {
		name = fmt.Sprintf("+%d %s", drop.EnchantLevel, name)
	}
	if qty > 1 {
		name = fmt.Sprintf("%s (%d)", name, qty)
	}
	return name
}

// besideNpc 隨機挑怪物旁邊一格走得到的地方，四周都不通就是牠腳下。
func besideNpc(npc *world.NpcInfo, maps *data.MapDataTable) (x, y int32) {
	first := world.RandInt(8)
	for i := range 8 {
		heading := (first + i) % 8
		if maps != nil && maps.IsPassable(npc.MapID, npc.X, npc.Y, heading) {
			return npc.X + npcHeadingDX[heading], npc.Y + npcHeadingDY[heading]
		}
	}
	return npc.X, npc.Y
}

// dropAtFeet 把拿不下的新道具放在玩家腳邊。
func dropAtFeet(deps *handler.Deps, p *world.PlayerInfo, info *data.ItemInfo, count int32, enchant int8) {
	dropNewItem(deps, world.GroundItem{X: p.X, Y: p.Y, MapID: p.MapID, ShowID: p.ShowID, OwnerID: p.CharID}, info, count, enchant)
}

// dropNewItem 在 spot 指定的位置放一樣新產生的道具；不能疊的一個一個放。裝備沒有鑑定過。
func dropNewItem(deps *handler.Deps, spot world.GroundItem, info *data.ItemInfo, count int32, enchant int8) {
	piles, each := count, int32(1)
	stackable := info.Stackable || info.ItemID == world.AdenaItemID
	if stackable {
		piles, each = 1, count
	}
	for range piles {
		item := world.NewInventory().AddItem(info.ItemID, each, info.Name, info.InvGfx, info.Weight, stackable, byte(info.Bless))
		applyItemTemplate(item, info)
		item.EnchantLvl = enchant
		item.Identified = !isEquipment(info)

		ground := spot
		ground.ID, ground.ItemID, ground.Count, ground.EnchantLvl, ground.Item = world.NextGroundItemID(), info.ItemID, each, enchant, item
		ground.Name, ground.GrdGfx, ground.TTL = dropLabel(info, data.DropItem{}, each), info.GrdGfx, groundItemTTL(deps)
		deps.World.AddGroundItem(&ground)
		for _, viewer := range deps.World.GetNearbyPlayersInShow(ground.X, ground.Y, ground.MapID, 0, ground.ShowID) {
			handler.SendDropItem(viewer.Session, &ground)
		}
	}
}

// isEquipment 回報是不是武器或防具，怪物掉落的這兩種都還沒鑑定。
func isEquipment(info *data.ItemInfo) bool {
	return info.Category == data.CategoryWeapon || info.Category == data.CategoryArmor
}

// giveDropToPlayer 將掉落物品加入指定玩家背包並發送封包通知，回報有沒有收下。
func (s *ItemUseSystem) giveDropToPlayer(receiver *world.PlayerInfo, drop data.DropItem, qty int32) bool {
	itemInfo := s.deps.Items.Get(drop.ItemID)
	if itemInfo == nil {
		return false
	}

	sendDropNotice := func() {
		if drop.ItemID == world.AdenaItemID {
			handler.SendShowDrop(receiver.Session, handler.ShowDropAdena, qty)
			msg := fmt.Sprintf("獲得 %d 金幣", qty)
			handler.SendGlobalChat(receiver.Session, 9, msg)
			return
		}

		msg := "獲得 " + dropLabel(itemInfo, drop, qty)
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
		if isEquipment(itemInfo) {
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
					return false
				}
				sendDropNotice()
				return true
			}
		} else {
			if _, ok := s.deps.ItemCreate.GiveItem(receiver.Session, receiver, drop.ItemID, qty); !ok {
				return false
			}
			sendDropNotice()
			return true
		}
	}

	stackable := itemInfo.Stackable || drop.ItemID == world.AdenaItemID
	if !receiver.Inv.HasRoom(drop.ItemID, stackable) {
		return false
	}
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
	applyItemTemplate(item, itemInfo)
	// 怪物掉落的裝備預設未鑑定（暗名、無屬性）
	if isEquipment(itemInfo) {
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
	return true
}

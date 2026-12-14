package system

import (
	"context"
	"fmt"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const (
	innKeyItemID    int32 = 40312
	innPricePerKey  int32 = 300
	innMaxKeys      int32 = 8 // Java: S_HowManyKey(npc, 300, 1, 8, ...)
	innRentalDurSys       = 4 * time.Hour
)

// InnSystem 處理旅館租房/退租邏輯。
// 實作 handler.InnManager 介面。
type InnSystem struct {
	deps *handler.Deps
}

// NewInnSystem 建立旅館系統。
func NewInnSystem(deps *handler.Deps) *InnSystem {
	return &InnSystem{deps: deps}
}

// ReturnRoom 處理退租：移除鑰匙、退還金幣、更新房間。
func (s *InnSystem) ReturnRoom(sess *net.Session, player *world.PlayerInfo, npcObjID, npcID int32) {
	rooms := s.deps.InnRooms[npcID]
	if rooms == nil {
		return
	}

	now := time.Now()
	price := int32(0)
	found := false

	for i := int32(0); i < 16; i++ {
		room := rooms[i]
		if room == nil || room.LodgerID != player.CharID {
			continue
		}
		if now.Before(room.DueTime) {
			price += 60
		}
		room.DueTime = time.Now()
		room.LodgerID = 0
		room.KeyID = 0
		room.Hall = false
		if s.deps.InnRepo != nil {
			_ = s.deps.InnRepo.UpdateRoom(context.Background(), room)
		}
		found = true
		break
	}

	// 移除鑰匙
	keysToRemove := []*world.InvItem{}
	for _, item := range player.Inv.Items {
		if item.InnNpcID == npcID {
			keysToRemove = append(keysToRemove, item)
		}
	}
	for _, key := range keysToRemove {
		price += 20 * key.Count
		player.Inv.RemoveItem(key.ObjectID, key.Count)
		handler.SendRemoveInventoryItem(sess, key.ObjectID)
		found = true
	}

	if found {
		if price > 0 {
			adena := player.Inv.FindByItemID(world.AdenaItemID)
			if adena != nil {
				adena.Count = world.AddCount(adena.Count, price)
				handler.SendItemCountUpdate(sess, adena)
			} else {
				s.giveInnItem(sess, player, world.AdenaItemID, price)
			}
		}
		player.Dirty = true

		npc := s.deps.World.GetNpc(npcObjID)
		npcName := ""
		if npc != nil {
			npcName = npc.Name
		}
		handler.SendHypertextWithData(sess, npcObjID, "inn20", []string{
			npcName, fmt.Sprintf("%d", price),
		})
	} else {
		handler.SendHypertext(sess, npcObjID, "")
	}
}

// RentRoom 處理租房：扣金幣、建立鑰匙、更新房間。
func (s *InnSystem) RentRoom(sess *net.Session, player *world.PlayerInfo, npcObjID, npcID int32, amount int32) {
	// amount 由客戶端提供：不設上限時總價會 int32 溢位，反而讓玩家拿到金幣
	if amount < 1 || amount > innMaxKeys {
		return
	}
	totalCost := innPricePerKey * amount

	adena := player.Inv.FindByItemID(world.AdenaItemID)
	if adena == nil || adena.Count < totalCost {
		npc := s.deps.World.GetNpc(npcObjID)
		npcName := ""
		if npc != nil {
			npcName = npc.Name
		}
		handler.SendHypertextWithData(sess, npcObjID, "inn3", []string{npcName})
		return
	}

	rooms := s.deps.InnRooms[npcID]
	if rooms == nil {
		return
	}
	room := rooms[player.PendingInnRoomNum]
	if room == nil {
		return
	}
	now := time.Now()
	if now.Before(room.DueTime) {
		handler.SendHypertext(sess, npcObjID, "")
		return
	}

	dueTime := now.Add(innRentalDurSys)
	dueUnix := dueTime.Unix()

	keyInfo := s.deps.Items.Get(innKeyItemID)
	if keyInfo == nil {
		s.deps.Log.Warn("旅館鑰匙物品模板不存在", zap.Int32("itemID", innKeyItemID))
		return
	}

	keyItem, ok := s.giveInnKey(sess, player, amount, npcID, player.PendingInnHall, dueUnix)
	if !ok {
		return
	}

	room.KeyID = keyItem.InnKeyID
	room.LodgerID = player.CharID
	room.Hall = player.PendingInnHall
	room.DueTime = dueTime
	if s.deps.InnRepo != nil {
		_ = s.deps.InnRepo.UpdateRoom(context.Background(), room)
	}

	adena.Count -= totalCost
	handler.SendItemCountUpdate(sess, adena)
	handler.SendWeightUpdate(sess, player)
	player.Dirty = true

	npc := s.deps.World.GetNpc(npcObjID)
	npcName := ""
	if npc != nil {
		npcName = npc.Name
	}
	keyName := keyInfo.Name
	if amount > 1 {
		keyName = fmt.Sprintf("%s (%d)", keyName, amount)
	}
	handler.SendServerMessageArgs(sess, 143, npcName, keyName)
	handler.SendHypertextWithData(sess, npcObjID, "inn4", []string{npcName})

	s.deps.Log.Info("旅館租房",
		zap.String("player", player.Name),
		zap.Int32("npcID", npcID),
		zap.Int32("roomNum", room.RoomNumber),
		zap.Bool("hall", player.PendingInnHall),
		zap.Int32("keys", amount),
		zap.Int32("cost", totalCost),
	)
}

func (s *InnSystem) giveInnItem(sess *net.Session, player *world.PlayerInfo, itemID, count int32) (*world.InvItem, bool) {
	if s.deps.ItemCreate != nil {
		return s.deps.ItemCreate.GiveItem(sess, player, itemID, count)
	}
	info := s.deps.Items.Get(itemID)
	if info == nil {
		return nil, false
	}
	existing := player.Inv.FindByItemID(itemID)
	wasExisting := existing != nil && info.Stackable
	item := player.Inv.AddItem(itemID, count, info.Name, info.InvGfx, info.Weight, info.Stackable, byte(info.Bless))
	applyItemTemplate(item, info)
	if wasExisting {
		handler.SendItemCountUpdate(sess, item)
	} else {
		handler.SendAddItem(sess, item, info)
	}
	handler.SendWeightUpdate(sess, player)
	return item, true
}

func (s *InnSystem) giveInnKey(sess *net.Session, player *world.PlayerInfo, amount, npcID int32, hall bool, dueUnix int64) (*world.InvItem, bool) {
	applyKey := func(item *world.InvItem) {
		item.InnKeyID = item.ObjectID
		item.InnNpcID = npcID
		item.InnHall = hall
		item.InnDueTime = dueUnix
	}
	if creator, ok := s.deps.ItemCreate.(craftItemCreatorWithOptions); ok {
		return creator.GiveItemWithOptions(sess, player, innKeyItemID, amount, ItemCreateOptions{
			SingleItem: true,
			BeforeSend: applyKey,
		})
	}
	item, ok := s.giveInnItem(sess, player, innKeyItemID, amount)
	if !ok {
		return nil, false
	}
	applyKey(item)
	return item, true
}

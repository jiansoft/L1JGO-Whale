package system

import (
	"fmt"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// PowerItemSystem 處理強化物品購買邏輯。
// 實作 handler.PowerItemManager 介面。
type PowerItemSystem struct {
	deps *handler.Deps
}

// NewPowerItemSystem 建立強化物品系統。
func NewPowerItemSystem(deps *handler.Deps) *PowerItemSystem {
	return &PowerItemSystem{deps: deps}
}

// BuyPowerItem 購買強化物品（扣金幣+給物品含屬性）。
func (s *PowerItemSystem) BuyPowerItem(sess *net.Session, player *world.PlayerInfo, pItem *data.PowerShopItem) {
	// 驗證金幣
	adena := player.Inv.GetAdena()
	if adena < pItem.Price {
		handler.SendServerMessage(sess, 189)
		return
	}

	// 驗證背包容量
	if player.Inv.IsFull() {
		handler.SendServerMessage(sess, 270)
		return
	}

	adenaItem := player.Inv.FindByItemID(world.AdenaItemID)
	if adenaItem == nil {
		return
	}

	// 先給道具再收錢：給不出（超重、堆疊上限）時金幣不動
	if !s.givePowerItem(sess, player, pItem) {
		return
	}
	adenaItem.Count -= pItem.Price
	player.Dirty = true
	if adenaItem.Count <= 0 {
		player.Inv.RemoveItem(adenaItem.ObjectID, 0)
		handler.SendRemoveInventoryItem(sess, adenaItem.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, adenaItem)
	}
}

// givePowerItem 把強化物品交給玩家（含強化、祝福與屬性），回報是否成功。
func (s *PowerItemSystem) givePowerItem(sess *net.Session, player *world.PlayerInfo, pItem *data.PowerShopItem) bool {
	itemInfo := s.deps.Items.Get(pItem.ItemID)
	itemName := fmt.Sprintf("item#%d", pItem.ItemID)
	gfxID := int32(0)
	weight := int32(0)
	stackable := false
	bless := byte(pItem.Bless)
	if itemInfo != nil {
		itemName = itemInfo.Name
		gfxID = itemInfo.InvGfx
		weight = itemInfo.Weight
		stackable = itemInfo.Stackable
		if pItem.Bless == 0 {
			bless = byte(itemInfo.Bless)
		}
	}

	if s.deps.ItemCreate != nil && itemInfo != nil {
		opts := ItemCreateOptions{}
		if pItem.EnchantLvl != 0 {
			opts.EnchantLvl = int8(pItem.EnchantLvl)
		}
		if pItem.Bless != 0 {
			opts.BlessSet = true
			opts.Bless = byte(pItem.Bless)
		}
		if pItem.AttrKind > 0 {
			opts.BeforeSend = func(item *world.InvItem) {
				item.AttrEnchantKind = int8(pItem.AttrKind)
				item.AttrEnchantLevel = int8(pItem.AttrLevel)
			}
		}
		if creator, ok := s.deps.ItemCreate.(interface {
			GiveItemWithOptions(sess *net.Session, player *world.PlayerInfo, itemID, count int32, opts ItemCreateOptions) (*world.InvItem, bool)
		}); ok {
			_, ok := creator.GiveItemWithOptions(sess, player, pItem.ItemID, 1, opts)
			return ok
		}
		if pItem.EnchantLvl == 0 && pItem.Bless == 0 && pItem.AttrKind <= 0 {
			_, ok := s.deps.ItemCreate.GiveItem(sess, player, pItem.ItemID, 1)
			return ok
		}
	}

	newItem := player.Inv.AddItemWithID(0, pItem.ItemID, 1, itemName, gfxID, weight, stackable, bless)
	newItem.EnchantLvl = int8(pItem.EnchantLvl)
	newItem.Identified = true
	if pItem.AttrKind > 0 {
		newItem.AttrEnchantKind = int8(pItem.AttrKind)
		newItem.AttrEnchantLevel = int8(pItem.AttrLevel)
	}
	handler.SendAddItem(sess, newItem, itemInfo)
	return true
}

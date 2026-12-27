package system

import (
	"cmp"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// wearsTimed 判斷身上有沒有時限裝備，只讀不改。
func wearsTimed(p *world.PlayerInfo, deps *handler.Deps) bool {
	if deps.Items == nil {
		return false
	}
	for slot := world.EquipSlot(1); slot < world.SlotMax; slot++ {
		if item := p.Equip.Get(slot); item != nil {
			if info := deps.Items.Get(item.ItemID); info != nil && info.MaxUseTime > 0 {
				return true
			}
		}
	}
	return false
}

// tickTimedEquipment 每秒扣除穿戴中時限裝備的剩餘時間，用完就消失（Java: L1EquipmentTimer）。
// 沒穿在身上時不扣；第一次穿上才開始計算，更新前就持有的裝備也一樣。
func tickTimedEquipment(p *world.PlayerInfo, deps *handler.Deps) {
	if p.Inv == nil || deps.Items == nil {
		return
	}
	for slot := world.EquipSlot(1); slot < world.SlotMax; slot++ {
		item := p.Equip.Get(slot)
		if item == nil {
			continue
		}
		info := deps.Items.Get(item.ItemID)
		if info == nil || info.MaxUseTime <= 0 {
			continue
		}
		item.RemainTime = cmp.Or(item.RemainTime, info.MaxUseTime) - 1
		if item.RemainTime <= 0 {
			expireEquipment(p, slot, item, deps)
		} else if item.RemainTime%60 == 0 { // 名稱只顯示到分鐘，每分鐘更新並存檔
			p.Dirty = true
			sendItemNameUpdate(p.Session, item, info)
		}
	}
}

// expireEquipment 脫下並移除時間用完的裝備；受詛咒的也會移除。
func expireEquipment(p *world.PlayerInfo, slot world.EquipSlot, item *world.InvItem, deps *handler.Deps) {
	if deps.Equip != nil {
		deps.Equip.UnequipSlot(p.Session, p, slot)
	}
	p.Inv.RemoveItem(item.ObjectID, item.Count)
	p.Dirty = true
	handler.SendRemoveInventoryItem(p.Session, item.ObjectID)
	handler.SendWeightUpdate(p.Session, p)
	handler.SendSystemMessage(p.Session, item.Name+" 的使用時間已經用完，消失了。")
	deps.ItemFlow.Record(p, reasonTimeUp, "")
}

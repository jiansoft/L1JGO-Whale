package system

import (
	"fmt"
	"math"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// 特殊強化卷軸（Java Enchant.scrollOfEnchantWeaponAttr / scrollOfEnchantWeaponIvoryTower / scrollOfEnchantArmorIvoryTower）。

const (
	ivoryTowerArmorScroll  int32 = 49311
	ivoryTowerWeaponScroll int32 = 49312

	msgNothingHappened   uint16 = 79
	msgAttrEnchantOK     uint16 = 1410 // 對 %0 附加強大的魔法力量成功
	msgAttrEnchantFailed uint16 = 1411 // 對 %0 附加魔法失敗
	msgCannotEnchant     uint16 = 1453 // 此裝備無法使用強化
	attrEnchantMaxLevel  int8   = 3
)

// attrScrollKind 武器屬性強化卷軸 → 屬性（0:無 1:地 2:火 4:水 8:風）。
var attrScrollKind = map[int32]int8{
	41429: 8, // 風
	41430: 1, // 地
	41431: 4, // 水
	41432: 2, // 火
}

// ivoryTowerWeapons 象牙塔武器：只能用象牙塔對武器施法的卷軸。
var ivoryTowerWeapons = map[int32]bool{7: true, 35: true, 48: true, 73: true, 105: true, 120: true, 147: true, 156: true, 174: true, 175: true, 224: true}

// ivoryTowerArmors 象牙塔與泡水防具：只能用象牙塔對盔甲施法的卷軸。
var ivoryTowerArmors = map[int32]bool{
	20028: true, 20082: true, 20126: true, 20173: true, 20206: true, 20232: true, 21138: true,
	21051: true, 21052: true, 21053: true, 21054: true, 21055: true, 21056: true, 21140: true, 21141: true,
}

// specialEnchant 處理屬性卷軸、象牙塔卷軸，以及一般卷軸用在象牙塔裝備上的情況。回傳 true 表示已處理。
func (s *ItemUseSystem) specialEnchant(sess *net.Session, player *world.PlayerInfo, scroll, target *world.InvItem, targetInfo *data.ItemInfo) bool {
	if kind, ok := attrScrollKind[scroll.ItemID]; ok {
		s.attrEnchant(sess, player, scroll, target, targetInfo, kind)
		return true
	}
	switch scroll.ItemID {
	case ivoryTowerWeaponScroll:
		s.ivoryTowerEnchant(sess, player, scroll, target, targetInfo, ivoryTowerWeapons)
		return true
	case ivoryTowerArmorScroll:
		s.ivoryTowerEnchant(sess, player, scroll, target, targetInfo, ivoryTowerArmors)
		return true
	}
	if ivoryTowerWeapons[target.ItemID] || ivoryTowerArmors[target.ItemID] {
		handler.SendServerMessage(sess, msgNothingHappened) // 一般卷軸不能強化象牙塔裝備
		return true
	}
	return false
}

// attrEnchant 武器屬性強化：同屬性 +1（上限 3），不同屬性改成新屬性 1 級；成功率為設定 attr_chance，失敗只扣卷軸。
func (s *ItemUseSystem) attrEnchant(sess *net.Session, player *world.PlayerInfo, scroll, target *world.InvItem, targetInfo *data.ItemInfo, kind int8) {
	if targetInfo.Category != data.CategoryWeapon {
		handler.SendServerMessage(sess, msgNothingHappened)
		return
	}
	if targetInfo.SafeEnchant < 0 {
		handler.SendServerMessage(sess, msgCannotEnchant)
		return
	}
	same := target.AttrEnchantKind == kind
	if same && target.AttrEnchantLevel >= attrEnchantMaxLevel {
		handler.SendServerMessage(sess, msgCannotEnchant)
		return
	}
	name := handler.BuildViewName(target, targetInfo)
	chance := 0
	if s.deps.Config != nil {
		chance = int(math.Round(s.deps.Config.Enchant.AttrChance * 100))
	}
	if chance >= world.RandInt(100)+1 {
		level := int8(1)
		if same {
			level = target.AttrEnchantLevel + 1
		}
		target.AttrEnchantKind, target.AttrEnchantLevel = kind, level
		player.Dirty = true
		handler.SendServerMessageArgs(sess, msgAttrEnchantOK, name)
		handler.SendItemStatusUpdate(sess, target, targetInfo)
		handler.SendItemNameUpdate(sess, target, targetInfo)
		if target.Equipped && s.deps.Equip != nil {
			s.deps.Equip.RecalcEquipStats(sess, player)
		}
		s.deps.Log.Info(fmt.Sprintf("屬性強化成功  角色=%s  道具=%s  屬性=%d  等級=%d", player.Name, targetInfo.Name, kind, level))
	} else {
		handler.SendServerMessageArgs(sess, msgAttrEnchantFailed, name)
	}
	s.consumeScroll(sess, player, scroll)
}

// ivoryTowerEnchant 象牙塔卷軸：只能用在對應的象牙塔裝備，安定值以下必定 +1，否則沒有效果（不扣卷軸）。
func (s *ItemUseSystem) ivoryTowerEnchant(sess *net.Session, player *world.PlayerInfo, scroll, target *world.InvItem, targetInfo *data.ItemInfo, allowed map[int32]bool) {
	if !allowed[target.ItemID] || int(target.EnchantLvl) >= targetInfo.SafeEnchant {
		handler.SendServerMessage(sess, msgNothingHappened)
		return
	}
	s.consumeScroll(sess, player, scroll)
	target.EnchantLvl++
	player.Dirty = true
	lightColor := "$245"
	if targetInfo.Category == data.CategoryArmor {
		lightColor = "$252"
	}
	handler.SendItemStatusUpdate(sess, target, targetInfo)
	handler.SendItemNameUpdate(sess, target, targetInfo)
	sendEffectOnPlayer(sess, player.CharID, 2583)
	handler.SendServerMessageArgs(sess, 161, handler.BuildViewName(target, targetInfo), lightColor, "$247")
	if target.Equipped && s.deps.Equip != nil {
		s.deps.Equip.RecalcEquipStats(sess, player)
	}
}

// consumeScroll 扣一張卷軸並更新客戶端。
func (s *ItemUseSystem) consumeScroll(sess *net.Session, player *world.PlayerInfo, scroll *world.InvItem) {
	if player.Inv.RemoveItem(scroll.ObjectID, 1) {
		handler.SendRemoveInventoryItem(sess, scroll.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, scroll)
	}
	handler.SendWeightUpdate(sess, player)
}

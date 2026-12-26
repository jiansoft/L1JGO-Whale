package system

import (
	"fmt"
	"slices"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// EquipSystem 負責所有裝備邏輯（穿脫武器/防具、套裝系統、屬性計算）。
// 實作 handler.EquipManager 介面。
type EquipSystem struct {
	deps *handler.Deps
}

// NewEquipSystem 建立裝備系統。
func NewEquipSystem(deps *handler.Deps) *EquipSystem {
	return &EquipSystem{deps: deps}
}

// isCursed 回報道具是否受詛咒；封印（最高位元）不影響判斷，否則封印後就能脫下。
func isCursed(item *world.InvItem) bool {
	return item != nil && item.Bless&^128 == 2
}

// ==================== 裝備武器 ====================

// EquipWeapon 裝備武器或脫下已裝備的武器。
func (s *EquipSystem) EquipWeapon(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, itemInfo *data.ItemInfo) {
	if invItem.Equipped {
		// 詛咒物品不可脫下（Java: bless == 2, message 150）
		if isCursed(invItem) {
			handler.SendServerMessage(sess, 150)
			return
		}
		// 已裝備 → 脫下
		s.UnequipSlot(sess, player, world.SlotWeapon)
		return
	}

	// 職業限制
	if !canClassUse(player.ClassType, itemInfo) {
		handler.SendServerMessage(sess, 264) // "你的職業無法使用此道具。"
		return
	}

	// 等級限制
	if !checkLevelRestriction(sess, player.Level, itemInfo) {
		return
	}

	// 變身武器限制
	if player.PolyID != 0 && s.deps.Polys != nil {
		poly := s.deps.Polys.GetByID(player.PolyID)
		if poly != nil && !poly.IsWeaponEquipable(itemInfo.Type) {
			handler.SendServerMessage(sess, 285) // "此形態無法裝備此武器。"
			return
		}
	}

	// 雙手武器不能搭配盾牌，臂甲可以（Java: C_ItemUSe.UseWeapon 只檢查 type 7）
	shield := player.Equip.Get(world.SlotShield)
	dropShield := shield != nil && world.IsTwoHanded(itemInfo.Type)
	if dropShield && isCursed(shield) {
		handler.SendServerMessage(sess, 128) // 拿著盾牌時無法使用雙手武器
		return
	}

	// 脫下當前武器；受詛咒的不能換下
	if cur := player.Equip.Weapon(); cur != nil {
		if isCursed(cur) {
			handler.SendServerMessage(sess, 150)
			return
		}
		s.UnequipSlot(sess, player, world.SlotWeapon)
	}
	if dropShield {
		s.UnequipSlot(sess, player, world.SlotShield)
	}

	// 裝備
	invItem.Equipped = true
	player.Equip.Set(world.SlotWeapon, invItem)
	player.CurrentWeapon = world.WeaponVisualID(itemInfo.Type)

	// 傳送背包狀態更新
	sendItemNameUpdate(sess, invItem, itemInfo)
	sendEquipSlotUpdate(sess, invItem.ObjectID, world.SlotWeapon, true)

	// 套裝偵測
	newSetPoly, oldSetPoly := s.updateArmorSetOnEquip(player, invItem.ItemID)

	// 重新計算裝備屬性
	s.RecalcEquipStats(sess, player)

	// 廣播視覺更新
	s.broadcastVisualUpdate(sess, player)

	// 套裝變身
	s.undoSetPoly(player, oldSetPoly)
	s.doSetPoly(player, newSetPoly)

	// 武器專屬變身（item-on-equip）
	// 對應 Java com.lineage.data.item_weapon.RealDeathKnightSword.execute case 1
	//   pc.setPolyName("tw fire deathknight");
	//   L1PolyMorph.doPoly(pc, 12232, 1800, 1);  // cause=1 (PolyCauseMagic)
	if invItem.ItemID == 850 && s.deps.Polymorph != nil {
		s.deps.Polymorph.DoPoly(player, 12232, 1800, data.PolyCauseMagic)
	}
	if itemInfo.HasteItem {
		s.applyHasteItemOnEquip(sess, player)
	}

	s.deps.Log.Debug("武器裝備",
		zap.String("player", player.Name),
		zap.String("weapon", invItem.Name),
		zap.String("type", itemInfo.Type),
	)
}

// ==================== 裝備防具 ====================

// EquipArmor 裝備防具或脫下已裝備的防具。
func (s *EquipSystem) EquipArmor(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, itemInfo *data.ItemInfo) {
	slot := world.ArmorSlotFromType(itemInfo.Type)
	if slot == world.SlotNone {
		s.deps.Log.Debug("未知防具類型", zap.String("type", itemInfo.Type))
		return
	}

	if invItem.Equipped {
		// 詛咒物品不可脫下
		if isCursed(invItem) {
			handler.SendServerMessage(sess, 150)
			return
		}

		eqSlot := s.FindEquippedSlot(player, invItem)
		if eqSlot == world.SlotNone {
			return
		}

		// 脫下分層限制（Java C_ItemUSe.java）
		// T恤不可在身體防具穿著時脫下
		if eqSlot == world.SlotTShirt && player.Equip.Get(world.SlotArmor) != nil {
			handler.SendServerMessage(sess, 127)
			return
		}
		// 身體防具或T恤不可在斗篷穿著時脫下
		if (eqSlot == world.SlotArmor || eqSlot == world.SlotTShirt) && player.Equip.Get(world.SlotCloak) != nil {
			handler.SendServerMessage(sess, 127)
			return
		}

		// 隱身中點斗篷只會現身，斗篷還穿著，這樣才能穿著它戰鬥（Java: L1PcInventory.setEquipped）
		if slices.Contains(invisCloaks, invItem.ItemID) && handler.IsSkillInvisible(player) {
			s.applyInvisCloak(player, false)
			return
		}

		s.UnequipSlot(sess, player, eqSlot)
		return
	}

	// 職業限制
	if !canClassUse(player.ClassType, itemInfo) {
		handler.SendServerMessage(sess, 264)
		return
	}

	// 等級限制
	if !checkLevelRestriction(sess, player.Level, itemInfo) {
		return
	}

	// 變身防具限制
	if player.PolyID != 0 && s.deps.Polys != nil {
		poly := s.deps.Polys.GetByID(player.PolyID)
		if poly != nil && !poly.IsArmorEquipable(itemInfo.Type) {
			handler.SendServerMessage(sess, 285)
			return
		}
	}

	// 戒指：依序找空欄位（Ring1 → Ring2 → Ring3(需任務79) → Ring4(需任務80)）
	if slot == world.SlotRing1 {
		if player.Equip.Get(world.SlotRing1) == nil {
			slot = world.SlotRing1
		} else if player.Equip.Get(world.SlotRing2) == nil {
			slot = world.SlotRing2
		} else if player.Equip.Get(world.SlotRing3) == nil && player.IsQuestDone(79) {
			slot = world.SlotRing3
		} else if player.Equip.Get(world.SlotRing4) == nil && player.IsQuestDone(80) {
			slot = world.SlotRing4
		} else if isCursed(player.Equip.Get(world.SlotRing1)) {
			slot = world.SlotRing2 // 滿了就替換第一只，第一只受詛咒時換第二只
		}
	}

	// 已經穿著的受詛咒裝備不能換下
	if cur := player.Equip.Get(slot); isCursed(cur) {
		handler.SendServerMessage(sess, 150)
		return
	}

	// 盾牌 + 臂甲互斥（Java: type 7 和 type 13）
	if slot == world.SlotShield {
		if player.Equip.Get(world.SlotGuarder) != nil {
			handler.SendServerMessage(sess, 124)
			return
		}
	}
	if slot == world.SlotGuarder {
		if player.Equip.Get(world.SlotShield) != nil {
			handler.SendServerMessage(sess, 124)
			return
		}
	}

	// 盾牌：不可與雙手武器同時裝備
	if slot == world.SlotShield {
		wpn := player.Equip.Weapon()
		if wpn != nil {
			wpnInfo := s.deps.Items.Get(wpn.ItemID)
			if wpnInfo != nil && world.IsTwoHanded(wpnInfo.Type) {
				if isCursed(wpn) {
					handler.SendServerMessage(sess, 129) // 拿著雙手武器時無法使用盾牌
					return
				}
				s.UnequipSlot(sess, player, world.SlotWeapon)
			}
		}
	}

	// 穿著分層限制（Java C_ItemUSe.java）
	if slot == world.SlotTShirt {
		if player.Equip.Get(world.SlotCloak) != nil {
			sendServerMessageS(sess, 126, "$224", "$225")
			return
		}
		if player.Equip.Get(world.SlotArmor) != nil {
			sendServerMessageS(sess, 126, "$224", "$226")
			return
		}
	}
	if slot == world.SlotArmor {
		if player.Equip.Get(world.SlotCloak) != nil {
			sendServerMessageS(sess, 126, "$226", "$225")
			return
		}
	}

	// 脫下此欄位的現有裝備
	if cur := player.Equip.Get(slot); cur != nil {
		s.UnequipSlot(sess, player, slot)
	}

	// 裝備
	invItem.Equipped = true
	player.Equip.Set(slot, invItem)
	canRide := s.rideHorse(player, invItem)

	sendItemNameUpdate(sess, invItem, itemInfo)
	sendEquipSlotUpdate(sess, invItem.ObjectID, slot, true)

	// 套裝偵測
	newSetPoly, oldSetPoly := s.updateArmorSetOnEquip(player, invItem.ItemID)

	// 重新計算裝備屬性
	s.RecalcEquipStats(sess, player)

	// 套裝變身；軍馬頭盔用完次數就只是一頂頭盔
	s.undoSetPoly(player, oldSetPoly)
	if canRide {
		s.doSetPoly(player, newSetPoly)
	}

	// 特殊裝備效果：隱身斗篷
	if slices.Contains(invisCloaks, invItem.ItemID) {
		s.applyInvisCloak(player, true)
	}
	// 特殊裝備效果：傳送(1)/變形(2)/召喚(5)控制戒指（Java: L1EquipmentSlot.setArmor → S_Ability）
	if abilityType := controlRingAbilityType(invItem.ItemID); abilityType != 0 {
		sendAbility(sess, abilityType, true)
	}
	if itemInfo.HasteItem {
		s.applyHasteItemOnEquip(sess, player)
	}

	s.deps.Log.Debug("防具裝備",
		zap.String("player", player.Name),
		zap.String("armor", invItem.Name),
		zap.String("slot", itemInfo.Type),
	)
}

// ==================== 脫下裝備 ====================

// UnequipSlot 脫下指定欄位的裝備。
func (s *EquipSystem) UnequipSlot(sess *net.Session, player *world.PlayerInfo, slot world.EquipSlot) {
	item := player.Equip.Get(slot)
	if item == nil {
		return
	}

	item.Equipped = false
	player.Equip.Set(slot, nil)

	// 檢查是否破壞了護甲套裝
	brokenSetPoly := s.updateArmorSetOnUnequip(player)

	// 脫下武器時清除視覺
	if slot == world.SlotWeapon {
		player.CurrentWeapon = 0
		s.removeWeaponDependentBuffsOnUnequip(player)
		s.broadcastVisualUpdate(sess, player)
	}

	// 更新物品名稱
	itemInfo := s.deps.Items.Get(item.ItemID)
	sendItemNameUpdate(sess, item, itemInfo)
	sendEquipSlotUpdate(sess, item.ObjectID, slot, false)
	if itemInfo != nil && itemInfo.HasteItem {
		s.applyHasteItemOnUnequip(sess, player)
	}

	// 重新計算屬性
	s.RecalcEquipStats(sess, player)

	// 特殊效果解除：隱身斗篷
	if slices.Contains(invisCloaks, item.ItemID) {
		s.applyInvisCloak(player, false)
	}
	// 特殊效果解除：控制戒指（若仍裝備另一枚同類控制戒指則維持開啟）
	if abilityType := controlRingAbilityType(item.ItemID); abilityType != 0 && !hasControlRingAbility(player, abilityType) {
		sendAbility(sess, abilityType, false)
	}

	// 武器專屬變身解除（item-on-unequip）
	// 對應 Java com.lineage.data.item_weapon.RealDeathKnightSword.execute case 0
	//   L1PolyMorph.undoPoly(pc);
	if slot == world.SlotWeapon && item.ItemID == 850 && s.deps.Polymorph != nil {
		s.deps.Polymorph.UndoPoly(player)
	}

	// 套裝破壞時還原變身
	s.undoSetPoly(player, brokenSetPoly)
}

// 軍馬頭盔的外型，男女不同。
const (
	horseFemale int32 = 6080
	horseMale   int32 = 6094
)

// setShape 是套裝穿齊之後的外型。
func setShape(player *world.PlayerInfo, polyID int32) int32 {
	if polyID == horseFemale && player.Sex == 0 {
		return horseMale
	}
	return polyID
}

// doSetPoly 穿齊套裝時變身；polyID 是 0 代表這套不變身。
func (s *EquipSystem) doSetPoly(player *world.PlayerInfo, polyID int32) {
	if polyID <= 0 || s.deps.Polymorph == nil {
		return
	}
	s.deps.Polymorph.DoPoly(player, setShape(player, polyID), 0, data.PolyCauseNPC)
}

// undoSetPoly 套裝不完整時還原；已經換成別的外型就不動（Java: L1ArmorSet.cancelEffect）。
func (s *EquipSystem) undoSetPoly(player *world.PlayerInfo, polyID int32) {
	if polyID <= 0 || s.deps.Polymorph == nil || player.TempCharGfx != setShape(player, polyID) {
		return
	}
	s.deps.Polymorph.UndoPoly(player)
}

// rideHorse 處理剛戴上的軍馬頭盔：少一次使用次數、解除勇敢藥水；回報 false 代表次數已經用完，不能騎馬。
// 其他道具一律回報 true。
func (s *EquipSystem) rideHorse(player *world.PlayerInfo, item *world.InvItem) bool {
	if item.ItemID != handler.HorseHelmet {
		return true
	}
	if s.deps.Skill != nil && player.HasBuff(handler.SkillStatusBrave) {
		s.deps.Skill.RemoveBuffAndRevert(player, handler.SkillStatusBrave)
		player.BraveSpeed, player.BraveTicks = 0, 0
		for _, viewer := range s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID) {
			sendBravePacket(viewer.Session, player.CharID, 0, 0)
		}
	}
	if item.ChargeCount == 0 {
		return false
	}
	item.ChargeCount--
	player.Dirty = true
	return true
}

// FindEquippedSlot 找到物品所在的裝備欄位。
func (s *EquipSystem) FindEquippedSlot(player *world.PlayerInfo, item *world.InvItem) world.EquipSlot {
	for i := world.EquipSlot(1); i < world.SlotMax; i++ {
		if player.Equip.Get(i) == item {
			return i
		}
	}
	return world.SlotNone
}

// ==================== 屬性計算 ====================

// RecalcEquipStats 重新計算裝備屬性並發送更新封包。
func (s *EquipSystem) RecalcEquipStats(sess *net.Session, player *world.PlayerInfo) {
	old := player.EquipBonuses
	applyEquipStats(player, s.deps.Items, s.deps.ArmorSets, s.deps.ItemPowers)

	// 發送更新封包
	handler.SendPlayerStatus(sess, player)
	handler.SendAbilityScores(sess, player)
	handler.SendMagicStatus(sess, byte(player.SP), uint16(player.MR))

	// 力量、體質或裝備的負重加成變化時更新負重上限
	neo := player.EquipBonuses
	if neo.AddStr != old.AddStr || neo.AddCon != old.AddCon || neo.WeightReduction != old.WeightReduction {
		handler.SendWeightUpdate(sess, player)
	}
}

// InitEquipStats 進入世界時初始化裝備屬性（不發送封包）：
//  1. 設定基礎 AC
//  2. 偵測護甲套裝
//  3. 計算裝備屬性加成
func (s *EquipSystem) InitEquipStats(player *world.PlayerInfo) {
	player.AC = int16(s.deps.Config.Gameplay.BaseAC)
	player.BaseACAdj = 0
	detectActiveArmorSet(player, s.deps.ArmorSets)
	s.restoreSetShape(player)
	applyEquipStats(player, s.deps.Items, s.deps.ArmorSets, s.deps.ItemPowers)
	handler.SyncBaseACMR(player) // 等級與敏捷的 AC、職業與精神的抗魔（Java resetBaseAc/resetBaseMr）
	s.restoreHasteItemStateOnInit(player)
	restoreInvisCloak(player)
}

// restoreSetShape 登入時換回套裝的外型；軍馬頭盔等於重新戴上，一樣少一次（Java: L1PcInventory.loadItems）。
func (s *EquipSystem) restoreSetShape(player *world.PlayerInfo) {
	canRide := true
	if helmet := player.Equip.Get(world.SlotHelm); helmet != nil {
		canRide = s.rideHorse(player, helmet)
	}
	if s.deps.ArmorSets == nil {
		return
	}
	if set := s.deps.ArmorSets.GetByID(player.ActiveSetID); set != nil && set.PolyID > 0 && canRide {
		player.TempCharGfx = setShape(player, set.PolyID)
		player.PolyID = player.TempCharGfx
	}
}

// SendEquipList 發送完整裝備欄位列表封包（登入時用）。
func (s *EquipSystem) SendEquipList(sess *net.Session, player *world.PlayerInfo) {
	sendEquipSlotList(sess, player)
	// 登入還原控制戒指客戶端能力開關（Java: C_LoginToServer → L1EquipmentSlot.setArmor → S_Ability）
	var sent [6]bool
	for i := world.EquipSlot(1); i < world.SlotMax; i++ {
		item := player.Equip.Get(i)
		if item == nil {
			continue
		}
		if abilityType := controlRingAbilityType(item.ItemID); abilityType != 0 && !sent[abilityType] {
			sent[abilityType] = true
			sendAbility(sess, abilityType, true)
		}
	}
}

// elvenShield 是精靈盾牌，妖精拿著時魔防多 5。
const elvenShield int32 = 20236

// ==================== 套裝系統 ====================

// equippedItemSet 回傳目前所有已裝備物品的 ID 集合。
func equippedItemSet(player *world.PlayerInfo) map[int32]bool {
	m := make(map[int32]bool, 14)
	for i := world.EquipSlot(1); i < world.SlotMax; i++ {
		if item := player.Equip.Get(i); item != nil {
			m[item.ItemID] = true
		}
	}
	return m
}

// detectActiveArmorSet 偵測玩家是否穿著完整套裝。
func detectActiveArmorSet(player *world.PlayerInfo, armorSets *data.ArmorSetTable) {
	if armorSets == nil {
		return
	}
	equipped := equippedItemSet(player)
	checked := make(map[int]bool)
	for itemID := range equipped {
		for _, set := range armorSets.GetSetsForItem(itemID) {
			if checked[set.ID] {
				continue
			}
			checked[set.ID] = true
			count := 0
			for _, sid := range set.Items {
				if equipped[sid] {
					count++
				}
			}
			if count >= len(set.Items) {
				player.ActiveSetID = set.ID
				return
			}
		}
	}
}

// updateArmorSetOnEquip 裝備物品時偵測套裝完成。
func (s *EquipSystem) updateArmorSetOnEquip(player *world.PlayerInfo, itemID int32) (newPolyID, oldPolyID int32) {
	armorSets := s.deps.ArmorSets
	if armorSets == nil {
		return 0, 0
	}
	equipped := equippedItemSet(player)
	for _, set := range armorSets.GetSetsForItem(itemID) {
		count := 0
		for _, sid := range set.Items {
			if equipped[sid] {
				count++
			}
		}
		if count >= len(set.Items) && player.ActiveSetID != set.ID {
			if player.ActiveSetID != 0 {
				if old := armorSets.GetByID(player.ActiveSetID); old != nil {
					oldPolyID = old.PolyID
				}
			}
			player.ActiveSetID = set.ID
			return set.PolyID, oldPolyID
		}
	}
	return 0, 0
}

// updateArmorSetOnUnequip 脫下物品後偵測套裝是否破壞。
func (s *EquipSystem) updateArmorSetOnUnequip(player *world.PlayerInfo) (brokenPolyID int32) {
	armorSets := s.deps.ArmorSets
	if armorSets == nil || player.ActiveSetID == 0 {
		return 0
	}
	set := armorSets.GetByID(player.ActiveSetID)
	if set == nil {
		player.ActiveSetID = 0
		return 0
	}
	equipped := equippedItemSet(player)
	count := 0
	for _, sid := range set.Items {
		if equipped[sid] {
			count++
		}
	}
	if count < len(set.Items) {
		player.ActiveSetID = 0
		return set.PolyID
	}
	return 0
}

// itemDmgMod 是一件裝備本身的額外傷害，包含 NPC 魔法附加、不含強化等級。
func itemDmgMod(info *data.ItemInfo, item *world.InvItem) int {
	if item.DmgByMagic > 0 && item.DmgMagicExpiry > 0 {
		return info.DmgMod + int(item.DmgByMagic)
	}
	return info.DmgMod
}

// applyItemPowerBonuses 為單一已裝備物品套用 L1ItemPower 強化加成到 stats。
// Java: L1ItemPower.getMr/getMpr/getSp/getHitModifierByArmor/get_addhp/getDamageReduction。
//
// 設計上抽出為獨立函式供回歸測試（避免重建 ItemTable + PlayerInfo + Equip 等整套狀態）。
func applyItemPowerBonuses(stats *world.EquipStats, itemPowers *data.ItemPowerTable, itemID int32, enchant int) {
	if stats == nil || itemPowers == nil {
		return
	}
	for _, rule := range itemPowers.Get(itemID) {
		bonus := rule.Bonus(enchant)
		if bonus == 0 {
			continue
		}
		switch rule.Stat {
		case data.ItemPowerStatMR:
			stats.MDef += bonus
		case data.ItemPowerStatMPR:
			stats.AddMPR += bonus
		case data.ItemPowerStatSP:
			stats.AddSP += bonus
		case data.ItemPowerStatHIT:
			stats.HitMod += bonus
		case data.ItemPowerStatHP:
			stats.AddHP += bonus
		case data.ItemPowerStatDmgReduce:
			stats.DmgReduction += bonus
		}
	}
}

// applyEquipStats 計算裝備屬性加成並應用到玩家（不發送封包）。
func applyEquipStats(player *world.PlayerInfo, items *data.ItemTable, armorSets *data.ArmorSetTable, itemPowers *data.ItemPowerTable) {
	old := player.EquipBonuses
	neo := calcEquipStats(player, items, armorSets, itemPowers)

	player.AC += int16(neo.AC - old.AC)
	player.Str += int16(neo.AddStr - old.AddStr)
	player.Dex += int16(neo.AddDex - old.AddDex)
	player.Con += int16(neo.AddCon - old.AddCon)
	player.Intel += int16(neo.AddInt - old.AddInt)
	player.Wis += int16(neo.AddWis - old.AddWis)
	player.Cha += int16(neo.AddCha - old.AddCha)
	player.MaxHP += int32(neo.AddHP - old.AddHP)
	player.MaxMP += int32(neo.AddMP - old.AddMP)
	player.HitMod += int16(neo.HitMod - old.HitMod)
	player.DmgMod += int16(neo.DmgMod - old.DmgMod)
	player.BowHitMod += int16(neo.BowHitMod - old.BowHitMod)
	player.BowDmgMod += int16(neo.BowDmgMod - old.BowDmgMod)
	player.HPR += int16(neo.AddHPR - old.AddHPR)
	player.MPR += int16(neo.AddMPR - old.AddMPR)
	player.SP += int16(neo.AddSP - old.AddSP)
	player.MR += int16(neo.MDef - old.MDef)

	// 元素抗性
	player.FireRes += int16(neo.DefFire - old.DefFire)
	player.WaterRes += int16(neo.DefWater - old.DefWater)
	player.WindRes += int16(neo.DefWind - old.DefWind)
	player.EarthRes += int16(neo.DefEarth - old.DefEarth)

	// 狀態抗性
	player.RegistStun += int16(neo.RegistStun - old.RegistStun)
	player.RegistStone += int16(neo.RegistStone - old.RegistStone)
	player.RegistSleep += int16(neo.RegistSleep - old.RegistSleep)
	player.RegistFreeze += int16(neo.RegistFreeze - old.RegistFreeze)
	player.RegistSustain += int16(neo.RegistSustain - old.RegistSustain)
	player.RegistBlind += int16(neo.RegistBlind - old.RegistBlind)

	player.EquipWeightPct += int16(neo.WeightReduction - old.WeightReduction)

	// 武器吸血/吸魔
	player.DrainDiceHP += neo.DiceHP - old.DiceHP
	player.DrainSuckingHP += neo.SuckingHP - old.SuckingHP
	player.DrainDiceMP += neo.DiceMP - old.DiceMP
	player.DrainSuckingMP += neo.SuckingMP - old.SuckingMP

	if player.HP > player.MaxHP {
		player.HP = player.MaxHP
	}
	if player.MP > player.MaxMP {
		player.MP = player.MaxMP
	}

	player.EquipBonuses = neo
}

// calcEquipStats 計算玩家所有裝備的屬性加成總和（含套裝加成與 L1ItemPower 強化加成）。
func calcEquipStats(player *world.PlayerInfo, items *data.ItemTable, armorSets *data.ArmorSetTable, itemPowers *data.ItemPowerTable) world.EquipStats {
	var stats world.EquipStats
	for i := world.EquipSlot(1); i < world.SlotMax; i++ {
		invItem := player.Equip.Get(i)
		if invItem == nil {
			continue
		}
		info := items.Get(invItem.ItemID)
		if info == nil {
			continue
		}
		// 強化等級：武器加命中與傷害，防具加防禦，飾品都不加
		hit, dmg := info.HitMod, itemDmgMod(info, invItem)
		stats.AC += info.AC
		switch {
		case i == world.SlotWeapon:
			enchant := int(invItem.EnchantLvl)
			hit, dmg = hit+enchant/2, dmg+enchant
		case !world.IsAccessorySlot(i):
			stats.AC -= int(invItem.EnchantLvl)
		}
		if invItem.HitByMagic > 0 && invItem.DmgMagicExpiry > 0 {
			hit += int(invItem.HitByMagic)
		}
		if i == world.SlotWeapon && isRangedWeaponType(info.Type) { // 弓與鐵手甲的加成算在射擊上
			stats.BowHitMod += hit
			stats.BowDmgMod += dmg
		} else {
			stats.HitMod += hit
			stats.DmgMod += dmg
		}
		if invItem.AcByMagic > 0 && invItem.AcMagicExpiry > 0 {
			stats.AC -= int(invItem.AcByMagic)
		}
		stats.BowHitMod += info.BowHitMod
		stats.BowDmgMod += info.BowDmgMod
		stats.AddStr += info.AddStr
		stats.AddDex += info.AddDex
		stats.AddCon += info.AddCon
		stats.AddInt += info.AddInt
		stats.AddWis += info.AddWis
		stats.AddCha += info.AddCha
		stats.AddHP += info.AddHP
		stats.AddMP += info.AddMP
		stats.AddHPR += info.AddHPR
		stats.AddMPR += info.AddMPR
		stats.AddSP += info.AddSP
		stats.MDef += info.MDef
		if invItem.ItemID == elvenShield && player.ClassType == 2 {
			stats.MDef += 5
		}

		// 元素抗性
		stats.DefFire += info.DefFire
		stats.DefWater += info.DefWater
		stats.DefWind += info.DefWind
		stats.DefEarth += info.DefEarth

		// 飾品強化卷軸累積的個別加成
		stats.DefEarth += int(invItem.Acc.EarthMR)
		stats.DefFire += int(invItem.Acc.FireMR)
		stats.DefWater += int(invItem.Acc.WaterMR)
		stats.DefWind += int(invItem.Acc.WindMR)
		stats.AddHPR += int(invItem.Acc.HPR)
		stats.AddMPR += int(invItem.Acc.MPR)
		stats.AddHP += int(invItem.Acc.HP)
		stats.AddMP += int(invItem.Acc.MP)
		stats.MDef += int(invItem.Acc.MDef)
		stats.AddSP += int(invItem.Acc.SP)

		// 狀態抗性
		stats.RegistStun += info.RegistStun
		stats.RegistStone += info.RegistStone
		stats.RegistSleep += info.RegistSleep
		stats.RegistFreeze += info.RegistFreeze
		stats.RegistSustain += info.RegistSustain
		stats.RegistBlind += info.RegistBlind

		// 傷害減免
		stats.DmgReduction += info.DmgReduction
		stats.WeightReduction += info.WeightReduction

		// 武器吸血/吸魔
		stats.DiceHP += info.DiceHP
		stats.SuckingHP += info.SuckingHP
		stats.DiceMP += info.DiceMP
		stats.SuckingMP += info.SuckingMP

		// L1ItemPower：依強化等級為特殊物品 ID 提供額外加成（MISS-P1-005）。
		applyItemPowerBonuses(&stats, itemPowers, invItem.ItemID, int(invItem.EnchantLvl))
	}
	// 套裝加成
	if player.ActiveSetID > 0 && armorSets != nil {
		if set := armorSets.GetByID(player.ActiveSetID); set != nil {
			stats.AC += set.AC
			stats.AddHP += set.HP
			stats.AddMP += set.MP
			stats.AddHPR += set.HPR
			stats.AddMPR += set.MPR
			stats.MDef += set.MR
			stats.AddStr += set.Str
			stats.AddDex += set.Dex
			stats.AddCon += set.Con
			stats.AddInt += set.Intl
			stats.AddWis += set.Wis
			stats.AddCha += set.Cha
			stats.HitMod += set.Hit
			stats.DmgMod += set.Dmg
			stats.BowHitMod += set.BowHit
			stats.BowDmgMod += set.BowDmg
			stats.AddSP += set.SP
		}
	}
	return stats
}

// ==================== 輔助函式 ====================

// canClassUse 檢查職業是否可使用物品。
func canClassUse(classType int16, info *data.ItemInfo) bool {
	if !info.UseRoyal && !info.UseKnight && !info.UseElf && !info.UseMage &&
		!info.UseDarkElf && !info.UseDragonKnight && !info.UseIllusionist {
		return true
	}
	switch classType {
	case 0:
		return info.UseRoyal
	case 1:
		return info.UseKnight
	case 2:
		return info.UseElf
	case 3:
		return info.UseMage
	case 4:
		return info.UseDarkElf
	case 5:
		return info.UseDragonKnight
	case 6:
		return info.UseIllusionist
	}
	return false
}

// checkLevelRestriction 檢查等級限制。
func checkLevelRestriction(sess *net.Session, playerLevel int16, info *data.ItemInfo) bool {
	if info.MinLevel > 0 && int(playerLevel) < info.MinLevel {
		handler.SendServerMessageArgs(sess, 318, fmt.Sprintf("%d", info.MinLevel))
		return false
	}
	if info.MaxLevel > 0 && int(playerLevel) > info.MaxLevel {
		// Java：S_PacketBox(MSG_LEVEL_OVER, max)。
		handler.SendLevelOver(sess, info.MaxLevel)
		return false
	}
	return true
}

func (s *EquipSystem) restoreHasteItemStateOnInit(player *world.PlayerInfo) {
	count := s.countEquippedHasteItems(player)
	player.HasteItemEquipped = count
	if count > 0 {
		player.MoveSpeed = 1
		player.HasteTicks = 0
	}
}

func (s *EquipSystem) removeWeaponDependentBuffsOnUnequip(player *world.PlayerInfo) {
	if player.HasBuff(91) {
		handler.RemoveBuffAndRevert(player, 91, s.deps)
	}
}

func (s *EquipSystem) countEquippedHasteItems(player *world.PlayerInfo) int {
	if s.deps == nil || s.deps.Items == nil {
		return 0
	}
	count := 0
	for i := world.EquipSlot(1); i < world.SlotMax; i++ {
		item := player.Equip.Get(i)
		if item == nil {
			continue
		}
		info := s.deps.Items.Get(item.ItemID)
		if info != nil && info.HasteItem {
			count++
		}
	}
	return count
}

func (s *EquipSystem) applyHasteItemOnEquip(sess *net.Session, player *world.PlayerInfo) {
	player.HasteItemEquipped++
	for _, skillID := range []int32{29, 76, 152, 43, 54, skillStatusHaste} {
		handler.RemoveBuffAndRevert(player, skillID, s.deps)
	}
	player.MoveSpeed = 1
	player.HasteTicks = 0
	s.sendHasteItemSpeedToAll(sess, player, 1, 0xffff)
}

func (s *EquipSystem) applyHasteItemOnUnequip(sess *net.Session, player *world.PlayerInfo) {
	if player.HasteItemEquipped > 0 {
		player.HasteItemEquipped--
	}
	if player.HasteItemEquipped > 0 {
		return
	}
	player.MoveSpeed = 0
	player.HasteTicks = 0
	s.sendHasteItemSpeedToAll(sess, player, 0, 0)
}

func (s *EquipSystem) sendHasteItemSpeedToAll(sess *net.Session, player *world.PlayerInfo, speedType byte, duration uint16) {
	if sess == nil {
		sess = player.Session
	}
	if sess != nil {
		sendSpeedPacket(sess, player.CharID, speedType, duration)
	}
	if s.deps == nil || s.deps.World == nil {
		return
	}
	nearby := s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, player.SessionID, player.ShowID)
	for _, other := range nearby {
		if other.CharID != player.CharID {
			sendSpeedPacket(other.Session, player.CharID, speedType, 0)
		}
	}
}

// ==================== 裝備封包建構 ====================

// sendItemNameUpdate 發送 S_CHANGE_ITEM_DESC (opcode 100) — 更新物品顯示名稱。
func sendItemNameUpdate(sess *net.Session, item *world.InvItem, itemInfo *data.ItemInfo) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CHANGE_ITEM_DESC)
	w.WriteD(item.ObjectID)
	w.WriteS(handler.BuildViewName(item, itemInfo))
	sess.Send(w.Bytes())
}

// sendEquipSlotUpdate 發送 S_EquipmentSlot — 單次穿脫動作。
func sendEquipSlotUpdate(sess *net.Session, itemObjID int32, slot world.EquipSlot, equipped bool) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CHARSYNACK)
	w.WriteC(0x42)
	w.WriteD(itemObjID)
	w.WriteC(world.EquipClientIndex(slot))
	if equipped {
		w.WriteC(1)
	} else {
		w.WriteC(0)
	}
	sess.Send(w.Bytes())
}

// sendEquipSlotList 發送完整裝備欄位列表（登入時用）。
// 使用 Java S_EquipmentWindow 格式（type 0x42）逐件發送。
func sendEquipSlotList(sess *net.Session, player *world.PlayerInfo) {
	for i := world.EquipSlot(1); i < world.SlotMax; i++ {
		item := player.Equip.Get(i)
		if item != nil {
			sendEquipSlotUpdate(sess, item.ObjectID, i, true)
		}
	}
}

// controlRingAbilityType 回傳控制戒指對應的 S_Ability 能力類型（0 表示非控制戒指）。
// Java ref: L1EquipmentSlot.java — 1=傳送控制戒指(20288)、2=變形控制戒指(20281)、5=召喚控制戒指(20284)。
func controlRingAbilityType(itemID int32) byte {
	switch itemID {
	case 20288, 120288:
		return 1
	case 20281, 120281:
		return 2
	case 20284, 120284:
		return 5
	default:
		return 0
	}
}

// hasControlRingAbility 檢查角色目前是否仍裝備任一枚對應能力類型的控制戒指。
func hasControlRingAbility(player *world.PlayerInfo, abilityType byte) bool {
	for i := world.EquipSlot(1); i < world.SlotMax; i++ {
		if item := player.Equip.Get(i); item != nil && controlRingAbilityType(item.ItemID) == abilityType {
			return true
		}
	}
	return false
}

// sendAbility 發送 S_Ability (opcode 36) — 切換客戶端控制戒指能力開關。
// Java ref: S_Ability.java — [C opcode=36][C type][C 0/1][C 0][H 0]。
func sendAbility(sess *net.Session, abilityType byte, equipped bool) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ABILITY)
	w.WriteC(abilityType)
	if equipped {
		w.WriteC(0x01)
	} else {
		w.WriteC(0x00)
	}
	w.WriteC(0x00)
	w.WriteH(0x0000)
	sess.Send(w.Bytes())
}

// sendServerMessageS 發送帶 $xxx 參數的伺服器訊息。
func sendServerMessageS(sess *net.Session, msgID uint16, args ...string) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_MESSAGE_CODE)
	w.WriteH(msgID)
	w.WriteC(byte(len(args)))
	for _, arg := range args {
		w.WriteS(arg)
	}
	sess.Send(w.Bytes())
}

// broadcastVisualUpdate 廣播玩家視覺更新到自己 + 附近玩家。
func (s *EquipSystem) broadcastVisualUpdate(sess *net.Session, player *world.PlayerInfo) {
	nearby := s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID)
	for _, viewer := range nearby {
		sendCharVisualUpdate(viewer.Session, player)
	}
	sendCharVisualUpdate(sess, player)
}

// sendCharVisualUpdate 發送 S_CHANGE_DESC (opcode 119) — 角色視覺更新。
func sendCharVisualUpdate(viewer *net.Session, player *world.PlayerInfo) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CHANGE_DESC)
	w.WriteD(player.CharID)
	w.WriteC(player.CurrentWeapon)
	w.WriteC(0xff)
	w.WriteC(0xff)
	viewer.Send(w.Bytes())
}

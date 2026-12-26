package system

// pet_mgr.go — 寵物生命週期系統（召喚/收回/解放/死亡/經驗/指令）。
// 業務邏輯由 handler/pet.go 抽出，handler 只負責解封包 + 委派。

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// PetSystem 實作 handler.PetLifecycleManager。
type PetSystem struct {
	deps *handler.Deps
}

// NewPetSystem 建立 PetSystem。
func NewPetSystem(deps *handler.Deps) *PetSystem {
	return &PetSystem{deps: deps}
}

// UsePetCollar 使用寵物項圈召喚寵物，或收回已召喚的寵物（切換行為）。
// 叫出寵物要用掉一個寵物召喚笛（l1j-tw C_ItemUSe 項圈段）；向寵物保管所領取則不用。
func (s *PetSystem) UsePetCollar(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem) {
	pet := s.deps.World.GetPetByItemObjID(invItem.ObjectID)
	if pet != nil {
		if pet.OwnerCharID == player.CharID {
			s.CollectPet(pet, player)
		}
		return
	}
	flute := player.Inv.FindByItemID(petFlute)
	if flute == nil {
		handler.SendServerMessage(sess, 79) // 沒有任何事情發生
		return
	}
	if s.summonPet(sess, player, invItem) {
		consumePlayerItem(sess, player, flute, 1)
	}
}

// petCharisma 回傳還能分配給寵物的魅力：加上職業加成，扣掉已經帶著的寵物與召喚獸。
// Java: C_ItemUSe.withdrawPet — 精靈 +12、騎士沒有加成、其他職業 +6。
func (s *PetSystem) petCharisma(player *world.PlayerInfo) int {
	charisma := int(player.Cha) - s.CalcUsedPetCost(player.CharID)
	switch player.ClassType {
	case 1: // 騎士
		return charisma
	case 2: // 精靈
		return charisma + 12
	default:
		return charisma + 6
	}
}

// summonPet 從項圈叫出寵物，回報是否成功。
func (s *PetSystem) summonPet(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem) bool {
	ws := s.deps.World

	// 不能帶寵物的地圖也不能領出寵物（Java: C_ItemUSe.withdrawPet）
	if !handler.MapTakesPets(player.MapID, s.deps) {
		handler.SendServerMessage(sess, 563) // 你無法在這個地方使用
		return false
	}
	if s.petCharisma(player) < 6 {
		handler.SendServerMessage(sess, 489) // 你無法一次控制那麼多寵物。
		return false
	}

	// 從 DB 載入寵物
	if s.deps.PetRepo == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	petRow, err := s.deps.PetRepo.LoadByItemObjID(ctx, invItem.ObjectID)
	if err != nil || petRow == nil {
		return false
	}

	// 查詢 NPC 模板
	tmpl := s.deps.Npcs.Get(petRow.NpcID)
	if tmpl == nil {
		return false
	}

	// 查詢寵物類型（升級資訊）
	petType := s.deps.PetTypes.Get(petRow.NpcID)

	// 主人附近隨機生成位置（±2 格）
	spawnX := player.X + int32(world.RandInt(5)) - 2
	spawnY := player.Y + int32(world.RandInt(5)) - 2

	// 計算 MaxHP/MaxMP：使用 DB 值，回退到模板值
	maxHP := petRow.MaxHP
	if maxHP <= 0 {
		maxHP = petRow.HP
	}
	if maxHP <= 0 {
		maxHP = tmpl.HP
	}
	maxMP := petRow.MaxMP
	if maxMP <= 0 {
		maxMP = petRow.MP
	}
	if maxMP <= 0 {
		maxMP = tmpl.MP
	}

	// 死亡恢復：重新召喚的寵物總是滿血（Java 行為）
	hp := petRow.HP
	mp := petRow.MP
	if hp <= 0 {
		hp = maxHP
	}
	if mp <= 0 {
		mp = maxMP
	}

	pet := &world.PetInfo{
		ID:          world.NextNpcID(),
		OwnerCharID: player.CharID,
		ItemObjID:   invItem.ObjectID,
		Name:        petRow.Name,
		Level:       petRow.Level,
		HP:          hp,
		MaxHP:       maxHP,
		MP:          mp,
		MaxMP:       maxMP,
		Exp:         petRow.Exp,
		Lawful:      petRow.Lawful,
		X:           spawnX,
		Y:           spawnY,
		MapID:       player.MapID,
		ShowID:      player.ShowID,
		Heading:     player.Heading,
		Status:      world.PetStatusRest,
	}
	pet.UseTemplate(tmpl, s.deps.SprTable)

	// 註冊到世界
	ws.AddPet(pet)

	// 廣播外觀給附近玩家
	nearby := companionViewersAt(ws, pet.X, pet.Y, pet.MapID, pet.ShowID)
	for _, viewer := range nearby {
		isOwner := viewer.CharID == player.CharID
		handler.SendPetPack(viewer.Session, pet, isOwner, player.Name)
	}

	// 發送寵物控制面板給主人
	handler.SendPetCtrlMenu(sess, pet, true)
	handler.SendPetHpMeter(sess, pet.ID, pet.HP, pet.MaxHP)

	// 廣播寵物等級訊息
	if petType != nil {
		msgID := petType.LevelUpMsgID(int(pet.Level))
		if msgID > 0 {
			broadcastNpcChat(ws, pet.ID, pet.X, pet.Y, pet.MapID, pet.ShowID, fmt.Sprintf("$%d", msgID))
		}
	}
	return true
}

// HandlePetAction 處理寵物控制指令。
func (s *PetSystem) HandlePetAction(sess *net.Session, player *world.PlayerInfo, pet *world.PetInfo, action string) {
	switch action {
	case "aggressive":
		s.changePetStatus(player, pet, world.PetStatusAggressive)
	case "defensive":
		s.changePetStatus(player, pet, world.PetStatusDefensive)
	case "stay":
		s.changePetStatus(player, pet, world.PetStatusRest)
		pet.AggroTarget = 0
	case "extend":
		s.changePetStatus(player, pet, world.PetStatusExtend)
	case "alert":
		if s.changePetStatus(player, pet, world.PetStatusAlert) {
			pet.HomeX = pet.X
			pet.HomeY = pet.Y
		}
	case "dismiss":
		s.DismissPet(pet, player)
	case "attackchr":
		handler.SendSelectTarget(sess, pet.ID)
	case "getitem":
		s.collectPetItems(sess, player, pet)
	case "changename":
		player.TempID = pet.ID // 暫存寵物 ID，C_Attr mode 325 回應時使用
		handler.SendYesNoDialog(sess, 325, pet.Name)
	}
}

const (
	msgPetLevelUp    = 320 // %0 升級了。
	msgNameDecided   = 326 // 一旦你已決定就不能再變更。
	msgNameTaken     = 327 // 同樣的名稱已經存在。
	petNameMaxLength = 16
)

// HandlePetNameChange 處理寵物改名：只能改一次，不能和別的寵物同名（Java: C_Attr.renamePet）。
func (s *PetSystem) HandlePetNameChange(sess *net.Session, player *world.PlayerInfo, petID int32, newName string) {
	pet := s.deps.World.GetPet(petID)
	if pet == nil || pet.OwnerCharID != player.CharID {
		return
	}
	newName = strings.TrimSpace(newName)
	if newName == "" || utf8.RuneCountInString(newName) > petNameMaxLength {
		return
	}
	if s.petNameTaken(newName) {
		handler.SendServerMessage(sess, msgNameTaken)
		return
	}
	if !s.hasDefaultName(pet) {
		handler.SendServerMessage(sess, msgNameDecided)
		return
	}
	pet.Name = newName
	pet.Dirty = true

	// 重新廣播更新後的外觀
	nearby := companionViewersAt(s.deps.World, pet.X, pet.Y, pet.MapID, pet.ShowID)
	for _, viewer := range nearby {
		isOwner := viewer.CharID == player.CharID
		handler.SendPetPack(viewer.Session, pet, isOwner, player.Name)
	}
}

// hasDefaultName 回報寵物是不是還沒取過名字。
func (s *PetSystem) hasDefaultName(pet *world.PetInfo) bool {
	tmpl, petType := s.deps.Npcs.Get(pet.NpcID), s.deps.PetTypes.Get(pet.NpcID)
	return tmpl != nil && strings.EqualFold(pet.Name, tmpl.Name) || petType != nil && strings.EqualFold(pet.Name, petType.Name)
}

// petNameTaken 回報有沒有寵物叫這個名字，包括還沒存檔的；查不到資料庫時當成有，免得重複。
func (s *PetSystem) petNameTaken(name string) (taken bool) {
	s.deps.World.AllPets(func(p *world.PetInfo) { taken = taken || strings.EqualFold(p.Name, name) })
	if taken || s.deps.PetRepo == nil {
		return taken
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	taken, err := s.deps.PetRepo.NameExists(ctx, name)
	if err != nil {
		s.deps.Log.Error("查詢寵物名稱失敗", zap.Error(err))
		return true
	}
	return taken
}

// changePetStatus 變更寵物 AI 狀態（含等級檢查）。
func (s *PetSystem) changePetStatus(player *world.PlayerInfo, pet *world.PetInfo, newStatus world.PetStatus) bool {
	if player.Level < pet.Level {
		petType := s.deps.PetTypes.Get(pet.NpcID)
		if petType != nil && petType.DefyMsgID > 0 {
			broadcastNpcChat(s.deps.World, pet.ID, pet.X, pet.Y, pet.MapID, pet.ShowID,
				fmt.Sprintf("$%d", petType.DefyMsgID))
		}
		return false
	}
	pet.Status = newStatus
	return true
}

// DismissPet 解放寵物（轉為野生 NPC、刪除 DB、移除項圈）。
func (s *PetSystem) DismissPet(pet *world.PetInfo, player *world.PlayerInfo) {
	ws := s.deps.World
	s.collectPetItems(player.Session, player, pet)

	// 從世界移除
	ws.RemovePet(pet.ID)

	// 廣播移除
	nearby := companionViewersAt(ws, pet.X, pet.Y, pet.MapID, pet.ShowID)
	for _, viewer := range nearby {
		handler.SendRemoveObject(viewer.Session, pet.ID)
	}

	// 關閉寵物控制面板
	handler.SendPetCtrlMenu(player.Session, pet, false)

	// 在寵物位置生成野生 NPC
	tmpl := s.deps.Npcs.Get(pet.NpcID)
	if tmpl != nil {
		npc := world.NewNpc(tmpl, pet.X, pet.Y, pet.MapID, 0, s.deps.SprTable)
		npc.ShowID = pet.ShowID
		npc.Level = pet.Level
		npc.HP, npc.MaxHP = pet.HP, pet.MaxHP
		npc.MP, npc.MaxMP = pet.MP, pet.MaxMP
		npc.Pacify()
		ws.AddNpc(npc)
		for _, viewer := range nearby {
			handler.SendNpcPack(viewer.Session, npc)
		}
	}

	// 從 DB 刪除寵物
	if s.deps.PetRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		s.deps.PetRepo.Delete(ctx, pet.ItemObjID)
		cancel()
	}

	// 從背包移除項圈
	collarItem := player.Inv.FindByObjectID(pet.ItemObjID)
	if collarItem != nil {
		player.Inv.RemoveItem(pet.ItemObjID, 0)
		handler.SendRemoveInventoryItem(player.Session, pet.ItemObjID)
	}
}

// CollectPet 收回寵物至項圈（儲存 DB、從世界移除）。
func (s *PetSystem) CollectPet(pet *world.PetInfo, player *world.PlayerInfo) {
	ws := s.deps.World
	s.collectPetItems(player.Session, player, pet)

	// 儲存到 DB
	if s.deps.PetRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		s.deps.PetRepo.Save(ctx, &persist.PetRow{
			ItemObjID: pet.ItemObjID,
			ObjID:     pet.ID,
			NpcID:     pet.NpcID,
			Name:      pet.Name,
			Level:     pet.Level,
			HP:        pet.HP,
			MaxHP:     pet.MaxHP,
			MP:        pet.MP,
			MaxMP:     pet.MaxMP,
			Exp:       pet.Exp,
			Lawful:    pet.Lawful,
		})
		cancel()
	}

	// 從世界移除
	ws.RemovePet(pet.ID)

	// 廣播移除
	nearby := companionViewersAt(ws, pet.X, pet.Y, pet.MapID, pet.ShowID)
	for _, viewer := range nearby {
		handler.SendRemoveObject(viewer.Session, pet.ID)
	}

	// 關閉寵物控制面板
	handler.SendPetCtrlMenu(player.Session, pet, false)
}

// PetDie 處理寵物死亡：-5% 經驗懲罰、死亡動畫、釋放格子。
func (s *PetSystem) PetDie(pet *world.PetInfo) {
	ws := s.deps.World

	pet.Dead = true
	pet.HP = 0
	pet.AggroTarget = 0
	pet.Statuses, pet.WeaponBroken = nil, false

	// -5% 經驗懲罰
	penalty := pet.Exp / 20
	pet.Exp -= penalty
	if pet.Exp < 0 {
		pet.Exp = 0
	}
	pet.Dirty = true

	// 釋放格子（死亡寵物不阻擋移動）
	ws.PetDied(pet)

	// 廣播死亡動畫
	nearby := companionViewersAt(ws, pet.X, pet.Y, pet.MapID, pet.ShowID)
	for _, viewer := range nearby {
		handler.SendActionGfx(viewer.Session, pet.ID, 8) // ACTION_Die = 8
	}
}

// AddPetExp 增加寵物經驗值並處理升級。
func (s *PetSystem) AddPetExp(pet *world.PetInfo, expGain int32) {
	if expGain <= 0 || s.deps.Scripting == nil {
		return
	}
	pet.Exp += expGain

	before := pet.Level
	maxLevel := int16(50) // Java: 寵物最高 50 級
	for {
		nextLevelExp := int32(s.deps.Scripting.ExpForLevel(int(pet.Level) + 1))
		if pet.Exp < nextLevelExp || pet.Level >= maxLevel {
			break
		}
		pet.Level++
		petType := s.deps.PetTypes.Get(pet.NpcID)
		if petType != nil {
			hpGain := petType.HPUpMin + world.RandInt(petType.HPUpMax-petType.HPUpMin+1)
			mpGain := petType.MPUpMin + world.RandInt(petType.MPUpMax-petType.MPUpMin+1)
			pet.MaxHP += int32(hpGain)
			pet.MaxMP += int32(mpGain)
		}
		pet.HP = pet.MaxHP
		pet.MP = pet.MaxMP
	}
	pet.Dirty = true
	if owner := s.deps.World.GetByCharID(pet.OwnerCharID); owner != nil && pet.Level > before {
		handler.SendServerMessageArgs(owner.Session, msgPetLevelUp, pet.Name)
	}
}

// PetExpPercent 計算寵物經驗百分比（0-100）。
func (s *PetSystem) PetExpPercent(pet *world.PetInfo) int {
	if s.deps.Scripting == nil {
		return 0
	}
	expForCurrent := s.deps.Scripting.ExpForLevel(int(pet.Level))
	expForNext := s.deps.Scripting.ExpForLevel(int(pet.Level) + 1)
	if expForNext <= expForCurrent {
		return 100
	}
	pct := 100 * (int(pet.Exp) - expForCurrent) / (expForNext - expForCurrent)
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return pct
}

// CalcUsedPetCost 計算玩家已使用的寵物/召喚獸 CHA 消耗。
func (s *PetSystem) CalcUsedPetCost(charID int32) int {
	ws := s.deps.World
	cost := 0
	// 寵物：每隻消耗 6 CHA
	for _, pet := range ws.GetPetsByOwner(charID) {
		_ = pet
		cost += 6
	}
	// 召喚獸：使用實際 PetCost（指環召喚獸有不同消耗 8-50）
	for _, sum := range ws.GetSummonsByOwner(charID) {
		if sum.NoPetCost {
			continue
		}
		c := sum.PetCost
		if c <= 0 {
			c = 6
		}
		cost += c
	}
	return cost
}

// collectPetItems 收回寵物身上所有物品到主人背包。
func (s *PetSystem) collectPetItems(sess *net.Session, player *world.PlayerInfo, pet *world.PetInfo) {
	if len(pet.Items) == 0 {
		return
	}
	// 先脫下裝備，把能力加成收回
	if pet.WeaponObjID != 0 {
		s.unequipPetWeapon(pet)
	}
	if pet.ArmorObjID != 0 {
		s.unequipPetArmor(pet)
	}
	for _, item := range s.deps.World.ReturnPetItems(player, pet) {
		var info *data.ItemInfo
		if s.deps.Items != nil {
			info = s.deps.Items.Get(item.ItemID)
		}
		if info != nil {
			item.Name, item.InvGfx, item.Weight = info.Name, info.InvGfx, info.Weight
		}
		handler.SendAddItem(sess, item, info)
	}
	handler.SendPetInventory(sess, pet)
}

// broadcastNpcChat 向附近玩家廣播 NPC 對話。
func broadcastNpcChat(ws *world.State, npcID int32, x, y int32, mapID int16, showID int32, msg string) {
	nearby := companionViewersAt(ws, x, y, mapID, showID)
	for _, viewer := range nearby {
		handler.SendNpcChatPacket(viewer.Session, npcID, msg)
	}
}

// ========================================================================
//  寵物給予 / 馴服 / 進化
// ========================================================================

// GiveToPet 處理給予寵物物品。
// Java 流程：tradeItem → onGetItem（藥水自動使用 / 消化計時器）→ 進化 / 裝備。
// Go 簡化：消耗玩家物品 → 對應效果（進化 > 裝備 > 治療藥水 > 加速藥水 > 一般物品消化）。
func (s *PetSystem) GiveToPet(sess *net.Session, player *world.PlayerInfo, pet *world.PetInfo, invItem *world.InvItem) {
	petType := s.deps.PetTypes.Get(pet.NpcID)
	if petType == nil {
		return
	}

	// 檢查是否為進化物品
	if petType.CanEvolve() && invItem.ItemID == petType.EvolvItemID {
		s.evolvePet(sess, player, pet, invItem)
		return
	}

	// 檢查是否為寵物裝備
	if s.deps.PetItems != nil {
		petItemInfo := s.deps.PetItems.Get(invItem.ItemID)
		if petItemInfo != nil {
			if !petType.CanEquip {
				return
			}
			if petNoEquipNpcIDs[pet.NpcID] {
				return
			}

			// 從玩家背包轉移到寵物（裝備不可堆疊，直接移除）
			player.Inv.RemoveItem(invItem.ObjectID, 1)
			handler.SendRemoveInventoryItem(sess, invItem.ObjectID)

			pet.Items = append(pet.Items, &world.PetInvItem{
				ItemID:   invItem.ItemID,
				ObjectID: invItem.ObjectID,
				Name:     invItem.Name,
				GfxID:    invItem.InvGfx,
				Count:    1,
				Equipped: false,
				IsWeapon: petItemInfo.IsWeapon(),
				Bless:    invItem.Bless,
				Origin:   invItem,
			})
			handler.SendPetInventory(sess, pet)
			return
		}
	}

	// ── 以下為 Java onGetItem 行為：藥水自動使用 / 食物消化 ──

	// 治療藥水 — 消耗後回復寵物 HP（Java: L1NpcInstance.useItem USEITEM_HEAL）
	if heal, ok := petHealPotions[invItem.ItemID]; ok {
		if pet.HP >= pet.MaxHP {
			return // 滿血不消耗
		}
		consumePlayerItem(sess, player, invItem, 1)
		pet.HP += heal.healHP
		if pet.HP > pet.MaxHP {
			pet.HP = pet.MaxHP
		}
		pet.Dirty = true
		// 廣播治療特效音效 + 更新主人的 HP 條
		effectData := handler.BuildSkillEffect(pet.ID, heal.effectGfx)
		handler.BroadcastToVisiblePlayers(s.deps.World, pet.X, pet.Y, pet.MapID, 0, pet.ShowID, effectData)
		handler.SendPetHpMeter(sess, pet.ID, pet.HP, pet.MaxHP)
		return
	}

	// 加速藥水 — 消耗後給予寵物加速效果（Java: L1NpcInstance.useItem USEITEM_HASTE）
	if dur, ok := petHastePotions[invItem.ItemID]; ok {
		if pet.SpeedState() == world.NpcSpeedHaste {
			return // 已有加速效果，不重複使用
		}
		consumePlayerItem(sess, player, invItem, 1)
		// 廣播加速封包 + 音效（Java: S_SkillHaste + S_SkillSound(191)）
		setNpcSpeed(petBody(pet), world.StatusHastePotion, dur, companionViewersAt(s.deps.World, pet.X, pet.Y, pet.MapID, pet.ShowID))
		effectData := handler.BuildSkillEffect(pet.ID, 191) // 加速音效
		handler.BroadcastToVisiblePlayers(s.deps.World, pet.X, pet.Y, pet.MapID, 0, pet.ShowID, effectData)
		return
	}

	// 一般物品（食物等）— 消耗（寵物吃掉）。
	// Java: 物品轉移到寵物背包後由 digestItem 計時器自動消化。
	// Go 簡化：直接從玩家背包消耗，不需要轉移到寵物背包。
	consumePlayerItem(sess, player, invItem, 1)
}

// petHealPotion 治療藥水效果定義（Java: L1NpcInstance.useItem USEITEM_HEAL）。
type petHealPotion struct {
	healHP    int32 // 回復量
	effectGfx int32 // 特效 GFX ID
}

// petHealPotions 寵物可使用的治療藥水列表（Java: L1NpcInstance.useItem switch case）。
var petHealPotions = map[int32]petHealPotion{
	40012: {80, 197}, // 終極體力恢復劑（白水）
	40011: {50, 194}, // 強力體力恢復劑（橙水）
	40010: {20, 189}, // 體力恢復劑（紅水）
	40021: {80, 197}, // 濃縮終極體力恢復劑
	40020: {50, 194}, // 濃縮強力體力恢復劑
	40019: {20, 189}, // 濃縮體力恢復劑
	40024: {54, 197}, // 古代終極體力恢復劑
	40023: {48, 194}, // 古代強力體力恢復劑
	40022: {16, 189}, // 古代體力恢復劑
}

// petHastePotions 寵物可使用的加速藥水列表（value = 持續秒數）。
// Java: L1NpcInstance.useItem USEITEM_HASTE。
var petHastePotions = map[int32]int{
	140018: 2100, // 受祝福的加速藥水（35 分鐘）
	40018:  1800, // 加速藥水（30 分鐘）
	140013: 350,  // 受祝福的綠色藥水（約 5.8 分鐘）
	40013:  300,  // 綠色藥水（5 分鐘）
}

// consumePlayerItem 從玩家背包消耗指定數量的物品，並發送對應的 UI 更新封包。
// 可堆疊物品扣減數量；不可堆疊或數量歸零則移除整個格子。
func consumePlayerItem(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, count int32) {
	removed := player.Inv.RemoveItem(invItem.ObjectID, count)
	if removed {
		handler.SendRemoveInventoryItem(sess, invItem.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, invItem)
	}
}

// petNoEquipNpcIDs 不能裝備物品的寵物 NPC ID（Java 硬編碼列表）。
var petNoEquipNpcIDs = map[int32]bool{
	45034: true, 45039: true, 45040: true, 45042: true,
	45043: true, 45044: true, 45046: true, 45047: true,
	45048: true, 45049: true, 45053: true, 45054: true,
	45313: true, 46042: true, 45711: true, 46044: true,
}

// TameNpc 處理馴服野生 NPC 為寵物。
// Java: C_GiveItem.tamePet() — HP < 1/3、CHA 職業加成、divisor 機制、馴服後立即生成。
func (s *PetSystem) TameNpc(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo) {
	ws := s.deps.World

	tmpl := s.deps.Npcs.Get(npc.NpcID)
	if tmpl == nil || !tmpl.Tameable {
		handler.SendServerMessage(sess, 324) // 馴養失敗
		return
	}

	// Java: NPC 血量必須低於 1/3 才能馴服
	if npc.HP > npc.MaxHP/3 {
		handler.SendServerMessage(sess, 324)
		return
	}

	// 特殊案例：Tiger Man (45313) 即使血量低於 1/3 也只有 1/16 機率
	if npc.NpcID == 45313 {
		if world.RandInt(16) != 15 {
			handler.SendServerMessage(sess, 324)
			return
		}
	}

	// CHA 檢查（Java: C_GiveItem.tamePet 第 279-297 行）
	charisma := s.petCharisma(player)

	// Java: 特殊寵物 divisor=12（需要雙倍 CHA），一般寵物 divisor=6
	divisor := 6
	if npc.NpcID == 45313 || npc.NpcID == 45710 || // 虎男、真虎男
		npc.NpcID == 45711 || npc.NpcID == 45712 { // 高麗幼犬、高麗犬
		divisor = 12
	}

	if charisma/divisor <= 0 {
		handler.SendServerMessage(sess, 489) // 你無法一次控制那麼多寵物
		return
	}

	// 背包空間檢查
	if player.Inv.Size() >= 180 {
		handler.SendServerMessage(sess, 263) // 背包已滿
		return
	}

	// 移除野生 NPC
	nearby := companionViewersAt(ws, npc.X, npc.Y, npc.MapID, npc.ShowID)
	s.takeWildNpc(npc)
	for _, viewer := range nearby {
		handler.SendRemoveObject(viewer.Session, npc.ID)
	}

	// 在玩家背包建立項圈物品
	collarInfo := s.givePetCollarItem(sess, player, petCollarNormal)
	if collarInfo == nil {
		s.deps.Log.Error("馴服寵物時建立項圈失敗", zap.String("角色", player.Name), zap.Int32("npc", npc.NpcID))
		return
	}
	s.deps.Log.Debug("馴服寵物", zap.String("角色", player.Name), zap.Int32("npc", npc.NpcID), zap.Int32("項圈", collarInfo.ObjectID))

	// 寵物名稱 + 類型
	petType := s.deps.PetTypes.Get(npc.NpcID)
	petName := npc.Name
	if petType != nil && petType.Name != "" {
		petName = petType.Name
	}

	// 儲存寵物到 DB
	if s.deps.PetRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		s.deps.PetRepo.Save(ctx, &persist.PetRow{
			ItemObjID: collarInfo.ObjectID,
			NpcID:     npc.NpcID,
			Name:      petName,
			Level:     npc.Level,
			HP:        npc.MaxHP,
			MaxHP:     npc.MaxHP,
			MP:        npc.MaxMP,
			MaxMP:     npc.MaxMP,
			Exp:       750, // Java 預設馴服初始經驗
			Lawful:    0,
		})
		cancel()
	}

	// Java: 馴服後寵物立即生成在世界中（L1PetInstance 建構函式）
	spawnX := npc.X
	spawnY := npc.Y
	pet := &world.PetInfo{
		ID:          world.NextNpcID(),
		OwnerCharID: player.CharID,
		ItemObjID:   collarInfo.ObjectID,
		Name:        petName,
		Level:       npc.Level,
		HP:          npc.MaxHP,
		MaxHP:       npc.MaxHP,
		MP:          npc.MaxMP,
		MaxMP:       npc.MaxMP,
		Exp:         750,
		Lawful:      0,
		X:           spawnX,
		Y:           spawnY,
		MapID:       player.MapID,
		ShowID:      player.ShowID,
		Heading:     player.Heading,
		Status:      world.PetStatusRest,
	}
	pet.UseTemplate(tmpl, s.deps.SprTable)

	// 註冊到世界
	ws.AddPet(pet)

	// 廣播外觀給附近玩家（重新查詢 nearby，因為 NPC 已移除可能有變化）
	nearbyAfter := companionViewersAt(ws, pet.X, pet.Y, pet.MapID, pet.ShowID)
	for _, viewer := range nearbyAfter {
		isOwner := viewer.CharID == player.CharID
		handler.SendPetPack(viewer.Session, pet, isOwner, player.Name)
	}

	// 發送寵物控制面板和 HP 條給主人
	handler.SendPetCtrlMenu(sess, pet, true)
	handler.SendPetHpMeter(sess, pet.ID, pet.HP, pet.MaxHP)
}

// Pet collar item IDs（與 handler/pet.go 相同常數，供馴服/進化使用）。
const (
	petCollarNormal int32 = 40314
	petCollarHigher int32 = 40316
	petFlute        int32 = 41160 // 寵物召喚笛
)

func (s *PetSystem) givePetCollarItem(sess *net.Session, player *world.PlayerInfo, itemID int32) *world.InvItem {
	if s.deps.ItemCreate != nil {
		item, ok := s.deps.ItemCreate.GiveItem(sess, player, itemID, 1)
		if !ok {
			return nil
		}
		return item
	}
	if s.deps.Items == nil {
		return nil
	}
	collarTmpl := s.deps.Items.Get(itemID)
	if collarTmpl == nil {
		return nil
	}
	item := player.Inv.AddItem(itemID, 1, collarTmpl.Name, collarTmpl.InvGfx, collarTmpl.Weight, false, 0)
	handler.SendAddItem(sess, item)
	return item
}

// victoryFruit 是勝利果實，任何等級都能進化。
const victoryFruit int32 = 41310

// evolvePet 處理寵物進化。
func (s *PetSystem) evolvePet(sess *net.Session, player *world.PlayerInfo, pet *world.PetInfo, invItem *world.InvItem) {
	ws := s.deps.World

	// 要 30 級才能進化；勝利果實不看等級（l1j-tw C_GiveItem）
	if pet.Level < 30 && invItem.ItemID != victoryFruit {
		return
	}

	petType := s.deps.PetTypes.Get(pet.NpcID)
	if petType == nil || !petType.CanEvolve() {
		return
	}

	// 查詢新 NPC 模板
	newTmpl := s.deps.Npcs.Get(petType.EvolvNpcID)
	if newTmpl == nil {
		return
	}

	// 消耗進化物品
	consumePlayerItem(sess, player, invItem, 1)

	// 移除舊項圈
	oldCollarItem := player.Inv.FindByObjectID(pet.ItemObjID)
	if oldCollarItem != nil {
		player.Inv.RemoveItem(pet.ItemObjID, 0)
		handler.SendRemoveInventoryItem(sess, pet.ItemObjID)
	}

	// 建立高級項圈
	newCollar := s.givePetCollarItem(sess, player, petCollarHigher)
	if newCollar == nil {
		return
	}

	// 刪除舊 DB 記錄
	if s.deps.PetRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		s.deps.PetRepo.Delete(ctx, pet.ItemObjID)
		cancel()
	}

	// 廣播移除舊外觀
	nearby := companionViewersAt(ws, pet.X, pet.Y, pet.MapID, pet.ShowID)
	for _, viewer := range nearby {
		handler.SendRemoveObject(viewer.Session, pet.ID)
	}

	// 脫下所有寵物裝備（進化後屬性改變）
	if pet.WeaponObjID != 0 {
		s.unequipPetWeapon(pet)
	}
	if pet.ArmorObjID != 0 {
		s.unequipPetArmor(pet)
	}

	// 變換寵物屬性 — Java: maxHP/2, maxMP/2, level=1, exp=0
	pet.MaxHP = pet.MaxHP / 2
	if pet.MaxHP < 1 {
		pet.MaxHP = 1
	}
	pet.MaxMP = pet.MaxMP / 2
	pet.HP = pet.MaxHP
	pet.MP = pet.MaxMP
	pet.Level = 1
	pet.Exp = 0
	pet.ItemObjID = newCollar.ObjectID
	if s.hasDefaultName(pet) { // 沒取過名字的換成新的種類，之後才能取名
		pet.Name = newTmpl.Name
	}
	pet.UseTemplate(newTmpl, s.deps.SprTable)
	pet.Dirty = true

	// 儲存新 DB 記錄
	if s.deps.PetRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		s.deps.PetRepo.Save(ctx, &persist.PetRow{
			ItemObjID: newCollar.ObjectID,
			NpcID:     pet.NpcID,
			Name:      pet.Name,
			Level:     pet.Level,
			HP:        pet.HP,
			MaxHP:     pet.MaxHP,
			MP:        pet.MP,
			MaxMP:     pet.MaxMP,
			Exp:       pet.Exp,
			Lawful:    pet.Lawful,
		})
		cancel()
	}

	// 廣播新外觀 + 進化特效
	nearby = companionViewersAt(ws, pet.X, pet.Y, pet.MapID, pet.ShowID)
	for _, viewer := range nearby {
		isOwner := viewer.CharID == player.CharID
		handler.SendPetPack(viewer.Session, pet, isOwner, player.Name)
		handler.SendCompanionEffect(viewer.Session, pet.ID, 2127) // 升級光效
	}

	// 重新整理寵物控制面板
	handler.SendPetCtrlMenu(sess, pet, true)
	handler.SendPetHpMeter(sess, pet.ID, pet.HP, pet.MaxHP)
}

// ========================================================================
//  寵物裝備穿脫
// ========================================================================

// UsePetItem 處理寵物裝備穿脫（業務邏輯從 handler/pet_inventory.go 搬入）。
func (s *PetSystem) UsePetItem(sess *net.Session, pet *world.PetInfo, listNo int) {
	// 檢查此寵物類型是否可裝備物品
	if petNoEquipNpcIDs[pet.NpcID] {
		handler.SendPetInventory(sess, pet)
		return
	}
	petType := s.deps.PetTypes.Get(pet.NpcID)
	if petType != nil && !petType.CanEquip {
		handler.SendPetInventory(sess, pet)
		return
	}

	// 查詢物品索引
	if listNo < 0 || listNo >= len(pet.Items) {
		handler.SendPetInventory(sess, pet)
		return
	}
	item := pet.Items[listNo]

	// 切換裝備/脫下
	if item.IsWeapon {
		if item.Equipped {
			s.unequipPetWeapon(pet)
		} else {
			s.equipPetWeapon(pet, item)
		}
	} else {
		if item.Equipped {
			s.unequipPetArmor(pet)
		} else {
			s.equipPetArmor(pet, item)
		}
	}

	// 發送裝備更新 + 重新整理背包
	var equipMode byte
	if item.IsWeapon {
		equipMode = 1
	}
	var equipStatus byte
	if item.Equipped {
		equipStatus = 1
	}
	handler.SendPetEquipUpdate(sess, pet, equipMode, equipStatus)
	handler.SendPetInventory(sess, pet)
}

// equipPetWeapon 裝備寵物武器（牙齒），套用屬性加成。
func (s *PetSystem) equipPetWeapon(pet *world.PetInfo, item *world.PetInvItem) {
	if s.deps.PetItems == nil {
		return
	}
	info := s.deps.PetItems.Get(item.ItemID)
	if info == nil {
		return
	}

	// 先脫下現有武器
	if pet.WeaponObjID != 0 {
		s.unequipPetWeapon(pet)
	}

	pet.WeaponObjID = item.ObjectID
	item.Equipped = true

	pet.HitByWeapon = info.Hit
	pet.DamageByWeapon = info.Dmg

	pet.AddStr += info.AddStr
	pet.AddCon += info.AddCon
	pet.AddDex += info.AddDex
	pet.AddInt += info.AddInt
	pet.AddWis += info.AddWis
	pet.AddHP += info.AddHP
	pet.AddMP += info.AddMP
	pet.AddSP += info.AddSP
	pet.MDef += info.MDef
}

// unequipPetWeapon 脫下寵物武器，還原屬性加成。
func (s *PetSystem) unequipPetWeapon(pet *world.PetInfo) {
	if pet.WeaponObjID == 0 {
		return
	}

	var equippedItem *world.PetInvItem
	for _, it := range pet.Items {
		if it.ObjectID == pet.WeaponObjID && it.Equipped {
			equippedItem = it
			break
		}
	}

	if equippedItem != nil && s.deps.PetItems != nil {
		info := s.deps.PetItems.Get(equippedItem.ItemID)
		if info != nil {
			pet.AddStr -= info.AddStr
			pet.AddCon -= info.AddCon
			pet.AddDex -= info.AddDex
			pet.AddInt -= info.AddInt
			pet.AddWis -= info.AddWis
			pet.AddHP -= info.AddHP
			pet.AddMP -= info.AddMP
			pet.AddSP -= info.AddSP
			pet.MDef -= info.MDef
		}
		equippedItem.Equipped = false
	}

	pet.HitByWeapon = 0
	pet.DamageByWeapon = 0
	pet.WeaponObjID = 0
}

// equipPetArmor 裝備寵物防具，套用 AC 和屬性加成。
func (s *PetSystem) equipPetArmor(pet *world.PetInfo, item *world.PetInvItem) {
	if s.deps.PetItems == nil {
		return
	}
	info := s.deps.PetItems.Get(item.ItemID)
	if info == nil {
		return
	}

	// 先脫下現有防具
	if pet.ArmorObjID != 0 {
		s.unequipPetArmor(pet)
	}

	pet.ArmorObjID = item.ObjectID
	item.Equipped = true

	pet.AC += int16(info.AC)

	pet.AddStr += info.AddStr
	pet.AddCon += info.AddCon
	pet.AddDex += info.AddDex
	pet.AddInt += info.AddInt
	pet.AddWis += info.AddWis
	pet.AddHP += info.AddHP
	pet.AddMP += info.AddMP
	pet.AddSP += info.AddSP
	pet.MDef += info.MDef
}

// unequipPetArmor 脫下寵物防具，還原 AC 和屬性加成。
func (s *PetSystem) unequipPetArmor(pet *world.PetInfo) {
	if pet.ArmorObjID == 0 {
		return
	}

	var equippedItem *world.PetInvItem
	for _, it := range pet.Items {
		if it.ObjectID == pet.ArmorObjID && it.Equipped {
			equippedItem = it
			break
		}
	}

	if equippedItem != nil && s.deps.PetItems != nil {
		info := s.deps.PetItems.Get(equippedItem.ItemID)
		if info != nil {
			pet.AC -= int16(info.AC)
			pet.AddStr -= info.AddStr
			pet.AddCon -= info.AddCon
			pet.AddDex -= info.AddDex
			pet.AddInt -= info.AddInt
			pet.AddWis -= info.AddWis
			pet.AddHP -= info.AddHP
			pet.AddMP -= info.AddMP
			pet.AddSP -= info.AddSP
			pet.MDef -= info.MDef
		}
		equippedItem.Equipped = false
	}

	pet.ArmorObjID = 0
}

// takeWildNpc 讓被馴服的野生 NPC 離場；有重生設定的照死亡流程排重生（Java: deleteMe → onDecay），
// 否則每馴服一次地圖上就永久少一隻怪。
func (s *PetSystem) takeWildNpc(npc *world.NpcInfo) {
	if npc.RespawnDelay <= 0 {
		if s.deps.MapData != nil {
			s.deps.MapData.SetImpassable(npc.MapID, npc.X, npc.Y, false)
		}
		dropHeldItems(s.deps, npc)
		s.deps.World.RemoveNpc(npc.ID)
		return
	}
	hideNpc(s.deps, npc)
	npc.ScheduleRespawn()
}

// buyPet 給玩家一隻指定等級的寵物，寵物收在新的項圈裡（Java: PetTable.buyNewPet）。
func buyPet(deps *handler.Deps, sess *net.Session, player *world.PlayerInfo, npcID int32, level int16) {
	petType := deps.PetTypes.Get(npcID)
	if petType == nil {
		deps.Log.Error("要購買的寵物種類不存在", zap.Int32("npcID", npcID))
		return
	}
	collar, ok := deps.ItemCreate.GiveItem(sess, player, petCollarNormal, 1)
	if !ok {
		return
	}
	hp, mp := (petType.HPUpMin+petType.HPUpMax)/2, (petType.MPUpMin+petType.MPUpMax)/2
	for range level - 1 {
		hp += world.RandInt(petType.HPUpMax-petType.HPUpMin) + petType.HPUpMin + 1
		mp += world.RandInt(petType.MPUpMax-petType.MPUpMin) + petType.MPUpMin + 1
	}
	if deps.PetRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		err := deps.PetRepo.Save(ctx, &persist.PetRow{
			ItemObjID: collar.ObjectID, NpcID: npcID, Name: petType.Name, Level: level,
			HP: int32(hp), MaxHP: int32(hp), MP: int32(mp), MaxMP: int32(mp),
			Exp: int32(deps.Scripting.ExpForLevel(int(level))),
		})
		if err != nil {
			deps.Log.Error("寵物資料寫入失敗", zap.Int32("charID", player.CharID), zap.Error(err))
		}
	}
	handler.SendServerMessageArgs(sess, 403, itemName(deps, petCollarNormal)) // 獲得 %0
}

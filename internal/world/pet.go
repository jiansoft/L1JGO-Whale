package world

import "slices"

// PetStatus represents the AI behavior mode of a pet.
// Values must match Java L1PetInstance exactly (3.80C client expects these).
type PetStatus int

const (
	PetStatusAggressive PetStatus = 1 // 攻擊態勢 — actively attack enemies
	PetStatusDefensive  PetStatus = 2 // 防禦態勢 — counterattack only
	PetStatusRest       PetStatus = 3 // 休憩 — stay in place, no combat
	PetStatusExtend     PetStatus = 4 // 散開 — move away from master
	PetStatusAlert      PetStatus = 5 // 警戒 — guard position, attack nearby
	PetStatusDismiss    PetStatus = 6 // 解散 — liberate (convert to wild NPC)
	PetStatusWhistle    PetStatus = 7 // 召回 — move to master, then rest
)

// PetInvItem represents an equipment item held by a pet.
type PetInvItem struct {
	ItemID   int32
	ObjectID int32 // same as InvItem.ObjectID (for packet reference)
	Name     string
	GfxID    int32
	Count    int32
	Equipped bool
	IsWeapon bool // true = tooth/weapon, false = armor
	Bless    byte
	Origin   *InvItem // 交給寵物前的道具實例；歸還與存檔時沿用，保留強化值等欄位
}

// InvItem 回傳放回主人背包用的道具。
func (it *PetInvItem) InvItem() *InvItem {
	if it.Origin != nil {
		return it.Origin
	}
	return &InvItem{
		ObjectID: it.ObjectID, ItemID: it.ItemID, Name: it.Name, InvGfx: it.GfxID,
		Count: it.Count, Bless: it.Bless, Identified: true,
	}
}

// ReturnPetItems 把寵物身上的道具全部放回主人背包並回傳這些道具。
// 寵物身上的道具只存在記憶體，寵物離開世界前一定要呼叫。
// 不受背包格數限制：寧可暫時超過上限，也不可讓道具消失。
func (s *State) ReturnPetItems(owner *PlayerInfo, pet *PetInfo) []*InvItem {
	if len(pet.Items) == 0 {
		return nil
	}
	returned := make([]*InvItem, 0, len(pet.Items))
	for _, it := range pet.Items {
		returned = append(returned, it.InvItem())
	}
	owner.Inv.Items = append(owner.Inv.Items, returned...)
	pet.Items = nil
	pet.WeaponObjID, pet.ArmorObjID = 0, 0
	owner.Dirty = true
	return returned
}

// InventoryForSave 回傳存檔用的背包內容：把寵物身上的道具與放上交易視窗（已從背包扣除）的道具
// 一併算入主人背包，伺服器重啟或異常中止後才不會遺失。
func (s *State) InventoryForSave(p *PlayerInfo) *Inventory {
	held := slices.Clone(p.TradeItems)
	for _, pet := range s.GetPetsByOwner(p.CharID) {
		for _, it := range pet.Items {
			held = append(held, it.InvItem())
		}
	}
	if len(held) == 0 {
		return p.Inv
	}
	return &Inventory{Items: slices.Concat(p.Inv.Items, held)}
}

// PetInfo holds in-memory data for a pet currently spawned in-world.
// Accessed only from the game loop goroutine — no locks needed.
type PetInfo struct {
	ID          int32 // NPC-range object ID for packets (allocated from NPC ID space)
	OwnerCharID int32 // CharID of the player who owns this pet
	ItemObjID   int32 // Amulet item ObjectID — primary key linking to DB
	NpcID       int32 // Current NPC template ID (changes on evolution)
	Name        string
	Level       int16
	HP          int32
	MaxHP       int32
	MP          int32
	MaxMP       int32
	Exp         int32
	Lawful      int32
	Food        int16 // 飽食度 0～100；0 的時候只會休息，不聽命令
	FoodTimer   int   // 幾個 tick 之後又餓一點；0 = 沒有在計時

	// Appearance (from NPC template)
	GfxID  int32
	NameID string // client string table key (e.g. "$1554")

	X       int32
	Y       int32
	MapID   int16
	ShowID  int32
	Heading int16

	Status PetStatus // current AI behavior mode

	// Combat stats (base from NPC template)
	AC       int16
	STR      int16
	DEX      int16
	CON      int16
	MR       int16
	AtkSpeed int16 // attack animation speed (ms, 0 = default)
	MoveSpd  int16 // 走一格的毫秒數，0 = 預設
	Ranged   int16 // attack range (1 = melee, >1 = ranged)

	BaseLevel       int16 // 模板的等級；寵物的傷害骰看這個，不看目前等級
	DamageReduction int32 // 每次受到的物理傷害固定減少的點數
	HPRegen         NpcRegen
	MPRegen         NpcRegen

	// Equipment bonuses (added on top of base stats)
	HitByWeapon    int // hit modifier from equipped weapon
	DamageByWeapon int // damage modifier from equipped weapon
	AddStr         int
	AddCon         int
	AddDex         int
	AddInt         int
	AddWis         int
	AddHP          int // max HP bonus from equipment
	AddMP          int // max MP bonus from equipment
	AddSP          int
	MDef           int

	// Pet inventory (equipment items given by master; max ~2)
	Items []*PetInvItem

	// Equipped pet items (object IDs; 0 = none)
	WeaponObjID int32
	ArmorObjID  int32

	// AI state (same pattern as SummonInfo)
	AggroTarget int32 // 正在打的對象：怪物、玩家、別人的寵物或召喚獸的 ID（0 = 無）
	AggroPetID  int32 // 寵物比賽：目標寵物的 object ID（0 = 無）
	AttackTimer int   // ticks until next attack (cooldown)
	MoveTimer   int   // ticks until next move towards target
	HomeX       int32 // alert mode anchor position
	HomeY       int32

	Statuses     map[int32]int // 身上的狀態：技能編號 → 剩餘 ticks
	WeaponBroken bool          // 中了壞物術，物理傷害減半，直到魔法相消術解除

	Dead  bool
	Dirty bool // needs persistence
}

const (
	PetFoodNew  = 50  // 剛馴服、剛買來的寵物的飽食度
	PetFoodFull = 100 // 吃到這裡就吃不下了

	petFoodStart = 5    // 領出來 1 秒後開始餓
	petFoodEvery = 1000 // 每 200 秒餓一次
	petFoodStep  = 2
)

// StartHunger 讓寵物從現在開始計算飽食度（l1j-tw L1PetInstance.startFoodTimer）。
func (p *PetInfo) StartHunger() { p.FoodTimer = petFoodStart }

// TickHunger 每個 tick 呼叫一次，回報是不是剛好餓到不聽話；飽食度是 0 時，每次到時間都會回報。
func (p *PetInfo) TickHunger() bool {
	if p.FoodTimer == 0 {
		return false
	}
	if p.FoodTimer--; p.FoodTimer > 0 {
		return false
	}
	p.FoodTimer = petFoodEvery
	p.Food = max(p.Food-petFoodStep, 0)
	p.Dirty = true
	return p.Food == 0
}

// Eat 餵寵物，最多吃 count 個營養是 nutrition 的食物，吃飽就停；回傳實際吃了幾個。
func (p *PetInfo) Eat(nutrition int16, count int32) (eaten int32) {
	for ; nutrition > 0 && eaten < count && p.Food < PetFoodFull; eaten++ {
		p.Food = min(p.Food+nutrition, PetFoodFull)
	}
	p.Dirty = p.Dirty || eaten > 0
	return eaten
}

// --- State pet management ---

// AddPet registers a pet in the world. It occupies a tile and is visible via NPC AOI.
func (s *State) AddPet(pet *PetInfo) {
	if s.pets == nil {
		s.pets = make(map[int32]*PetInfo)
	}
	s.pets[pet.ID] = pet
	s.npcAoi.Add(pet.ID, pet.X, pet.Y, pet.MapID)
	s.entity.Occupy(pet.MapID, pet.X, pet.Y, pet.ID)
}

// RemovePet removes a pet from the world and frees its tile.
func (s *State) RemovePet(petID int32) *PetInfo {
	if s.pets == nil {
		return nil
	}
	pet, ok := s.pets[petID]
	if !ok {
		return nil
	}
	s.npcAoi.Remove(pet.ID, pet.X, pet.Y, pet.MapID)
	s.entity.Vacate(pet.MapID, pet.X, pet.Y, pet.ID)
	delete(s.pets, petID)
	return pet
}

// GetPet returns a pet by its object ID, or nil if not found.
func (s *State) GetPet(petID int32) *PetInfo {
	if s.pets == nil {
		return nil
	}
	return s.pets[petID]
}

// GetPetsByOwner returns all pets belonging to a player.
func (s *State) GetPetsByOwner(charID int32) []*PetInfo {
	var result []*PetInfo
	for _, pet := range s.pets {
		if pet.OwnerCharID == charID {
			result = append(result, pet)
		}
	}
	return result
}

// GetPetByItemObjID returns a pet by its amulet item object ID, or nil if not spawned.
func (s *State) GetPetByItemObjID(itemObjID int32) *PetInfo {
	for _, pet := range s.pets {
		if pet.ItemObjID == itemObjID {
			return pet
		}
	}
	return nil
}

// UpdatePetPosition moves a pet and updates AOI + entity grids.
func (s *State) UpdatePetPosition(petID int32, newX, newY int32, heading int16) {
	pet := s.pets[petID]
	if pet == nil {
		return
	}
	oldX, oldY := pet.X, pet.Y
	pet.X = newX
	pet.Y = newY
	pet.Heading = heading
	s.npcAoi.Move(petID, oldX, oldY, pet.MapID, newX, newY, pet.MapID)
	s.entity.Move(pet.MapID, oldX, oldY, newX, newY, petID)
}

// TeleportPet moves a pet to a new location (possibly different map).
// Updates AOI grid + entity grid for cross-map movement.
func (s *State) TeleportPet(petID int32, newX, newY int32, newMapID, heading int16) {
	pet := s.pets[petID]
	if pet == nil {
		return
	}
	oldX, oldY, oldMap := pet.X, pet.Y, pet.MapID
	s.npcAoi.Remove(petID, oldX, oldY, oldMap)
	s.entity.Vacate(oldMap, oldX, oldY, petID)
	pet.X = newX
	pet.Y = newY
	pet.MapID = newMapID
	pet.Heading = heading
	s.npcAoi.Add(petID, newX, newY, newMapID)
	s.entity.Occupy(newMapID, newX, newY, petID)
}

// PetDied releases the tile occupied by a dead pet (keeps pet in world for collection).
func (s *State) PetDied(pet *PetInfo) {
	s.entity.Vacate(pet.MapID, pet.X, pet.Y, pet.ID)
}

// PetRevive re-occupies the tile for a revived pet.
func (s *State) PetRevive(pet *PetInfo) {
	s.entity.Occupy(pet.MapID, pet.X, pet.Y, pet.ID)
}

// PetCount returns total pet count in-world.
func (s *State) PetCount() int {
	return len(s.pets)
}

// AllPets iterates all in-world pets.
func (s *State) AllPets(fn func(*PetInfo)) {
	for _, pet := range s.pets {
		fn(pet)
	}
}

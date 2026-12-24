package system

import (
	"fmt"
	"math/rand"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// ItemUseSystem 處理物品使用邏輯（消耗品、衝裝、鑑定、技能書、傳送卷軸、掉落系統）。
type ItemUseSystem struct {
	deps *handler.Deps
}

// plainFoods 是沒有設定飽食度但可以吃的食物：巧克力、復活蛋。
var plainFoods = map[int32]bool{40063: true, 40073: true}

// floatingEyeMeat 是漂浮之眼的肉。
const floatingEyeMeat int32 = 40057

// NewItemUseSystem 建立 ItemUseSystem。
func NewItemUseSystem(deps *handler.Deps) *ItemUseSystem {
	return &ItemUseSystem{deps: deps}
}

const dragonEyeBuffDurationSec = 600

type dragonEyeItemEffect struct {
	skillID int32
	gfxID   int32
}

var dragonEyeItems = map[int32]dragonEyeItemEffect{
	47017: {skillID: 6684, gfxID: 7671}, // 地龍之魔眼
	47018: {skillID: 6685, gfxID: 7672}, // 水龍之魔眼
	47019: {skillID: 6686, gfxID: 7673}, // 風龍之魔眼
	47020: {skillID: 6683, gfxID: 7674}, // 火龍之魔眼
	47021: {skillID: 6688, gfxID: 7675}, // 誕生之魔眼
	47022: {skillID: 6689, gfxID: 7676}, // 形象之魔眼
	47023: {skillID: 6687, gfxID: 7678}, // 生命之魔眼
}

func applyPlayerPotionHealingModifiersLikeJava(player *world.PlayerInfo, heal int32) int32 {
	if player == nil || heal == 0 {
		return heal
	}
	if player.HasBuff(skillPolluteWater) {
		heal >>= 1
	}
	if player.HasBuff(mobSkillPolluteWater) {
		heal >>= 1
	}
	if player.HasBuff(mobSkillPotionTurnToDamage) {
		heal *= -1
	}
	return heal
}

func isPlayerItemUseBlocked(sess *net.Session, player *world.PlayerInfo) bool {
	if player.Paralyzed || player.Sleeped {
		handler.SendParalysis(sess, handler.TeleportUnlock)
		return true
	}
	return false
}

func (s *ItemUseSystem) itemUseViewers(player *world.PlayerInfo, excludeSession uint64) []*world.PlayerInfo {
	if s == nil || s.deps == nil || s.deps.World == nil || player == nil {
		return nil
	}
	return s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, excludeSession, player.ShowID)
}

func (s *ItemUseSystem) itemUseLineOfSightBlockedLikeJava(player *world.PlayerInfo, x, y int32) bool {
	if s == nil || s.deps == nil || s.deps.MapData == nil || player == nil {
		return false
	}
	return !s.deps.MapData.HasLineOfSight(player.MapID, player.X, player.Y, x, y)
}

// ---------- 消耗品使用（藥水、食物） ----------

// UseConsumable 處理消耗品使用。回傳 true 表示物品已被消耗。
// 藥水效果定義在 Lua (scripts/item/potions.lua)。
func (s *ItemUseSystem) UseConsumable(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, itemInfo *data.ItemInfo) bool {
	if isPlayerItemUseBlocked(sess, player) {
		return false
	}

	if s.useDragonEye(sess, player, invItem, itemInfo) {
		return true
	}

	consumed := false

	pot := s.deps.Scripting.GetPotionEffect(int(invItem.ItemID))
	if pot != nil {
		// DECAY_POTION check (Java: skill 71) — 封鎖所有可飲用藥水。
		// Message 698: "喉嚨灼熱，無法喝東西"
		if player.HasBuff(handler.SkillDecayPotion) {
			handler.SendServerMessage(sess, 698)
			return false
		}

		switch pot.Type {
		case "heal":
			// Java ref: Potion.UseHeallingPotion — 總是消耗、總是播放音效/訊息。
			// 高斯隨機 ±20%: healHp *= (gaussian/5 + 1)
			if pot.Amount > 0 {
				healAmt := int32(float64(pot.Amount) * (rand.NormFloat64()/5.0 + 1.0))
				if healAmt < 1 {
					healAmt = 1
				}
				// Java UserAddHp：173/4012 讓回復量減半，4011 讓治療轉為傷害。
				healAmt = applyPlayerPotionHealingModifiersLikeJava(player, healAmt)
				applyPlayerHealDeltaLikeJava(s.deps, player, healAmt)
				gfx := int32(pot.GfxID)
				if gfx == 0 {
					gfx = 189 // 預設小藍光
				}
				s.BroadcastEffect(sess, player, gfx)
				if healAmt > 0 {
					handler.SendServerMessage(sess, 77) // "你覺得舒服多了"
				}
				consumed = true
			}

		case "mana":
			// Java ref: Potion.UseMpPotion — 總是消耗、總是播放音效/訊息。
			if pot.Amount > 0 {
				mpAmt := pot.Amount
				if pot.Range > 0 {
					mpAmt = pot.Amount + rand.Intn(pot.Range)
				}
				if player.MP < player.MaxMP {
					player.MP += int32(mpAmt)
					if player.MP > player.MaxMP {
						player.MP = player.MaxMP
					}
					sendMpUpdate(sess, player)
				}
				s.BroadcastEffect(sess, player, 190)
				handler.SendServerMessage(sess, 338) // "你的 魔力 漸漸恢復"
				consumed = true
			}

		case "haste":
			if pot.Duration > 0 {
				s.ApplyHaste(sess, player, pot.Duration, int32(pot.GfxID))
				consumed = true
			}

		case "brave":
			// 職業限制來自 Lua: "knight","elf","crown","notDKIL","DKIL"
			if pot.Duration > 0 {
				braveType := byte(pot.BraveType)
				classOK := checkBraveClassRestrict(player.ClassType, pot.ClassRestrict)
				if classOK {
					s.applyBrave(sess, player, pot.Duration, braveType, int32(pot.GfxID))
				} else {
					handler.SendServerMessage(sess, 79) // "沒有任何事情發生"
				}
				consumed = true // 無論職業是否匹配都消耗
			}

		case "wisdom":
			// Java: 慎重藥水僅限法師使用。
			if pot.Duration > 0 {
				if player.ClassType == 3 { // Wizard only
					s.applyWisdom(sess, player, pot.Duration, int16(pot.SP), int32(pot.GfxID))
					consumed = true
				} else {
					handler.SendServerMessage(sess, 79) // "沒有任何事情發生"
					// 不消耗（匹配 Java 行為）
				}
			}

		case "blue_potion":
			if pot.Duration > 0 {
				s.applyBluePotion(sess, player, pot.Duration, int32(pot.GfxID))
				consumed = true
			}

		case "eva_breath":
			// Java: Potion.useBlessOfEva — 持續時間疊加，上限 7200 秒。
			if pot.Duration > 0 {
				s.applyEvaBreath(sess, player, pot.Duration, int32(pot.GfxID))
				consumed = true
			}

		case "third_speed":
			// Java: Potion.ThirdSpeed — STATUS_THIRD_SPEED (1027)
			if pot.Duration > 0 {
				s.applyThirdSpeed(sess, player, pot.Duration, int32(pot.GfxID))
				consumed = true
			}

		case "blind":
			// Java: Potion.useBlindPotion — 自我施加 CURSE_BLIND。
			if pot.Duration > 0 {
				s.applyBlindPotion(sess, player, pot.Duration)
				consumed = true
			}

		case "cure_poison":
			// Java C_ItemUSe：pc.curePoison()。毒由 PoisonType 計時管理；原本誤移除技能 35（高級治癒術）。
			CurePoison(player, s.deps)
			consumed = true
			gfx := int32(pot.GfxID)
			if gfx == 0 {
				gfx = 192
			}
			s.BroadcastEffect(sess, player, gfx)
		}
	} else if invItem.ItemID == revivalPotionID {
		consumed = s.useRevivalPotion(sess, player)
	} else if elixirStat := elixirStatField(invItem.ItemID); elixirStat != nil {
		// 萬能藥（40033-40038）：永久 +1 對應屬性（Java: PanaceaStr/Con/Dex/Int/Wis/Cha）
		consumed = s.useElixir(sess, player, invItem.ItemID, elixirStat(player))
	} else if itemInfo.FoodVolume > 0 || plainFoods[invItem.ItemID] {
		dish, isDish := dishEffect(invItem.ItemID)
		if isDish && slotOf(dish.SkillID) == soupSlot && player.Food < soupMinFood {
			handler.SendServerMessageArgs(sess, 74, invItem.Name) // %0 無法使用
			return false
		}
		// Java: foodvolume1 = item.getFoodVolume() / 10; if <= 0 then 5
		addFood := int16(itemInfo.FoodVolume / 10)
		if addFood <= 0 {
			addFood = 5
		}
		maxFood := int16(s.deps.Config.Gameplay.MaxFoodSatiety)
		if player.Food >= maxFood {
			handler.SendFoodUpdate(sess, player.Food)
		} else {
			player.Food += addFood
			if player.Food > maxFood {
				player.Food = maxFood
			}
			// 飽食度達 225 時記錄生存吶喊計時（Java: set_h_time）
			if player.Food >= 225 {
				player.FoodFullTime = time.Now().Unix()
			}
			handler.SendFoodUpdate(sess, player.Food)
			player.Dirty = true
		}
		if invItem.ItemID == floatingEyeMeat && !player.HasBuff(skillStatusFloatingEye) {
			player.AddBuff(&world.ActiveBuff{SkillID: skillStatusFloatingEye}) // 看得穿黑色藥水，效果沒有時限
		}
		if isDish {
			s.eatDish(sess, player, dish)
		}
		consumed = true
	} else {
		handler.SendServerMessageArgs(sess, 74, invItem.Name) // %0 無法使用
	}

	if consumed {
		removed := player.Inv.RemoveItem(invItem.ObjectID, 1)
		if removed {
			handler.SendRemoveInventoryItem(sess, invItem.ObjectID)
		} else {
			handler.SendItemCountUpdate(sess, invItem)
		}
		handler.SendWeightUpdate(sess, player)
	}
	return consumed
}

func (s *ItemUseSystem) useDragonEye(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, itemInfo *data.ItemInfo) bool {
	if player == nil || invItem == nil {
		return false
	}
	eff, ok := dragonEyeItems[invItem.ItemID]
	if !ok {
		return false
	}

	now := time.Now()
	if itemInfo != nil && itemInfo.DelayEffect > 0 && invItem.LastUsedAt > 0 {
		waitSec := int64(itemInfo.DelayEffect) - (now.Unix() - invItem.LastUsedAt)
		if waitSec > 0 {
			sendItemDelayEffectMessage(sess, invItem.Name, waitSec)
			return false
		}
	}

	skill := data.SkillInfo{SkillID: eff.skillID, BuffDuration: dragonEyeBuffDurationSec}
	if s.deps != nil && s.deps.Skills != nil {
		if base := s.deps.Skills.Get(eff.skillID); base != nil {
			skill = *base
			if skill.BuffDuration <= 0 {
				skill.BuffDuration = dragonEyeBuffDurationSec
			}
		}
	}

	skillSys := &SkillSystem{deps: s.deps}
	skillSys.applyBuffEffect(player, &skill)
	s.BroadcastEffect(sess, player, eff.gfxID)
	invItem.LastUsedAt = now.Unix()
	player.Dirty = true
	return true
}

func sendItemDelayEffectMessage(sess *net.Session, itemName string, waitSec int64) {
	if sess == nil {
		return
	}
	if itemName == "" {
		itemName = "item"
	}
	if waitSec > 60 {
		handler.SendServerMessageArgs(sess, 1139, fmt.Sprintf("%s %d", itemName, waitSec/60))
		return
	}
	handler.SendSystemMessage(sess, fmt.Sprintf("%s %d秒後可以使用。", itemName, waitSec))
}

// UseResurrectionScroll 處理復活卷軸。Java: Scroll_Resurrection / Reactivating_Reel。
// 封包額外欄位為目標物件 ID；有效死亡目標會先消耗卷軸，再依目標類型處理。
func (s *ItemUseSystem) UseResurrectionScroll(sess *net.Session, player *world.PlayerInfo, scroll *world.InvItem, targetObjID int32) bool {
	if player == nil || scroll == nil || targetObjID == 0 {
		return false
	}
	if targetObjID == player.CharID {
		return false
	}

	if target := s.deps.World.GetByCharID(targetObjID); target != nil {
		if !target.Dead {
			return false
		}
		s.consumeUsedItem(sess, player, scroll)
		if s.deps.World.IsPlayerAt(target.X, target.Y, target.MapID, target.SessionID) {
			handler.SendServerMessage(sess, 592)
			return true
		}
		if s.deps.MapData != nil {
			if mi := s.deps.MapData.GetInfo(player.MapID); mi != nil && !mi.Resurrection {
				return true
			}
		}
		target.PendingResCaster = player.CharID
		target.PendingResGres = false // 卷軸不能找回經驗
		if scroll.Bless != 0 {
			target.PendingResSkill = 61
			handler.SendYesNoDialog(target.Session, 321)
		} else {
			target.PendingResSkill = 75
			handler.SendYesNoDialog(target.Session, 322)
		}
		return true
	}

	skillSys := &SkillSystem{deps: s.deps}
	if pet := s.deps.World.GetPet(targetObjID); pet != nil {
		if !pet.Dead {
			return false
		}
		s.consumeUsedItem(sess, player, scroll)
		skill := &data.SkillInfo{SkillID: 61}
		if skillSys.resurrectPetWithHP(sess, player, skill, pet, pet.MaxHP/4) {
			return true
		}
		return true
	}
	if npc := s.deps.World.GetNpc(targetObjID); npc != nil {
		if !npc.Dead {
			return false
		}
		s.consumeUsedItem(sess, player, scroll)
		_ = skillSys.resurrectNpcWithHP(npc, npc.MaxHP/4)
		return true
	}
	return false
}

// UseDissolution 處理溶解劑。Java: Dissolution.execute / ResolventTable。
func (s *ItemUseSystem) UseDissolution(sess *net.Session, player *world.PlayerInfo, resolvent *world.InvItem, targetObjID int32) bool {
	return s.UseDissolutionWithRoll(sess, player, resolvent, targetObjID, rand.Intn(100)+1)
}

// UseDissolutionWithRoll 以指定 roll 執行溶解，供測試確認 yiwei 機率邊界。
func (s *ItemUseSystem) UseDissolutionWithRoll(sess *net.Session, player *world.PlayerInfo, resolvent *world.InvItem, targetObjID int32, roll int) bool {
	if player == nil || player.Inv == nil || resolvent == nil {
		handler.SendServerMessage(sess, 79) // 沒有任何事情發生。
		return false
	}
	target := player.Inv.FindByObjectID(targetObjID)
	if target == nil {
		return false
	}

	targetInfo := s.deps.Items.Get(target.ItemID)
	if targetInfo == nil {
		return false
	}

	if targetInfo.Category == data.CategoryWeapon || targetInfo.Category == data.CategoryArmor {
		if target.EnchantLvl != 0 || target.Equipped {
			handler.SendServerMessage(sess, 1161) // 無法溶解。
			return false
		}
	}

	crystalCount := calcDissolutionCrystalCount(s.deps.Resolvents.CrystalCount(target.ItemID), roll)
	if crystalCount == 0 {
		handler.SendServerMessage(sess, 1161) // 無法溶解。
		return false
	}

	const crystalItemID int32 = 41246
	crystalInfo := s.deps.Items.Get(crystalItemID)
	if s.deps.ItemCreate != nil {
		if _, ok := s.deps.ItemCreate.GiveItem(sess, player, crystalItemID, crystalCount); !ok {
			return false
		}
	} else if crystalInfo != nil {
		existing := player.Inv.FindByItemID(crystalItemID)
		wasExisting := existing != nil && crystalInfo.Stackable
		crystal := player.Inv.AddItem(crystalItemID, crystalCount, crystalInfo.Name,
			crystalInfo.InvGfx, crystalInfo.Weight, crystalInfo.Stackable, byte(crystalInfo.Bless))
		crystal.UseType = crystalInfo.UseTypeID
		crystal.Identified = true
		if wasExisting {
			handler.SendItemCountUpdate(sess, crystal)
		} else {
			handler.SendAddItem(sess, crystal, crystalInfo)
		}
	}

	targetRemoved := player.Inv.RemoveItem(target.ObjectID, 1)
	if targetRemoved {
		handler.SendRemoveInventoryItem(sess, target.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, target)
	}

	resolventRemoved := player.Inv.RemoveItem(resolvent.ObjectID, 1)
	if resolventRemoved {
		handler.SendRemoveInventoryItem(sess, resolvent.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, resolvent)
	}
	handler.SendWeightUpdate(sess, player)
	player.Dirty = true
	return true
}

func calcDissolutionCrystalCount(base int32, roll int) int32 {
	if base <= 0 {
		return 0
	}
	if roll <= 50 {
		return base
	}
	if roll <= 90 {
		return base * 3 / 2
	}
	return base * 2
}

// UseWhetstone 處理磨刀石修復耐久。
// Java ref: item_etcitem.Hone — 目標不存在不消耗；目標存在但無效則送 79 並消耗。
func (s *ItemUseSystem) UseWhetstone(sess *net.Session, player *world.PlayerInfo, stone *world.InvItem, targetObjID int32) bool {
	if player == nil || player.Inv == nil || stone == nil {
		return false
	}
	target := player.Inv.FindByObjectID(targetObjID)
	if target == nil {
		return false
	}

	targetInfo := s.deps.Items.Get(target.ItemID)
	if targetInfo != nil && targetInfo.Category != data.CategoryEtcItem && target.Durability > 0 {
		target.Durability--
		if target.Durability < 0 {
			target.Durability = 0
		}
		syncEquippedFlagFromSlots(player, target)
		handler.SendItemStatusUpdate(sess, target, targetInfo)
		if target.Durability == 0 {
			handler.SendServerMessageArgs(sess, 464, itemLogName(target))
		} else {
			handler.SendServerMessageArgs(sess, 463, itemLogName(target))
		}
	} else {
		handler.SendServerMessage(sess, 79)
	}

	s.consumeUsedItem(sess, player, stone)
	player.Dirty = true
	return true
}

func (s *ItemUseSystem) consumeUsedItem(sess *net.Session, player *world.PlayerInfo, item *world.InvItem) {
	if player == nil || player.Inv == nil || item == nil {
		return
	}
	removed := player.Inv.RemoveItem(item.ObjectID, 1)
	if removed {
		handler.SendRemoveInventoryItem(sess, item.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, item)
	}
	handler.SendWeightUpdate(sess, player)
}

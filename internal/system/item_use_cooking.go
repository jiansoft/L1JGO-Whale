package system

import (
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

const (
	dishSeconds = 900
	dishesPerLv = 8 // 每一級八種，最後一種是湯
	soupDish    = dishesPerLv - 1
	soupMinFood = 225 // 吃飽了才能喝湯

	itemWonderDrug int32 = 49315 // 象牙塔妙藥

	specialDishReduction = 5 // 「特別的」料理少受的傷害，湯另外計算
)

// dishLevels 是三個等級的料理：普通與「特別的」各八種，道具編號連續，狀態編號也連續
// （l1j-tw L1Cooking：COOKING_1_0_N 起，每級先八個普通、再八個特別的）。
var dishLevels = [...]struct {
	normal, special int32 // 第一種料理的道具編號
	skill           int32 // 第一種普通料理的狀態編號
	effects         [dishesPerLv]world.ActiveBuff
}{
	{41277, 41285, handler.SkillCookingFirst, [dishesPerLv]world.ActiveBuff{
		{DeltaFireRes: 10, DeltaWaterRes: 10, DeltaWindRes: 10, DeltaEarthRes: 10},
		{DeltaMaxHP: 30},
		{DeltaMPR: 3},
		{DeltaAC: -1},
		{DeltaMaxMP: 20},
		{DeltaHPR: 3},
		{DeltaMR: 5},
		soupDish: {}, // 經驗 +1%，見 dishExpRate
	}},
	{49049, 49057, handler.SkillCookingFirst + 2*dishesPerLv, [dishesPerLv]world.ActiveBuff{
		{DeltaHitMod: 1, DeltaDmgMod: 1},
		{DeltaMaxHP: 30, DeltaMaxMP: 30},
		{DeltaAC: -2},
		{DeltaBowHit: 1, DeltaBowDmg: 1},
		{DeltaHPR: 2, DeltaMPR: 2},
		{DeltaMR: 10},
		{DeltaSP: 1},
		soupDish: {}, // 經驗 +2%
	}},
	{49244, 49252, handler.SkillCookingFirst + 4*dishesPerLv, [dishesPerLv]world.ActiveBuff{
		{DeltaBowHit: 1, DeltaBowDmg: 1},
		{DeltaMaxHP: 50, DeltaMaxMP: 50},
		{DeltaHitMod: 2, DeltaDmgMod: 1},
		{DeltaAC: -3},
		{DeltaMR: 15, DeltaFireRes: 10, DeltaWaterRes: 10, DeltaWindRes: 10, DeltaEarthRes: 10},
		{DeltaSP: 2, DeltaMPR: 2},
		{DeltaMaxHP: 30, DeltaHPR: 2},
		soupDish: {}, // 經驗 +3%
	}},
}

// extraDishes 是不分普通與特別的料理。
var extraDishes = map[int32]world.ActiveBuff{
	49825:          {SkillID: 3048, TicksLeft: 1800 * 5, DeltaMR: 10, DeltaFireRes: 10, DeltaWaterRes: 10, DeltaWindRes: 10, DeltaEarthRes: 10, DeltaHPR: 2, DeltaMPR: 2},
	49826:          {SkillID: 3049, TicksLeft: 1800 * 5, DeltaMR: 10, DeltaFireRes: 10, DeltaWaterRes: 10, DeltaWindRes: 10, DeltaEarthRes: 10, DeltaHPR: 2, DeltaMPR: 2},
	49827:          {SkillID: 3050, TicksLeft: 1800 * 5, DeltaSP: 2, DeltaMR: 10, DeltaFireRes: 10, DeltaWaterRes: 10, DeltaWindRes: 10, DeltaEarthRes: 10, DeltaHPR: 2, DeltaMPR: 3},
	itemWonderDrug: {SkillID: handler.SkillWonderDrug, TicksLeft: dishSeconds * 5, DeltaHPR: 10, DeltaMPR: 2},
}

// dishEffect 回傳吃下料理得到的狀態；不是料理時 ok 為 false。
func dishEffect(itemID int32) (effect world.ActiveBuff, ok bool) {
	for _, lv := range dishLevels {
		dish, group := itemID-lv.normal, int32(0)
		if dish < 0 || dish >= dishesPerLv {
			dish, group = itemID-lv.special, dishesPerLv
		}
		if dish >= 0 && dish < dishesPerLv {
			effect = lv.effects[dish]
			effect.SkillID, effect.TicksLeft = lv.skill+group+dish, dishSeconds*5
			return effect, true
		}
	}
	effect, ok = extraDishes[itemID]
	return effect, ok
}

// dishSlot 是料理佔用的位置：主餐、湯與象牙塔妙藥各一格，同一格只留最後吃的。
type dishSlot int

const (
	notDish dishSlot = iota
	mealSlot
	soupSlot
	drugSlot
)

func slotOf(skillID int32) dishSlot {
	switch dish := skillID - handler.SkillCookingFirst; {
	case skillID == handler.SkillWonderDrug:
		return drugSlot
	case dish < 0 || skillID > handler.SkillCookingLast:
		return notDish
	case dish < 6*dishesPerLv && dish%dishesPerLv == soupDish:
		return soupSlot
	}
	return mealSlot
}

// dishExpRate 是湯的經驗倍率（Java: CalcExp.AddExp 的 foodBonus）。
func dishExpRate(player *world.PlayerInfo) float64 {
	for id := range player.ActiveBuffs {
		if slotOf(id) == soupSlot {
			return 1 + float64((id-handler.SkillCookingFirst)/(2*dishesPerLv)+1)/100
		}
	}
	return 1
}

// dishReduction 是「特別的」料理少受的傷害；主餐與湯都是特別的就加兩次。
func dishReduction(player *world.PlayerInfo) (reduction int32) {
	for id := range player.ActiveBuffs {
		dish := id - handler.SkillCookingFirst
		if dish >= 0 && dish < 6*dishesPerLv && dish/dishesPerLv%2 == 1 {
			reduction += specialDishReduction
		}
	}
	return reduction
}

// eatDish 套用料理的效果，換掉同一格原本的料理。
func (s *ItemUseSystem) eatDish(sess *net.Session, player *world.PlayerInfo, effect world.ActiveBuff) {
	for id := range player.ActiveBuffs {
		if slotOf(id) == slotOf(effect.SkillID) {
			handler.RemoveBuffAndRevert(player, id, s.deps)
		}
	}
	player.AddBuff(&effect)
	s.deps.Skill.ApplyBuffStats(player, &effect)
	player.Dirty = true

	handler.SendCookingIcon(sess, player, effect.SkillID, effect.TicksLeft/5)
	handler.SendPlayerStatus(sess, player)
	handler.SendAbilityScores(sess, player)
	handler.SendMagicStatus(sess, byte(player.SP), uint16(player.MR))
	handler.UpdatePartyMiniHP(player, s.deps)
}

package system

import (
	"slices"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 屠龍者祝福與烙印的狀態編號（Java: L1SkillId）。
const (
	skillBrandYahee  int32 = 1014 // 炎魔的烙印：能傷害火焰之影一方的首領
	skillBrandBarlog int32 = 1015 // 火焰之影的烙印：能傷害炎魔
	skillBlessCray   int32 = 4056 // 卡瑞的祝福
	skillBlessSaell  int32 = 4057 // 莎爾的祝福
)

// 道具效果直接用道具編號當狀態編號：Java 的 4001~4055、1013~1015 與本專案其他狀態重複。
const (
	itemExpPotion150    int32 = 47000 // 150% 神力藥水，47001~47004 依序為 175%~250%
	itemExpPotion250    int32 = 47004
	itemMazuBless       int32 = 47005 // 媽祖祝福平安符
	itemBattlePotion    int32 = 47006 // 戰鬥藥水
	itemHPScroll        int32 = 47007 // 體力增強卷軸
	itemMPScroll        int32 = 47008 // 魔力增強卷軸
	itemBattleScroll    int32 = 47009 // 強化戰鬥卷軸
	itemMeleeStone1     int32 = 47064 // 1 階附魔石（近戰），之後 8 個依序為 2~9 階
	itemRangedStone1    int32 = 47074 // 遠攻
	itemRecoveryStone1  int32 = 47084 // 恢復
	itemDefenseStone1   int32 = 47094 // 防禦
	itemHolyWater       int32 = 41315 // 聖水
	itemHolyMithril     int32 = 41316 // 神聖的米索莉粉
	itemHolyEvaWater    int32 = 41354 // 伊娃的聖水
	itemDestroyMedicine int32 = 49168 // 破壞之秘藥
)

// npcWeakness 是只有帶著特定狀態才傷得到的 NPC（Java: L1Character.isAttackMiss）。
var npcWeakness = map[int32]int32{
	45912: itemHolyWater, // 士兵的怨靈
	45913: itemHolyWater,
	45914: itemHolyWater, // 怨靈
	45915: itemHolyWater,
	45916: itemHolyMithril,  // 哈蒙將軍的怨靈
	45941: itemHolyEvaWater, // 受詛咒的巫女莎爾
	45752: skillBrandBarlog, // 炎魔
	45753: skillBrandBarlog,
	45675: skillBrandYahee, // 火焰之影
	81082: skillBrandYahee,
	45625: skillBrandYahee,     // 混沌
	45674: skillBrandYahee,     // 死亡
	45685: skillBrandYahee,     // 墮落
	81341: itemDestroyMedicine, // 再生之祭壇
}

// 友好度任務變身後，傷不了同陣營的魔族（Java: L1Character.isAttackMiss）。
const (
	nativeDemonFirst, nativeDemonLast int32 = 46068, 46091 // 原生魔族
	undeadDemonFirst, undeadDemonLast int32 = 46092, 46106 // 不死魔族
)

// npcImmuneToPlayer 檢查玩家（或玩家的同伴）現在傷不了這個 NPC。
func npcImmuneToPlayer(player *world.PlayerInfo, npc *world.NpcInfo) bool {
	if npcNeverHurt(npc) || npcDamageBlockedBySkm0LikeJava(npc) {
		return true
	}
	if weakness, ok := npcWeakness[npc.NpcID]; ok {
		return player == nil || !player.HasBuff(weakness)
	}
	return player != nil && (player.TempCharGfx == gfxYaheeAlly && npc.NpcID >= nativeDemonFirst && npc.NpcID <= nativeDemonLast ||
		player.TempCharGfx == gfxBalrogAlly && npc.NpcID >= undeadDemonFirst && npc.NpcID <= undeadDemonLast)
}

// playerDamageToNpc 是玩家對這個 NPC 的最後傷害：傷不了的是 0，
// 帶著安塔瑞斯的血痕打法利昂是 1.5 倍（Java: L1MonsterInstance.receiveDamage）。
func playerDamageToNpc(player *world.PlayerInfo, npc *world.NpcInfo, damage int32) int32 {
	if damage <= 0 || npcImmuneToPlayer(player, npc) {
		return min(damage, 0)
	}
	if player.HasBuff(bloodstainAntharas) && slices.Contains(dragonLairs[1].dragons[:], npc.NpcID) {
		return damage + damage/2
	}
	return damage
}

// statusEffect 是有時效的狀態。
type statusEffect struct {
	buff  world.ActiveBuff
	gfx   int32
	group []int32 // 不能同時存在的狀態
}

// statusEffects 是各狀態的能力值（Java: L1BuffUtil.effectBlessOfDragonSlayer、Effect.useEffect、magicStoneEffect）。
// 沒有能力值的狀態由戰鬥或經驗計算另外判斷。
var statusEffects = newStatusEffects()

func newStatusEffects() map[int32]statusEffect {
	dragonBless := []int32{skillBlessCray, skillBlessSaell}
	exp := []int32{itemExpPotion150, 47001, 47002, 47003, itemExpPotion250, itemBattlePotion}
	scrolls := []int32{itemHPScroll, itemMPScroll, itemBattleScroll}
	t := map[int32]statusEffect{
		skillBrandYahee:  {gfx: 750},
		skillBrandBarlog: {gfx: 750},
		skillBlessCray: {gfx: 7681, group: dragonBless, buff: world.ActiveBuff{DeltaMaxHP: 100, DeltaMaxMP: 50,
			DeltaHPR: 3, DeltaMPR: 3, DeltaEarthRes: 30, DeltaDmgMod: 1, DeltaHitMod: 5, DeltaWeightPct: 40}},
		skillBlessSaell: {gfx: 7680, group: dragonBless, buff: world.ActiveBuff{DeltaMaxHP: 80, DeltaMaxMP: 10,
			DeltaWaterRes: 30, DeltaAC: -8}},
		bloodstainAntharas: {gfx: 7783, buff: world.ActiveBuff{DeltaAC: -2, DeltaWaterRes: 50}},
		bloodstainFafurion: {gfx: 7783, buff: world.ActiveBuff{DeltaWindRes: 50}},

		// 火焰武器、風之神射、烈炎氣息、暴風之眼、烈炎武器、暴風神射不能與媽祖的祝福並存
		itemMazuBless: {gfx: 7321, group: []int32{148, 149, 155, 156, 163, 166},
			buff: world.ActiveBuff{DeltaHitMod: 3, DeltaDmgMod: 3, DeltaMPR: 2}},
		itemBattlePotion: {gfx: 7013, group: exp},
		itemHPScroll:     {gfx: 6993, group: scrolls, buff: world.ActiveBuff{DeltaMaxHP: 50, DeltaHPR: 4}},
		itemMPScroll:     {gfx: 6994, group: scrolls, buff: world.ActiveBuff{DeltaMaxMP: 40, DeltaMPR: 4}},
		itemBattleScroll: {gfx: 6995, group: scrolls, buff: world.ActiveBuff{DeltaHitMod: 3, DeltaDmgMod: 3,
			DeltaBowHit: 3, DeltaBowDmg: 3, DeltaSP: 3}},

		itemHolyWater:       {gfx: 190, group: []int32{itemHolyMithril}},
		itemHolyMithril:     {gfx: 190, group: []int32{itemHolyWater}},
		itemHolyEvaWater:    {gfx: 190},
		itemDestroyMedicine: {gfx: 190},
	}
	for id := itemExpPotion150; id <= itemExpPotion250; id++ {
		t[id] = statusEffect{gfx: 7301 + id - itemExpPotion150, group: exp}
	}

	stones := []struct {
		first, gfx int32
		buffs      [9]world.ActiveBuff
	}{
		{itemMeleeStone1, 8939, [9]world.ActiveBuff{
			{DeltaMaxHP: 10}, {DeltaMaxHP: 20}, {DeltaMaxHP: 30}, {DeltaMaxHP: 40},
			{DeltaMaxHP: 50, DeltaHPR: 1}, {DeltaMaxHP: 60, DeltaHPR: 2}, {DeltaMaxHP: 70, DeltaHPR: 3},
			{DeltaMaxHP: 80, DeltaHPR: 4, DeltaHitMod: 1},
			{DeltaMaxHP: 100, DeltaHPR: 5, DeltaHitMod: 2, DeltaDmgMod: 2, DeltaStr: 1},
		}},
		{itemRangedStone1, 8948, [9]world.ActiveBuff{
			{DeltaMaxHP: 5, DeltaMaxMP: 3}, {DeltaMaxHP: 10, DeltaMaxMP: 6}, {DeltaMaxHP: 15, DeltaMaxMP: 10},
			{DeltaMaxHP: 20, DeltaMaxMP: 15}, {DeltaMaxHP: 25, DeltaMaxMP: 20}, {DeltaMaxHP: 30, DeltaMaxMP: 20, DeltaHPR: 1},
			{DeltaMaxHP: 35, DeltaMaxMP: 20, DeltaHPR: 1, DeltaMPR: 1}, {DeltaMaxHP: 40, DeltaMaxMP: 25, DeltaHPR: 2, DeltaMPR: 1},
			{DeltaMaxHP: 50, DeltaMaxMP: 30, DeltaHPR: 2, DeltaMPR: 2, DeltaBowDmg: 2, DeltaBowHit: 2, DeltaDex: 1},
		}},
		{itemRecoveryStone1, 8957, [9]world.ActiveBuff{
			{DeltaMaxMP: 5}, {DeltaMaxMP: 10}, {DeltaMaxMP: 15}, {DeltaMaxMP: 20},
			{DeltaMaxMP: 25, DeltaMPR: 1}, {DeltaMaxMP: 30, DeltaMPR: 2}, {DeltaMaxMP: 35, DeltaMPR: 3}, {DeltaMaxMP: 40, DeltaMPR: 4},
			{DeltaMaxMP: 50, DeltaMPR: 5, DeltaIntel: 1, DeltaSP: 1},
		}},
		{itemDefenseStone1, 8966, [9]world.ActiveBuff{ // 8、9 階另有傷害減免，見 stoneDmgReduction
			{DeltaMR: 2}, {DeltaMR: 4}, {DeltaMR: 6}, {DeltaMR: 8},
			{DeltaMR: 10, DeltaAC: -1}, {DeltaMR: 10, DeltaAC: -2}, {DeltaMR: 10, DeltaAC: -3}, {DeltaMR: 15, DeltaAC: -4},
			{DeltaMR: 20, DeltaAC: -5, DeltaCon: 1},
		}},
	}
	var all []int32
	for _, s := range stones {
		for i := range int32(9) {
			all = append(all, s.first+i)
		}
	}
	for _, s := range stones {
		for i, buff := range s.buffs {
			t[s.first+int32(i)] = statusEffect{buff: buff, gfx: s.gfx + int32(i), group: all}
		}
	}
	return t
}

// applyBless 套用狀態；重複取得時重新計時，並解除同組的其他狀態。
func applyBless(deps *handler.Deps, player *world.PlayerInfo, id int32, seconds int) {
	effect, ok := statusEffects[id]
	if !ok {
		return
	}
	for _, other := range effect.group {
		deps.Skill.RemoveBuffAndRevert(player, other)
	}
	deps.Skill.RemoveBuffAndRevert(player, id)
	buff := effect.buff
	buff.SkillID, buff.TicksLeft = id, seconds*5
	deps.Skill.ApplyBuffStats(player, &buff)
	player.AddBuff(&buff)

	sess := player.Session
	switch id {
	case skillBrandYahee:
		handler.SendIconBrand(sess, 1, uint16(seconds))
	case skillBrandBarlog:
		handler.SendIconBrand(sess, 2, uint16(seconds))
	}
	handler.SendBloodstain(sess, id, seconds/60)
	handler.BroadcastEffectOnPlayer(sess, player, effect.gfx, deps)
	handler.SendPlayerStatus(sess, player)
	handler.SendAbilityScores(sess, player)
	handler.UpdatePartyMiniHP(player, deps)
}

// expPotionRate 是神力藥水與戰鬥藥水的經驗倍率（Java: CalcExp.AddExp 的 expBonus）。
func expPotionRate(player *world.PlayerInfo) float64 {
	if player.HasBuff(itemBattlePotion) {
		return 1.2
	}
	for id := itemExpPotion150; id <= itemExpPotion250; id++ {
		if player.HasBuff(id) {
			return 2.5 + 0.25*float64(id-itemExpPotion150)
		}
	}
	return 1
}

// stoneDmgReduction 是 8、9 階防禦附魔石的傷害減免。
func stoneDmgReduction(player *world.PlayerInfo) int32 {
	switch {
	case player.HasBuff(itemDefenseStone1 + 7):
		return 1
	case player.HasBuff(itemDefenseStone1 + 8):
		return 3
	}
	return 0
}

// summonNear 在玩家身邊召喚怪物。
func summonNear(deps *handler.Deps, player *world.PlayerInfo, summon *data.NpcScriptSummon) {
	tmpl := deps.Npcs.Get(summon.NpcID)
	if tmpl == nil {
		return
	}
	x, y := player.X, player.Y
	for range 8 { // 找身邊能站的格子，找不到就出現在玩家腳下
		dx, dy := int32(world.RandInt(3)-1), int32(world.RandInt(3)-1)
		if deps.MapData == nil || deps.MapData.IsPassablePoint(player.MapID, player.X+dx, player.Y+dy) {
			x, y = player.X+dx, player.Y+dy
			break
		}
	}
	npc := newRuntimeNpcFromTemplate(tmpl, x, y, player.MapID, int16(world.RandInt(8)), player.ShowID, 0, deps.SprTable)
	npc.Summoned, npc.LifeTicks = true, summon.Seconds*5
	deps.World.AddNpc(npc)
	if deps.MapData != nil {
		deps.MapData.SetImpassable(npc.MapID, x, y, true)
	}
	for _, viewer := range deps.World.GetNearbyPlayersInShow(x, y, npc.MapID, 0, npc.ShowID) {
		sendNpcPack(viewer.Session, npc)
	}
}

// expireSummoned 讓時間到的召喚怪物消失。
func expireSummoned(deps *handler.Deps, npc *world.NpcInfo) {
	if npc.LifeTicks <= 0 {
		return
	}
	npc.LifeTicks--
	if npc.LifeTicks > 0 {
		return
	}
	viewers := deps.World.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	hideNpc(deps, npc)
	handler.BroadcastToPlayers(viewers, handler.BuildRemoveObject(npc.ID))
	deps.World.RemoveNpc(npc.ID)
}

// canSeal 檢查道具能不能封印：武器、防具、項圈與魔法娃娃（Java: L1Item.isCanSeal）。
func canSeal(deps *handler.Deps, item *world.InvItem) bool {
	info := deps.Items.Get(item.ItemID)
	if info == nil {
		return false
	}
	return info.Category != data.CategoryEtcItem || slices.Contains([]int32{petCollarNormal, petCollarHigher}, item.ItemID) ||
		deps.Dolls.Get(item.ItemID) != nil
}

package handler

import (
	"math/rand"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// --- 料理系統 ---
// Java: C_ItemUSe.makeCooking、料理書 41255-41259、薪 41260、L1Cooking、S_PacketBox COOK_WINDOW

// 料理相關常數
const (
	cookingBookMinID int32 = 41255
	cookingBookMaxID int32 = 41259
	cookingNowSkill  int32 = 2999 // 製作中狀態 skill ID（Java COOKING_NOW，3 秒）
	cookingNowTicks        = 15   // 3 秒

	campfireItemID   int32 = 41260 // 薪
	campfireNpcID    int32 = 81170 // 營火（L1Effect）
	campfireGfxID    int32 = 5943
	campfireTicks          = 600 * 5 // Java spawnEffect 600000 ms
	campfireRange    int32 = 3       // Java getVisibleObjects(pc, 3)
	cookWindowSubKey byte  = 52      // S_PacketBox.COOK_WINDOW

	msgNeedCampfire   uint16 = 1160 // 料理需要營火
	msgCampfireExists uint16 = 1162 // 周圍已經有營火
	msgCookTooHeavy   uint16 = 1103 // 道具太重，無法料理
	msgCookNoMaterial uint16 = 1102 // 料理材料不足
	msgCookFailed     uint16 = 1101 // 料理失敗
	cookSuccessGfx    int32  = 6392
	cookSpecialGfx    int32  = 6390
	cookFailGfx       int32  = 6394
)

// cookingRecipe 料理配方：每種材料各消耗 1 個；90% 一般成品、5% 幻想成品、5% 失敗。
type cookingRecipe struct {
	Materials []int32
	ResultID  int32
	SpecialID int32
}

// cookingRecipes 依 cookNo 排列的 24 道料理（Java C_ItemUSe.makeCooking）。
var cookingRecipes = []cookingRecipe{
	// Lv1
	{[]int32{40057}, 41277, 41285},               // 0 漂浮之眼肉排
	{[]int32{41275}, 41278, 41286},               // 1 熊肉排
	{[]int32{41263, 41265}, 41279, 41287},        // 2 煎餅
	{[]int32{41274, 41267}, 41280, 41288},        // 3 螞蟻腿起司燒
	{[]int32{40062, 40069, 40064}, 41281, 41289}, // 4 水果沙拉
	{[]int32{40056, 40060, 40061}, 41282, 41290}, // 5 水果糖醋肉
	{[]int32{41276}, 41283, 41291},               // 6 烤山豬肉串
	{[]int32{40499, 40060}, 41284, 41292},        // 7 蘑菇湯
	// Lv2
	{[]int32{49040, 49048}, 49049, 49057},        // 8 魚子醬
	{[]int32{49041, 49048}, 49050, 49058},        // 9 鱷魚肉排
	{[]int32{49042, 41265, 49048}, 49051, 49059}, // 10 龜龍餅乾
	{[]int32{49043, 49048}, 49052, 49060},        // 11 烤奇異鸚鵡
	{[]int32{49044, 49048}, 49053, 49061},        // 12 烤毒蠍
	{[]int32{49045, 49048}, 49054, 49062},        // 13 燉伊萊克頓
	{[]int32{49046, 49048}, 49055, 49063},        // 14 蜘蛛腿串燒
	{[]int32{49047, 40499, 49048}, 49056, 49064}, // 15 蟹肉湯
	// Lv3
	{[]int32{49048, 49243, 49260}, 49244, 49252},        // 16 烤奎斯坦修的螯
	{[]int32{49048, 49243, 49261}, 49245, 49253},        // 17 烤格利芬肉
	{[]int32{49048, 49243, 49262}, 49246, 49254},        // 18 科卡肉排
	{[]int32{49048, 49243, 49263}, 49247, 49255},        // 19 烤龜龍肉
	{[]int32{49048, 49243, 49264}, 49248, 49256},        // 20 烤小飛龍雞翅
	{[]int32{49048, 49243, 49265}, 49249, 49257},        // 21 烤飛龍肉
	{[]int32{49048, 49243, 49266}, 49250, 49258},        // 22 燉深海魚
	{[]int32{49048, 49243, 49267, 40499}, 49251, 49259}, // 23 邪惡蜥蜴蛋湯
}

// IsCookingBook 檢查物品是否為料理書。
func IsCookingBook(itemID int32) bool {
	return itemID >= cookingBookMinID && itemID <= cookingBookMaxID
}

// HandleCookingBook 處理使用料理書：封包後接 C cookStatus、C cookNo。
// cookStatus=0 開啟料理選單，否則製作第 cookNo 道料理（Java C_ItemUSe）。
func HandleCookingBook(sess *net.Session, r *packet.Reader, player *world.PlayerInfo, item *world.InvItem, deps *Deps) {
	cookStatus := r.ReadC()
	cookNo := int(r.ReadC())
	if cookStatus == 0 {
		sendCookingMenu(sess, int(item.ItemID-cookingBookMinID))
		return
	}
	makeCooking(sess, player, cookNo, deps)
}

// makeCooking 製作料理（Java C_ItemUSe.makeCooking）。
func makeCooking(sess *net.Session, player *world.PlayerInfo, cookNo int, deps *Deps) {
	if cookNo < 0 || cookNo >= len(cookingRecipes) || deps == nil || deps.World == nil {
		return
	}
	if !nearCampfire(player, deps) {
		SendServerMessage(sess, msgNeedCampfire)
		return
	}
	if world.PlayerMaxWeight(player) <= player.Inv.TotalWeight() {
		SendServerMessage(sess, msgCookTooHeavy)
		return
	}
	if player.HasBuff(cookingNowSkill) {
		return
	}
	player.AddBuff(&world.ActiveBuff{SkillID: cookingNowSkill, TicksLeft: cookingNowTicks})

	recipe := cookingRecipes[cookNo]
	materials := make([]*world.InvItem, 0, len(recipe.Materials))
	for _, id := range recipe.Materials {
		mat := player.Inv.FindByItemID(id)
		if mat == nil || mat.Count < 1 {
			SendServerMessage(sess, msgCookNoMaterial)
			return
		}
		materials = append(materials, mat)
	}
	if deps.NpcSvc == nil || deps.ItemCreate == nil {
		return
	}
	for _, mat := range materials {
		if !deps.NpcSvc.ConsumeItem(sess, player, mat.ObjectID, 1) {
			return
		}
	}

	nearby := deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, sess.ID, player.ShowID)
	broadcast := func(gfx int32) {
		data := BuildSkillEffect(player.CharID, gfx)
		for _, viewer := range nearby {
			viewer.Session.Send(data)
		}
	}
	switch chance := rand.Intn(100) + 1; {
	case chance <= 90:
		deps.ItemCreate.GiveItem(sess, player, recipe.ResultID, 1)
		broadcast(cookSuccessGfx)
	case chance <= 95:
		deps.ItemCreate.GiveItem(sess, player, recipe.SpecialID, 1)
		SendSkillEffect(sess, player.CharID, cookSpecialGfx)
		broadcast(cookSpecialGfx)
	default:
		SendServerMessage(sess, msgCookFailed)
		broadcast(cookFailGfx)
	}
}

// nearCampfire 檢查周圍 3 格內是否有營火（Java：可見範圍 3 內 gfx 5943 的 L1EffectInstance）。
func nearCampfire(player *world.PlayerInfo, deps *Deps) bool {
	for _, e := range deps.World.GetNearbyGroundEffectsInShow(player.X, player.Y, player.MapID, player.ShowID) {
		if e.GfxID == campfireGfxID && chebyshevDist(e.X, e.Y, player.X, player.Y) <= campfireRange {
			return true
		}
	}
	return false
}

// UseCampfire 使用薪（41260）：周圍 3 格內已有營火就回 1162；否則在面前生成 10 分鐘的營火並消耗 1 個。
func UseCampfire(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, deps *Deps) {
	for _, e := range deps.World.GetNearbyGroundEffectsInShow(player.X, player.Y, player.MapID, player.ShowID) {
		if e.NpcID == campfireNpcID && chebyshevDist(e.X, e.Y, player.X, player.Y) <= campfireRange {
			SendServerMessage(sess, msgCampfireExists)
			return
		}
	}
	if deps.NpcSvc == nil || !deps.NpcSvc.ConsumeItem(sess, player, item.ObjectID, 1) {
		return
	}
	h := player.Heading & 7
	fire := &world.GroundEffect{
		ID:          world.NextGroundEffectID(),
		NpcID:       campfireNpcID,
		GfxID:       campfireGfxID,
		Type:        world.GroundEffectNpcEffect,
		X:           player.X + headingDX[h],
		Y:           player.Y + headingDY[h],
		MapID:       player.MapID,
		ShowID:      player.ShowID,
		OwnerCharID: player.CharID,
		OwnerName:   player.Name,
		TicksLeft:   campfireTicks,
	}
	deps.World.AddGroundEffect(fire)
	for _, viewer := range deps.World.GetNearbyPlayersInShow(fire.X, fire.Y, fire.MapID, 0, fire.ShowID) {
		SendGroundEffectPack(viewer.Session, fire)
		if viewer.Known != nil {
			viewer.Known.GroundEffects[fire.ID] = world.KnownPos{X: fire.X, Y: fire.Y}
		}
	}
}

// sendCookingMenu 開啟料理選單（Java S_PacketBox COOK_WINDOW：C 52, C 0xdb, C 0x31, C 0xdf, C 0x02, C 0x01, C level）。
func sendCookingMenu(sess *net.Session, cookLevel int) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(cookWindowSubKey)
	w.WriteC(0xdb)
	w.WriteC(0x31)
	w.WriteC(0xdf)
	w.WriteC(0x02)
	w.WriteC(0x01)
	w.WriteC(byte(cookLevel))
	sess.Send(w.Bytes())
}

// 料理狀態的編號（l1j-tw COOKING_1_0_N 起），象牙塔妙藥另外一個。
const (
	SkillCookingFirst int32 = 3000
	SkillCookingLast  int32 = 3050
	SkillWonderDrug   int32 = 3052
)

// cookingIconType 是料理狀態在客戶端的圖示種類；普通與特別的料理共用圖示。
func cookingIconType(skillID int32) (iconType int, ok bool) {
	dish := int(skillID - SkillCookingFirst)
	switch {
	case skillID == SkillWonderDrug:
		return 54, true
	case dish < 0 || skillID > SkillCookingLast:
		return 0, false
	case dish < 16:
		return dish % 8, true
	case dish < 32:
		return 16 + dish%8, true
	case dish < 48:
		return 37 + dish%8, true
	}
	return 157 + dish - 48, true
}

// SendCookingIcon 顯示料理的圖示與剩餘秒數，0 秒是收掉圖示；不是料理的狀態回傳 false。
// Java: S_PacketBoxCooking type 53 — 料理圖示
// 格式: writeC(STR) + writeC(INT) + writeC(WIS) + writeC(DEX) + writeC(CON) + writeC(CHA)
//   - writeH(food) + writeC(type) + writeC(icon_id) + writeH(time) + writeC(0)
func SendCookingIcon(sess *net.Session, player *world.PlayerInfo, skillID int32, seconds int) bool {
	cookType, ok := cookingIconType(skillID)
	if !ok {
		return false
	}
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteH(53) // type 53: ICON_COOKING

	// 基礎六維屬性
	w.WriteC(byte(player.Str))
	w.WriteC(byte(player.Intel))
	w.WriteC(byte(player.Wis))
	w.WriteC(byte(player.Dex))
	w.WriteC(byte(player.Con))
	w.WriteC(byte(player.Cha))

	// 飽食度計算（Java: food = pc.get_food() * 10 - 250，最小 0）
	food := int(player.Food)*10 - 250
	if food < 0 {
		food = 0
	}
	w.WriteH(uint16(food))

	w.WriteC(byte(cookType)) // 料理 type
	w.WriteC(38)             // icon_id（Java 預設 38）
	w.WriteH(uint16(seconds))
	w.WriteC(0) // 尾碼
	sess.Send(w.Bytes())
	return true
}

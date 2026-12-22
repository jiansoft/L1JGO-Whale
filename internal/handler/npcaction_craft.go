package handler

import (
	"fmt"
	"math"
	"strings"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ========================================================================
//  Crafting System (NPC Item Making)
// ========================================================================

// sendInputAmount sends S_OPCODE_INPUTAMOUNT (136) — S_HowManyMake crafting batch dialog.
// Java: S_HowManyMake(npcObjectId, maxAmount, actionName)
// The client concatenates the two writeS strings with a space separator when sending back C_Amount.
func sendInputAmount(sess *net.Session, npcObjID int32, maxSets int32, action string) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_INPUTAMOUNT)
	w.WriteD(npcObjID)
	w.WriteD(0)       // unknown
	w.WriteD(0)       // spinner initial value
	w.WriteD(0)       // spinner minimum
	w.WriteD(maxSets) // spinner maximum
	w.WriteH(0)       // unknown

	// Split action: "request adena2" → prefix="request", suffix="adena2"
	// Client concatenates: "request" + " " + "adena2" = "request adena2" (matches YAML key)
	suffix := action
	if strings.HasPrefix(action, "request ") {
		suffix = action[len("request "):]
	}
	w.WriteS("request")
	w.WriteS(suffix)

	sess.Send(w.Bytes())
}

// SendInputAmount 匯出 sendInputAmount — 供 system/craft.go 發送批量製作對話框。
func SendInputAmount(sess *net.Session, npcObjID int32, maxSets int32, action string) {
	sendInputAmount(sess, npcObjID, maxSets, action)
}

// craftRecipeFor 依 NPC 與代號查配方；不限 NPC 的配方（npc_id 0）以代號查詢。
func craftRecipeFor(deps *Deps, npcID int32, action string) *data.CraftRecipe {
	if recipe := deps.ItemMaking.GetByNpcAction(npcID, action); recipe != nil {
		return recipe
	}
	if recipe := deps.ItemMaking.Get(action); recipe != nil && recipe.NpcID == 0 {
		return recipe
	}
	return nil
}

// HandleCraftAmount processes C_Amount (opcode 11) when a crafting batch response is pending.
// Called from HandleHypertextInputResult when player.PendingCraftAction is set.
// Java: C_Amount.java — [D npcObjID][D amount][C unknown][S actionStr]
func HandleCraftAmount(sess *net.Session, r *packet.Reader, player *world.PlayerInfo, deps *Deps) {
	action := player.PendingCraftAction
	player.PendingCraftAction = "" // clear pending state

	npcObjID := r.ReadD()
	amount := r.ReadD()
	_ = r.ReadC() // unknown delimiter
	actionStr := r.ReadS()

	if amount <= 0 {
		return
	}

	npc := deps.World.GetNpc(npcObjID)
	if npc == nil {
		return
	}

	// Distance check
	dx := int32(math.Abs(float64(player.X - npc.X)))
	dy := int32(math.Abs(float64(player.Y - npc.Y)))
	if dx > 5 || dy > 5 || npc.MapID != player.MapID || npc.ShowID != player.ShowID { // 不同地圖、副本的 NPC 不能互動
		return
	}

	if deps.NpcScript != nil && deps.NpcScript.RunNpcScript(sess, player, npc, action, amount) {
		return
	}

	// 配方代號（"A"、"B"…）由多個 NPC 共用，必須依 NPC 查詢。
	// 以開啟數量框時記下的代號為準，客戶端送回的代號只在該 NPC 沒有對應配方時採用。
	recipe := craftRecipeFor(deps, npc.NpcID, action)
	if recipe == nil {
		recipe = craftRecipeFor(deps, npc.NpcID, actionStr)
	}
	if recipe == nil {
		return
	}

	if deps.Craft != nil {
		deps.Craft.ExecuteCraft(sess, player, npc, recipe, amount)
	}
}

// ========================================================================
//  火神工匠系統 — Java: L1BlendTable / L1Blend / Npc_CraftDesk
// ========================================================================

// sendCraftItemBlend 使用 ItemBlend 模板顯示指定配方的詳細資訊。
// 3.80C 客戶端的 type 48/49 拖放介面無法使用，且不支援 inline HTML（htmlID 用於讀取本地對話檔）。
// 改用客戶端已有的 ItemBlend 模板（3.80C 確認可用）呈現配方。
// 玩家點 "confirm craft" → 開啟交易視窗確認；"cancel craft" → 顯示下一個配方。
//
// Java ItemBlend 模板資料格式：
//
//	data[0] = 成品名稱
//	data[1] = 額外獎勵資訊（空字串 = 無）
//	data[2] = 等級限制（" 無限制 " 或 " XX級以上。 "）
//	data[3] = 職業限制（" 所有職業" 或具體職業名）
//	data[4] = 成功機率（" XX %" 或空字串 = 100%）
//	data[5] = 增加機率道具資訊（空字串）
//	data[6] = 替代材料資訊（空字串）
//	data[7+] = 材料條目（"材料名 (數量) 個"）
func sendCraftItemBlend(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, deps *Deps, index int) {
	if deps.ItemMaking == nil {
		sendGlobalChat(sess, 9, "\\f3製作系統尚未啟用。")
		return
	}
	recipes := deps.ItemMaking.GetByNpcID(npc.NpcID)
	if len(recipes) == 0 {
		sendGlobalChat(sess, 9, "\\f3此 NPC 沒有可用的配方。")
		return
	}

	// 循環索引
	if index < 0 || index >= len(recipes) {
		index = 0
	}
	recipe := recipes[index]

	// 儲存瀏覽狀態
	player.PendingCraftKey = recipe.Action
	player.PendingCraftNpcID = npc.NpcID
	player.PendingCraftIndex = index

	// 組裝 data[0]: 成品名稱
	productName := recipe.Note
	if len(recipe.Items) > 0 {
		out := recipe.Items[0]
		if info := deps.Items.Get(out.ItemID); info != nil {
			productName = info.Name
			if out.EnchantLvl > 0 {
				productName = fmt.Sprintf("+%d %s", out.EnchantLvl, productName)
			}
			if out.Amount > 1 {
				productName = fmt.Sprintf("%s (%d)", productName, out.Amount)
			}
		}
	}

	// data[1]: 額外獎勵
	bonusInfo := ""
	if recipe.BonusItemID > 0 {
		if info := deps.Items.Get(recipe.BonusItemID); info != nil {
			bonusInfo = fmt.Sprintf("製造成功時額外獲得: %s", info.Name)
			if recipe.BonusItemCount > 1 {
				bonusInfo += fmt.Sprintf(" (%d)", recipe.BonusItemCount)
			}
		}
	}

	// data[2]: 等級限制
	levelInfo := " 無限制 "
	if recipe.RequiredLevel > 0 {
		levelInfo = fmt.Sprintf(" %d級以上。 ", recipe.RequiredLevel)
	}

	// data[3]: 職業限制
	classInfo := " 所有職業"
	if recipe.RequiredClass > 0 {
		if name := classIDToName(recipe.RequiredClass); name != "" {
			classInfo = " " + name
		}
	}

	// data[4]: 成功機率（未設定或 0 視為 100%）
	rate := recipe.SuccessRate
	if rate <= 0 {
		rate = 100
	}
	rateInfo := fmt.Sprintf(" %d %%", rate)

	// data[5], data[6]: 空字串（增加機率道具、替代材料）
	// data[7+]: 材料條目
	matCount := len(recipe.Materials)
	msgs := make([]string, 7+matCount)
	msgs[0] = productName
	msgs[1] = bonusInfo
	msgs[2] = levelInfo
	msgs[3] = classInfo
	msgs[4] = rateInfo
	msgs[5] = ""
	msgs[6] = fmt.Sprintf("(%d/%d)", index+1, len(recipes))

	for i, mat := range recipe.Materials {
		matName := fmt.Sprintf("item#%d", mat.ItemID)
		if info := deps.Items.Get(mat.ItemID); info != nil {
			matName = info.Name
		}
		if mat.EnchantLvl > 0 {
			matName = fmt.Sprintf("+%d %s", mat.EnchantLvl, matName)
		}
		msgs[7+i] = fmt.Sprintf("%s (%d) 個", matName, mat.Amount)
	}

	sendHypertextWithData(sess, npc.ID, "ItemBlend", msgs)
}

// handleRequestCraft 處理 "request craft" — 顯示配方清單。
// 815 版：smithitem 有 "request craft" 按鈕 → 送 smithitem1（41 個配方名稱）。
// 3.80C：smithitem 直接顯示配方清單（desc-c.tbl），不一定有 "request craft" 按鈕。
// 保留此函式作為相容性備用。
func handleRequestCraft(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, deps *Deps) {
	if deps.ItemMaking == nil {
		return
	}
	recipes := deps.ItemMaking.GetByNpcID(npc.NpcID)
	if len(recipes) == 0 {
		return
	}

	const smithitem1Slots = 41 // Java: msg0~msg40，固定 41 格
	msgs := make([]string, smithitem1Slots)
	for i := 0; i < smithitem1Slots && i < len(recipes); i++ {
		msgs[i] = recipes[i].Note
	}

	sendHypertextWithData(sess, npc.ID, "smithitem1", msgs)
}

// handleCraftSelect 處理配方選擇 — 開啟交易視窗顯示成品與材料。
// 交易視窗佈局：
//   - 上方（panelType=0, 玩家側）：成品預覽
//   - 下方（panelType=1, 對方側）：需要的材料
//
// 3.80C 客戶端在同一 tick 收到 S_Trade + S_TradeAddItem 時，交易視窗尚未初始化完成，
// 導致物品不顯示。因此 S_Trade 立即發送，S_TradeAddItem 延遲 1 tick 由 CraftTradeSystem 發送。
// 玩家按確認（C_ACCEPT_XCHG）→ handleCraftTradeConfirm 執行製作。
func handleCraftSelect(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, recipe *data.CraftRecipe, deps *Deps) {
	// 儲存選中的配方，交易確認時使用
	player.PendingCraftKey = recipe.Action
	player.PendingCraftNpcID = npc.NpcID

	// 開啟交易視窗 — 對方名稱（下方標題）顯示「需要的材料」
	sendTradeOpen(sess, "需要的材料")

	// 延遲 1 tick 發送物品（等待客戶端初始化交易視窗）
	player.CraftTradeTick = 1
}

// SendCraftTradeItems 延遲發送製作交易視窗的物品（由 CraftTradeSystem 呼叫）。
// 根據 PendingCraftKey/NpcID 查找配方，發送成品與材料。
// 物品不存在於 YAML 時使用 fallback 值（名稱顯示 "item#ID"，GfxID 使用 InvGfx 或預設 24）。
func SendCraftTradeItems(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if player.PendingCraftKey == "" || deps.ItemMaking == nil {
		return
	}

	recipe := deps.ItemMaking.GetByNpcAction(player.PendingCraftNpcID, player.PendingCraftKey)
	if recipe == nil {
		return
	}

	// 上方（panelType=0, 玩家側）：成品預覽
	// Java S_TradeAddItem 使用 item.getItem().getGfxId() = 地面圖示（GrdGfx）
	for _, out := range recipe.Items {
		gfx, viewName, bless := craftTradeItemInfo(out.ItemID, out.Amount, out.EnchantLvl, deps)
		sendTradeAddItem(sess, gfx, viewName, bless, 0)
	}

	// 下方（panelType=1, 對方側）：需要的材料
	for _, mat := range recipe.Materials {
		gfx, viewName, bless := craftTradeItemInfo(mat.ItemID, mat.Amount, mat.EnchantLvl, deps)
		sendTradeAddItem(sess, gfx, viewName, bless, 1)
	}
}

// craftTradeItemInfo 取得物品的交易視窗顯示資訊。
// 物品存在於 YAML → 使用真實 GrdGfx、名稱、bless。
// 物品不存在 → 使用 fallback GfxID 24（常見物品圖示）、"item#ID" 名稱、bless=0。
func craftTradeItemInfo(itemID, amount, enchantLvl int32, deps *Deps) (gfx uint16, viewName string, bless byte) {
	info := deps.Items.Get(itemID)
	if info != nil {
		gfx = uint16(info.InvGfx)
		viewName = info.Name
		bless = byte(info.Bless)
	} else {
		// 物品未定義時的 fallback：GfxID 24（寶石圖示），名稱用 item#ID
		gfx = 24
		viewName = fmt.Sprintf("item#%d", itemID)
		bless = 0
	}
	if enchantLvl > 0 {
		viewName = fmt.Sprintf("+%d %s", enchantLvl, viewName)
	}
	if amount > 1 {
		viewName = fmt.Sprintf("%s (%d)", viewName, amount)
	}
	return
}

// handleConfirmCraft 處理 "confirm craft" — 開啟交易視窗預覽成品與材料。
// 直接送 S_Trade 開啟視窗，延遲 1 tick 發 S_TradeAddItem。
func handleConfirmCraft(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, deps *Deps) {
	if player.PendingCraftKey == "" || deps.ItemMaking == nil || deps.Craft == nil {
		return
	}

	// 驗證 NPC 一致性
	if player.PendingCraftNpcID != npc.NpcID {
		player.PendingCraftKey = ""
		player.PendingCraftNpcID = 0
		player.PendingCraftIndex = 0
		player.CraftTradeTick = 0
		return
	}

	recipe := deps.ItemMaking.GetByNpcAction(player.PendingCraftNpcID, player.PendingCraftKey)
	if recipe == nil {
		player.PendingCraftKey = ""
		player.PendingCraftNpcID = 0
		player.PendingCraftIndex = 0
		player.CraftTradeTick = 0
		return
	}

	// 開啟交易視窗 + 延遲 1 tick 發送物品
	handleCraftSelect(sess, player, npc, recipe, deps)
}

// classIDToName 將職業 ID 轉換為顯示名稱。
func classIDToName(classID int32) string {
	switch classID {
	case 1:
		return "王族"
	case 2:
		return "騎士"
	case 3:
		return "法師"
	case 4:
		return "妖精"
	case 5:
		return "黑暗妖精"
	case 6:
		return "龍騎士"
	case 7:
		return "幻術師"
	case 8:
		return "戰士"
	default:
		return ""
	}
}

// sendRefineUI 發送火神精煉/合成原生拖放 UI 封包。
// Java 380 參考：S_EquipmentWindow(int type, int value) — 當 type==48||49 時：
//
//	writeC(S_OPCODE_CHARRESET)  // opcode 64（在 Go 命名為 S_OPCODE_CHARSYNACK）
//	writeC(type)                // 48=精煉, 49=合成
//	writeD(value)               // NPC object ID
//	writeC(149)                 // 0x95
//	writeC(25)                  // 0x19
//
// 客戶端拖入裝備後回傳 C_PledgeContent (opcode 78) data=13/14 → handleRefineResolve/Transform。
func sendRefineUI(sess *net.Session, npcObjID int32, refineType byte) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CHARSYNACK)
	w.WriteC(refineType) // 48=精煉, 49=合成
	w.WriteD(npcObjID)   // NPC object ID
	w.WriteC(0x95)       // 380 尾碼 byte1（149）
	w.WriteC(0x19)       // 380 尾碼 byte2（25）
	sess.Send(w.Bytes())
}

// sendFireSmithSellList 發送火神精煉介面（分解物品換結晶）。
// Java: S_ShopBuyListFireSmith — 使用 S_OPCODE_SHOP_SELL_LIST（opcode 65）。
// 格式與商店賣出列表完全相同，「價格」欄位填入結晶數量。
// 客戶端回傳 C_Result type=1（賣出），伺服器攔截後給予結晶而非金幣。
func sendFireSmithSellList(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, deps *Deps) {
	if deps.FireCrystals == nil {
		sendGlobalChat(sess, 9, "\\f3火神精煉系統尚未啟用。")
		return
	}

	// 排除的物品 ID（Java: S_ShopBuyListFireSmith.assessItems）
	excludeItems := map[int32]bool{
		40308: true, // 金幣
		41246: true, // 魔法結晶體
		44070: true, // 天寶
		40314: true, // 項圈
		40316: true, // 高等寵物項圈
		83000: true, // 貝利
		83022: true, // 黃金貝利
		80033: true, // 推廣銀幣
	}

	type assessedItem struct {
		objectID     int32
		crystalCount int32
	}
	var items []assessedItem

	for _, invItem := range player.Inv.Items {
		// 跳過排除物品
		if excludeItems[invItem.ItemID] {
			continue
		}
		// 跳過已裝備物品
		if invItem.Equipped {
			continue
		}

		itemInfo := deps.Items.Get(invItem.ItemID)
		if itemInfo == nil {
			continue
		}
		// 只處理武器和防具（Java: type2 != 0）
		if itemInfo.Category == data.CategoryEtcItem {
			continue
		}

		// 計算基礎 item ID（去除祝福/詛咒偏移）
		// Java: bless==0 → itemId-100000; bless==2 → itemId-200000
		lookupID := invItem.ItemID
		if invItem.Bless == 0 { // 祝福狀態
			candidateID := invItem.ItemID - 100000
			if candidateInfo := deps.Items.Get(candidateID); candidateInfo != nil {
				if candidateInfo.Name == itemInfo.Name {
					lookupID = candidateID
				}
			}
		} else if invItem.Bless == 2 { // 詛咒狀態
			candidateID := invItem.ItemID - 200000
			if candidateInfo := deps.Items.Get(candidateID); candidateInfo != nil {
				if candidateInfo.Name == itemInfo.Name {
					lookupID = candidateID
				}
			}
		}

		entry := deps.FireCrystals.Get(lookupID)
		if entry == nil {
			continue
		}

		crystalCount := entry.GetCrystalCount(int(invItem.EnchantLvl), int(itemInfo.Category), itemInfo.SafeEnchant)
		if crystalCount > 0 {
			items = append(items, assessedItem{objectID: invItem.ObjectID, crystalCount: crystalCount})
		}
	}

	if len(items) == 0 {
		// 無可精煉物品（Java: S_NPCTalkReturn "smithitem3"）
		sendHypertext(sess, npc.ID, "smithitem3")
		return
	}

	// 標記玩家正在使用火神精煉（用於 C_Result 攔截）
	player.FireSmithNpcObjID = npc.ID

	w := packet.NewWriterWithOpcode(packet.S_OPCODE_SHOP_SELL_LIST)
	w.WriteD(npc.ID)
	w.WriteH(uint16(len(items)))
	for _, it := range items {
		w.WriteD(it.objectID)     // 物品 object ID
		w.WriteD(it.crystalCount) // 結晶數量（顯示為「價格」）
	}
	w.WriteH(0x0007) // 幣種: 7=金幣（客戶端顯示用）
	sess.Send(w.Bytes())
}

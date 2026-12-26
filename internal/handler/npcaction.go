package handler

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// parseInt32 解析字串為 int32，失敗回傳 0。
func parseInt32(s string) int32 {
	s = strings.TrimSpace(s)
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return int32(v)
}

// HandleNpcAction processes C_HACTION (opcode 125) — player clicks a button in NPC dialog.
// Also handles S_Message_YN (yes/no dialog) responses — client sends objectID=yesNoCount.
// The action string determines what to do: "buy", "sell", "teleportURL", etc.
func HandleNpcAction(sess *net.Session, r *packet.Reader, deps *Deps) {
	objID := r.ReadD()
	action := r.ReadS()

	deps.Log.Debug("C_NpcAction",
		zap.Int32("objID", objID),
		zap.String("action", action),
	)

	player := deps.World.GetBySession(sess.ID)
	if player == nil {
		return
	}

	// Clear pending state — any new NPC interaction overrides
	player.PendingCraftAction = ""
	player.FireSmithNpcObjID = 0
	player.PendingAuctionHouseID = 0
	player.PendingInnNpcObjID = 0
	// 任何 NPC 動作都會關閉動態對話的即時刷新（避免按鈕點完後 server 仍持續送舊狀態）
	hadLive := player.LiveDialog != nil
	player.LiveDialog = nil
	if hadLive {
		deps.Log.Info("dialog: cleared live dialog by action",
			zap.String("action", action), zap.Int32("char_id", player.CharID))
	}

	// --- Summon ring selection: numeric string response from "summonlist" dialog ---
	// Java: L1ActionPc.java checks cmd.matches("[0-9]+") && isSummonMonster().
	if player.SummonSelectionMode && isNumericString(action) {
		HandleSummonRingSelection(sess, player, action, deps)
		return
	}
	if player.PendingPolySkill && deps.Polymorph != nil {
		deps.Polymorph.UsePolySkill(sess, player, action)
		return
	}

	// --- Companion entity control (summon/pet before NPC lookup) ---
	if sum := deps.World.GetSummon(objID); sum != nil {
		if sum.OwnerCharID == player.CharID && !sum.Dead {
			handleSummonAction(sess, player, sum, strings.ToLower(action), deps)
		}
		return
	}
	if pet := deps.World.GetPet(objID); pet != nil {
		if pet.OwnerCharID == player.CharID && deps.PetLife != nil {
			handlePetAction(sess, player, pet, strings.ToLower(action), deps)
		}
		return
	}

	if objID == player.CharID {
		switch strings.ToLower(action) {
		case "teleport_open":
			player.NoAskMassTeleport = false
			sendNormalChat(sess, 0, "\\aD您已開啟了\\aI集體傳送術的詢問！")
			return
		case "teleport_close":
			player.NoAskMassTeleport = true
			sendNormalChat(sess, 0, "\\aG您已關閉了\\aE集體傳送術的詢問！")
			return
		}
	}

	npc := deps.World.GetNpc(objID)
	if npc == nil {
		// Not an NPC — check for S_Message_YN (yes/no dialog) response
		if player.PendingYesNoType != 0 {
			lAction := strings.ToLower(action)
			accepted := lAction != "no" && lAction != "n"
			handleYesNoResponse(sess, player, accepted, deps)
		}
		return
	}
	if !nearNpc(player, npc) { // 太遠或不同地圖、副本的 NPC 不能互動
		return
	}

	// L1Crown — 王冠點擊 → 城堡主權轉移（Java: L1CrownInstance.onAction）
	if npc.Impl == "L1Crown" && deps.Castle != nil {
		deps.Castle.HandleCrownClick(sess, player, npc)
		return
	}

	// L1Catapult — 投石車操作（Java: C_NPCAction.java:3625-3727）
	if npc.Impl == "L1Catapult" && deps.Castle != nil {
		handleCatapultAction(sess, player, npc, action, deps)
		return
	}

	// Java C_NPCAction.java:183-187 — L1AuctionBoard 封包多一個 readS()，
	// 合併為 "cmd,extra"（如 "select,262145"）。不讀會導致後續封包位移錯誤。
	if npc.Impl == "L1AuctionBoard" {
		extra := r.ReadS()
		if extra != "" {
			action = action + "," + extra
		}
		if handleAuctionAction(sess, player, objID, action, deps) {
			return
		}
		return
	}

	lowerAction := strings.ToLower(action)

	// Auto-cancel trade when interacting with NPC
	cancelTradeIfActive(player, deps)

	// 動態 HTML 對話（YAML+HTM 引擎）action 分派
	// 若該 NPC 有 _routes.yaml 且 lowerAction 有對應 on_action 定義，直接交給 dialog 引擎
	if TryDispatchAction(sess, player, objID, lowerAction, deps) {
		return
	}

	// 動作腳本（製作、任務、有條件的傳送）— Java 同樣先查 NpcActionTable 再走寫死的分支
	if deps.NpcScript != nil && deps.NpcScript.RunNpcScript(sess, player, npc, action, 0) {
		return
	}

	if deps.Town != nil && deps.Town.Action(sess, player, npc, action) {
		return
	}

	if handleRaceStatus(sess, npc, objID, lowerAction, deps) {
		return
	}

	// L1Housekeeper（管家 NPC）— 管家動作優先處理
	if npc.Impl == "L1Housekeeper" {
		if handleHousekeeperAction(sess, player, objID, npc.NpcID, lowerAction, deps) {
			return
		}
	}

	// 妖精屬性 — "fire" / "water" / "air" / "earth" / "init"
	if handleElfAttrAction(sess, player, objID, lowerAction, deps) {
		return
	}

	// 旅館 NPC — "room" / "hall" / "return" / "enter" 動作
	if handleInnAction(sess, player, objID, npc.NpcID, lowerAction, deps) {
		return
	}

	// Paginated teleporter NPC (e.g., NPC 91053): route all actions to paged handler
	if deps.TeleportPages != nil && deps.TeleportPages.IsPageTeleportNpc(npc.NpcID) {
		handlePagedTeleportAction(sess, player, npc, action, deps)
		return
	}

	switch lowerAction {
	case "buy":
		handleShopBuy(sess, npc.NpcID, objID, deps)
	case "sell":
		handleShopSell(sess, npc.NpcID, objID, deps)
	case "buyskill":
		openSpellShop(sess, deps)
	case "teleporturl", "teleporturla", "teleporturlb", "teleporturlc",
		"teleporturld", "teleporturle", "teleporturlf", "teleporturlg",
		"teleporturlh", "teleporturli", "teleporturlj", "teleporturlk":
		handleTeleportURLGeneric(sess, npc.NpcID, objID, action, deps)

	// 商人說明目前的稅率，頁面裡的 #0 是稅率（Java: C_NPCAction「最近物價倍率」）
	case "pandora6", "cold6", "balsim3", "arieh6", "andyn3", "ysorya3", "luth3", "catty3", "mayer3", "vergil3",
		"stella6", "ralf6", "berry6", "jin6", "defman3", "mellisa3", "mandra3", "bius3", "momo6", "ashurev7",
		"elmina3", "glen3", "mellin3", "orcm6", "jackson3", "britt3", "old6", "shivan3":
		if deps.Shop != nil {
			sendHypertextWithData(sess, objID, action, []string{strconv.Itoa(int(deps.Shop.TaxRate(npc)))})
		}

	// 寵物保管所
	case "depositnpc":
		if deps.PetLife != nil {
			deps.PetLife.DepositPets(player)
		}
	case "withdrawnpc":
		if deps.PetLife != nil {
			deps.PetLife.OpenPetList(sess, player, objID)
		}

	// Warehouse — 個人帳號倉庫
	case "retrieve":
		deps.Warehouse.OpenWarehouse(sess, player, objID, WhTypePersonal)
	case "deposit":
		deps.Warehouse.OpenWarehouseDeposit(sess, player, objID, WhTypePersonal)

	// Warehouse — 角色專屬倉庫（Java: retrieve-char → S_RetrieveChaList type=18）
	case "retrieve-char":
		deps.Warehouse.OpenWarehouse(sess, player, objID, WhTypeCharacter)

	// Warehouse — 精靈倉庫
	case "retrieve-elven":
		deps.Warehouse.OpenWarehouse(sess, player, objID, WhTypeElf)
	case "deposit-elven":
		deps.Warehouse.OpenWarehouseDeposit(sess, player, objID, WhTypeElf)

	// Warehouse — 血盟倉庫（含權限驗證 + 單人鎖定）
	case "retrieve-pledge":
		deps.Warehouse.OpenClanWarehouse(sess, player, objID)
	case "deposit-pledge":
		deps.Warehouse.OpenClanWarehouse(sess, player, objID) // 同 retrieve，客戶端內建 tab 處理
	case "history":
		// 血盟倉庫歷史記錄（Java: S_PledgeWarehouseHistory）
		if player.ClanID > 0 {
			deps.Warehouse.SendClanWarehouseHistory(sess, player.ClanID)
		}

	// 恢復經驗值 / 贖罪
	case "exp":
		handleExpRecoveryRequest(sess, player, deps)
	case "pk":
		atone(sess, player, deps)
		sendHypertext(sess, objID, "") // 關掉對話框

	// ---------- NPC Services (data-driven from npc_services.yaml) ----------

	case "haste":
		handleNpcHaste(sess, player, npc, deps)
	case "0":
		handleNpcActionZero(sess, player, npc, objID, deps)
	case "fullheal":
		handleNpcFullHeal(sess, player, npc, deps)
	case "encw":
		handleNpcWeaponEnchant(sess, player, deps)
	case "enca":
		handleNpcArmorEnchant(sess, player, deps)

	// ---------- 火神精煉系統 ----------
	// 380 客戶端原生介面：S_EquipmentWindow type 48/49 開啟拖放 UI
	// 客戶端拖入裝備後送 C_PledgeContent (opcode 78) data=13/14 → handleRefineResolve / handleRefineTransform

	case "itemresolve":
		// 火神精煉（type 48 拖放 UI）— Java 380: S_EquipmentWindow(48, npcId)
		sendRefineUI(sess, npc.ID, 48)
	case "itemtransform":
		// 火神合成（type 49 拖放 UI）— Java 380: S_EquipmentWindow(49, npcId)
		sendRefineUI(sess, npc.ID, 49)
	case "request firecrystal":
		// 火神熔煉（商店賣出格式）— Java: Npc_FireSmith → S_ShopBuyListFireSmith
		// 與拖放 UI 並行存在的回退路徑（NPC 111414 火神煉化工匠用）
		sendFireSmithSellList(sess, player, npc, deps)
	case "request craft itemblend":
		// 火神工匠 ItemBlend 配方瀏覽（拖放 UI 之外的回退查詢介面）
		sendCraftItemBlend(sess, player, npc, deps, 0)

	// ---------- 火神工匠系統（Java: L1Blend / 道具製造系統DB化） ----------

	case "request craft":
		handleRequestCraft(sess, player, npc, deps)
	case "confirm craft":
		handleConfirmCraft(sess, player, npc, deps)
	case "cancel craft":
		// 循環瀏覽下一個配方（ItemBlend 模板用）
		if player.PendingCraftNpcID != 0 && deps.ItemMaking != nil {
			nextIdx := player.PendingCraftIndex + 1
			recipes := deps.ItemMaking.GetByNpcID(player.PendingCraftNpcID)
			if nextIdx < len(recipes) {
				sendCraftItemBlend(sess, player, npc, deps, nextIdx)
			} else {
				// 已到最後一個配方，回到第一個
				sendCraftItemBlend(sess, player, npc, deps, 0)
			}
		} else {
			player.PendingCraftKey = ""
			player.PendingCraftNpcID = 0
			player.PendingCraftIndex = 0
			player.CraftTradeTick = 0
		}

	// "ent" 動作 — 多個 NPC 共用，依 NPC ID 分派
	// Java: C_NPCAction.java 對 "ent" 按 npcId 做 if/else
	case "ent":
		switch npc.NpcID {
		case 80085: // 幽靈之家管理人杜烏 → 鬼屋副本
			enterHauntedHouse(sess, player, deps)
		case 91002: // 寵物競速管理員
			if deps.PolyRace != nil {
				deps.PolyRace.Join(sess, player)
			}
		default: // NPC 71264 回憶蠟燭嚮導等 → 角色重置
			StartCharReset(sess, player, deps)
		}

	// ---------- 城堡管理 NPC 動作 ----------

	case "inex":
		// 查詢城堡資金（Java: S_ServerMessage 309）
		handleCastleInex(sess, player, deps)
	case "tax":
		// 開啟稅率設定 UI（Java: S_TaxRate）
		handleCastleTax(sess, player, deps)
	case "withdrawal":
		// 開啟寶庫領出視窗（Java: S_Drawal）
		handleCastleWithdrawal(sess, player, deps)
	case "cdeposit":
		// 開啟寶庫存入視窗（Java: S_Deposit）
		handleCastleDeposit(sess, player, deps)
	case "castlegate":
		// 城門修復（非攻城戰時）
		handleCastleGateRepair(sess, player, deps)
	case "openigate", "closeigate":
		// 請守門人開門、關門
		handleCastleGate(player, npc, strings.EqualFold(action, "openigate"), deps)
	case "askwartime":
		// 查詢攻城戰時間（Java: C_NPCAction.java:742）
		handleAskWarTime(sess, npc, deps)

	// Close dialog — empty string (原版 L1J 標準) 或 @dynamic 對話的具名 close
	// （客戶端 @dynamic 路徑下「離開」鈕用 action="cancel" / "close"，避免 action="" 的
	// 「沒掛 action」狀態與「明確關閉」歧義，詳見 handler/dynamic_dialog.go 註解）
	case "", "cancel", "close":
		// Do nothing — dialog closes

	default:
		// ---------- NPC 專屬動作（依 NPC ID 分派） ----------

		// 寵物比賽管理人（NPC 80088）— Java: Npc_PetWar.action()
		// 動作格式: "ent,,<amuletObjID>"（客戶端 petmatcher HTML 生成）
		if npc.NpcID == 80088 && strings.HasPrefix(lowerAction, "ent") {
			handlePetMatchEntry(sess, player, action, deps)
			return
		}

		// 排名 NPC（80026-80029）動作處理
		if isRankingNpc(npc.NpcID) {
			if handleRankingNpcAction(sess, player, objID, npc, action, deps) {
				return
			}
		}

		if npc.NpcID == slotNpcID {
			handleSlotNpc(sess, player, objID, lowerAction, deps)
			return
		}

		// 火龍窟副本（MISS-P2-016）— 三個 NPC 全部由 YAML+HTM 對話引擎處理：
		//   46180 漢          data/dialogs/46180_han/         (按鈕 a → 給漢的袋子)
		//   46181 愛德納斯    data/dialogs/46181_eldnas/      (按鈕 a → 入副本 148)
		//   46164 死亡騎士    data/dialogs/46164_death_knight/(按鈕 enter → 給 850)
		// 上面 TryDispatchAction 已處理，不需要 switch fallback。

		// Check teleport destinations (handles "teleport xxx" and other
		// action names like "Strange21", "goto battle ring", "a"/"b"/etc.)
		if deps.Teleports.Get(npc.NpcID, action) != nil {
			handleTeleport(sess, player, npc.NpcID, action, deps)
			return
		}

		// Check if this is a polymorph NPC form (data-driven from npc_services.yaml)
		if polyID := deps.NpcServices.GetPolyForm(lowerAction); polyID > 0 {
			handleNpcPoly(sess, player, polyID, deps)
			return
		}

		// 任務 NPC 動作（YAML 驅動的任務對話系統）
		if handleQuestNpcAction(sess, player, objID, npc.NpcID, action, deps) {
			return
		}

		// 物品升級合成（火神煉化合成系統 DB 化）
		// Java: L1UpgradeItem — 依 NPC ID + 動作字串查找升級定義
		if deps.ItemUpgrades != nil {
			if upg := deps.ItemUpgrades.Get(npc.NpcID, action); upg != nil {
				handleItemUpgrade(sess, player, upg, deps)
				return
			}
		}

		// 火神系統配方（NPC 專屬，action = A-Z, a1-a17）
		// Java: craftkey = npcid + action → L1BlendTable.getTemplate(craftkey) → ShowCraftHtml
		if deps.ItemMaking != nil && deps.Craft != nil {
			if recipe := deps.ItemMaking.GetByNpcAction(npc.NpcID, action); recipe != nil {
				handleCraftSelect(sess, player, npc, recipe, deps)
				return
			}
			// 簡易配方（無 NPC 綁定）：直接執行
			if recipe := deps.ItemMaking.Get(action); recipe != nil {
				deps.Craft.HandleCraftEntry(sess, player, npc, recipe, action)
				return
			}
		}

		deps.Log.Debug("unhandled NPC action",
			zap.String("action", action),
			zap.Int32("npc_id", npc.NpcID),
		)
	}
}

// handleShopBuy — player presses "Buy" — show items NPC sells.
// Sends S_SELL_LIST (opcode 70) = S_ShopSellList in Java (items NPC sells to player).
func handleShopBuy(sess *net.Session, npcID, objID int32, deps *Deps) {
	shop := shopFor(npcID, deps)
	if shop == nil || len(shop.SellingItems) == 0 {
		sendNoSell(sess, objID)
		return
	}

	w := packet.NewWriterWithOpcode(packet.S_OPCODE_SELL_LIST) // opcode 70
	w.WriteD(objID)
	w.WriteH(uint16(len(shop.SellingItems)))

	var taxRate int64
	if deps.Shop != nil {
		taxRate = int64(deps.Shop.TaxRate(deps.World.GetNpc(objID)))
	}

	for i, si := range shop.SellingItems {
		itemInfo := deps.Items.Get(si.ItemID)
		name := fmt.Sprintf("item#%d", si.ItemID)
		gfxID := int32(0)
		if itemInfo != nil {
			name = itemInfo.Name
			gfxID = itemInfo.InvGfx
		}

		// Append pack count to name if > 1
		if si.PackCount > 1 {
			name = fmt.Sprintf("%s (%d)", name, si.PackCount)
		}

		// 顯示含稅價，與實際扣款相同（Java: S_ShopSellList）
		price := si.SellingPrice + int32(int64(si.SellingPrice)*taxRate/100)

		w.WriteD(int32(i))      // order index
		w.WriteH(uint16(gfxID)) // inventory graphic ID
		w.WriteD(price)         // price
		w.WriteS(name)          // item name

		// Status bytes: show item stats (damage, AC, class restrictions) like Java
		if itemInfo != nil {
			status := buildShopStatusBytes(itemInfo)
			w.WriteC(byte(len(status)))
			w.WriteBytes(status)
		} else {
			w.WriteC(0)
		}
	}

	w.WriteH(0x0007) // currency type: 7 = adena

	sess.Send(w.Bytes())
}

// handleShopSell — player presses "Sell" — show items NPC will buy from player.
// Sends S_SHOP_SELL_LIST (opcode 65) with assessed prices for player's items.
func handleShopSell(sess *net.Session, npcID, objID int32, deps *Deps) {
	shop := shopFor(npcID, deps)
	if shop == nil || len(shop.PurchasingItems) == 0 {
		sendNoSell(sess, objID)
		return
	}

	player := deps.World.GetBySession(sess.ID)
	if player == nil || player.Inv == nil {
		sendNoSell(sess, objID)
		return
	}

	// Find sellable items in player's inventory
	type assessedItem struct {
		objectID int32
		price    int32
	}
	var items []assessedItem
	for _, invItem := range player.Inv.Items {
		price, ok := PurchasePrice(shop, invItem.ItemID, deps)
		if !ok {
			continue
		}
		if invItem.Equipped || invItem.EnchantLvl != 0 || invItem.Bless >= 128 {
			continue // skip equipped/enchanted/sealed
		}
		items = append(items, assessedItem{objectID: invItem.ObjectID, price: price})
	}

	if len(items) == 0 {
		sendNoSell(sess, objID)
		return
	}

	w := packet.NewWriterWithOpcode(packet.S_OPCODE_SHOP_SELL_LIST) // opcode 65
	w.WriteD(objID)
	w.WriteH(uint16(len(items)))
	for _, it := range items {
		w.WriteD(it.objectID)
		w.WriteD(it.price)
	}
	w.WriteH(0x0007) // currency: adena
	sess.Send(w.Bytes())
}

// handleYesNoResponse processes S_Message_YN dialog responses.
// Routes to trade or party accept/decline based on PendingYesNoType.
func handleYesNoResponse(sess *net.Session, player *world.PlayerInfo, accepted bool, deps *Deps) {
	msgType := player.PendingYesNoType
	data := player.PendingYesNoData
	player.PendingYesNoType = 0
	player.PendingYesNoData = 0

	switch msgType {
	case 252: // Trade confirmation
		handleTradeYesNo(sess, player, data, accepted, deps)
	case 729: // Call Clan（呼喚盟友）— 玩家接受盟主呼喚後傳送到盟主位置
		handleCallClanYesNo(sess, player, data, accepted, deps)
	case 748: // Mass Teleport（集體傳送術）— 接受後傳送到施法時暫存座標
		if accepted {
			TeleportPlayer(sess, player, player.TeleportX, player.TeleportY, player.TeleportMapID, player.TeleportHeading, deps)
		}
	}
}

func handleCallClanYesNo(sess *net.Session, player *world.PlayerInfo, callerID int32, accepted bool, deps *Deps) {
	if !accepted || player.Paralyzed || player.Sleeped || deps.World == nil {
		return
	}
	caller := deps.World.GetByCharID(callerID)
	if caller != nil && caller.ClanID == player.ClanID {
		// Java `C_Attr.callClan` 第 1226 行：傳送至 `leader.X + (rand%5 - rand%5), leader.Y + (rand%5 - rand%5)`
		// （`(int)(Math.random()*5)` ＝ 0..4），最終分佈 [-4..+4] 防止盟員疊在盟主同格上。
		dx := int32(world.RandInt(5) - world.RandInt(5))
		dy := int32(world.RandInt(5) - world.RandInt(5))
		TeleportPlayer(sess, player, caller.X+dx, caller.Y+dy, caller.MapID, 5, deps)
	}
}

func handleAllianceCallClanYesNo(sess *net.Session, player *world.PlayerInfo, callerID int32, accepted bool, deps *Deps) {
	if !accepted || player.Paralyzed || player.Sleeped || deps.World == nil {
		return
	}
	caller := deps.World.GetByCharID(callerID)
	if caller != nil && sameAlliance(player, caller, deps) {
		TeleportPlayer(sess, player, caller.X, caller.Y, caller.MapID, 5, deps)
	}
}

func sameAlliance(player, caller *world.PlayerInfo, deps *Deps) bool {
	if player.ClanID == 0 || caller.ClanID == 0 || deps.Alliances == nil {
		return false
	}
	alliance := deps.Alliances.GetAllianceByClan(player.ClanID)
	return alliance != nil && alliance.Contains(caller.ClanID)
}

// ========================================================================
//  NPC Service Handlers
// ========================================================================

// handleNpcHaste — Haste buffer NPC. Parameters from npc_services.yaml.
func handleNpcHaste(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, deps *Deps) {
	h := deps.NpcServices.Haste()
	if npc.NpcID != h.NpcID {
		return
	}
	applyHaste(sess, player, h.DurationSec, h.Gfx, deps)
	sendServerMessage(sess, h.MsgID)
}

// handleNpcActionZero — routes the "0" action based on NPC ID.
// Healer and cancellation NPC parameters from npc_services.yaml.
func handleNpcActionZero(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, objID int32, deps *Deps) {
	// Check if this NPC is a cancellation NPC
	cancel := deps.NpcServices.Cancel()
	if npc.NpcID == cancel.NpcID {
		if player.Level <= cancel.MaxLevel {
			cancelAllBuffs(player, deps)
			broadcastEffect(sess, player, cancel.Gfx, deps)
		}
		return
	}

	// Check if this NPC is a healer
	if healer := deps.NpcServices.GetHealer(npc.NpcID); healer != nil {
		deps.NpcSvc.NpcFullHeal(sess, player, npc.NpcID)
		return
	}

	// Unknown "0" action for this NPC — try showing dialog
	npcAction := deps.NpcActions.Get(npc.NpcID)
	if npcAction != nil && npcAction.NormalAction != "" {
		sendHypertext(sess, objID, npcAction.NormalAction)
	}
}

// handleNpcFullHeal — 委派給 NpcServiceSystem 處理 NPC 完整治療。
func handleNpcFullHeal(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, deps *Deps) {
	if deps.NpcSvc != nil {
		deps.NpcSvc.NpcFullHeal(sess, player, npc.NpcID)
	}
}

// handleNpcWeaponEnchant — 委派給 NpcServiceSystem 處理 NPC 武器附魔。
func handleNpcWeaponEnchant(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if deps.NpcSvc != nil {
		deps.NpcSvc.NpcWeaponEnchant(sess, player)
	}
}

// handleNpcArmorEnchant — 委派給 NpcServiceSystem 處理 NPC 防具附魔。
func handleNpcArmorEnchant(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if deps.NpcSvc != nil {
		deps.NpcSvc.NpcArmorEnchant(sess, player)
	}
}

// handleNpcPoly — 委派給 NpcServiceSystem 處理 NPC 變身。
func handleNpcPoly(sess *net.Session, player *world.PlayerInfo, polyID int32, deps *Deps) {
	if deps.NpcSvc != nil {
		deps.NpcSvc.NpcPoly(sess, player, polyID)
	}
}

// sendAdenaUpdate 發送金幣數量更新封包。
func sendAdenaUpdate(sess *net.Session, player *world.PlayerInfo) {
	adena := player.Inv.FindByItemID(world.AdenaItemID)
	if adena != nil {
		sendItemCountUpdate(sess, adena)
	}
	sendWeightUpdate(sess, player)
}

// SendAdenaUpdate 匯出 sendAdenaUpdate — 供 system 套件更新金幣顯示。
func SendAdenaUpdate(sess *net.Session, player *world.PlayerInfo) {
	sendAdenaUpdate(sess, player)
}

// SendCloseList 關閉 NPC 對話視窗。
// Java: S_CloseList → opcode 39 + writeD(objID) + writeS("")
func SendCloseList(sess *net.Session, objID int32) {
	sendHypertext(sess, objID, "")
}

// ========================================================================
//  Summon control — Java: L1ActionSummon.action()
// ========================================================================

// handleSummonAction processes summon control commands from the moncom dialog.
// Action strings: "aggressive", "defensive", "stay", "extend", "alert", "dismiss".
func handleSummonAction(sess *net.Session, player *world.PlayerInfo, sum *world.SummonInfo, action string, deps *Deps) {
	if action == "dismiss" {
		DismissSummon(sum, player, deps)
		refreshCompanion(sess, player, deps)
		return
	}
	commandCompanions(sess, player, action, deps)
	sendSummonMenu(sess, sum)
}

// handlePetAction 處理寵物視窗的命令。
func handlePetAction(sess *net.Session, player *world.PlayerInfo, pet *world.PetInfo, action string, deps *Deps) {
	if commandCompanions(sess, player, action, deps) {
		return
	}
	deps.PetLife.HandlePetAction(sess, player, pet, action)
	if action == "dismiss" {
		refreshCompanion(sess, player, deps)
	}
}

// commandCompanions 把攻擊、防禦、休息等命令下給主人全部的寵物與召喚獸（Java: L1PetInstance.onFinalAction）；
// 回報 false 代表 action 不是這種命令。
func commandCompanions(sess *net.Session, player *world.PlayerInfo, action string, deps *Deps) bool {
	switch action {
	case "aggressive", "defensive", "stay", "extend", "alert":
	default:
		return false
	}
	for _, sum := range deps.World.GetSummonsByOwner(player.CharID) {
		if !sum.Dead {
			commandSummon(sum, action)
		}
	}
	if deps.PetLife == nil {
		return true
	}
	for _, pet := range deps.World.GetPetsByOwner(player.CharID) {
		if !pet.Dead {
			deps.PetLife.HandlePetAction(sess, player, pet, action)
		}
	}
	return true
}

func commandSummon(sum *world.SummonInfo, action string) {
	switch action {
	case "aggressive":
		sum.Status = world.SummonAggressive
		return
	case "defensive":
		sum.Status = world.SummonDefensive
	case "stay":
		sum.Status = world.SummonRest
	case "extend":
		sum.Status = world.SummonExtend
	case "alert":
		sum.Status = world.SummonAlert
		sum.HomeX, sum.HomeY = sum.X, sum.Y
	}
	sum.AggroTarget = 0
}

// refreshCompanion 解散一隻之後，重送還在身邊的另一隻，主人的控制介面才會換過去。
func refreshCompanion(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if pets := deps.World.GetPetsByOwner(player.CharID); len(pets) > 0 {
		SendPetPack(sess, pets[0], true, player.Name)
		return
	}
	if sums := deps.World.GetSummonsByOwner(player.CharID); len(sums) > 0 {
		SendSummonPack(sess, sums[0], true, player.Name)
	}
}

// isNumericString returns true if s is a non-empty string of ASCII digits.
// Java: cmd.matches("[0-9]+") — used to detect summon selection responses.
func isNumericString(s string) bool {
	if len(s) == 0 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// ---------- 欄位開放專家 史奈普（NPC 81445）----------

const slotNpcID = 81445

// Java: C_NPCAction.java — npcId == 81445
// 動作 A = Lv76 戒指欄位（任務 79）
// 動作 B = Lv81 戒指欄位（任務 80）
// 動作 C = Lv85 護符欄位（任務 82，自訂功能）
func handleSlotNpc(sess *net.Session, player *world.PlayerInfo, npcObjID int32, action string, deps *Deps) {
	switch action {
	case "a": // Lv76 戒指欄（第3個戒指欄位）
		if player.IsQuestDone(79) {
			SendServerMessage(sess, 3254) // 已經開通
			return
		}
		player.PendingYesNoType = 3312
		player.PendingYesNoData = 76
		sendYesNoDialog(sess, 3312)

	case "b": // Lv81 戒指欄（第4個戒指欄位）
		if player.IsQuestDone(80) {
			SendServerMessage(sess, 3254) // 已經開通
			return
		}
		player.PendingYesNoType = 3313
		player.PendingYesNoData = 81
		sendYesNoDialog(sess, 3313)

	case "c": // Lv85 護符欄（自訂擴充欄位）
		if player.IsQuestDone(82) {
			SendServerMessage(sess, 3254) // 已經開通
			return
		}
		player.PendingYesNoType = 3590
		player.PendingYesNoData = 85
		sendYesNoDialog(sess, 3590)
	}
}

// ---------- 物品升級合成系統 ----------

// handleItemUpgrade 委派給 NpcServiceSystem 處理物品升級合成。
func handleItemUpgrade(sess *net.Session, player *world.PlayerInfo, upg *data.ItemUpgrade, deps *Deps) {
	if deps.NpcSvc != nil {
		deps.NpcSvc.NpcUpgrade(sess, player, upg)
	}
}

// handlePetMatchEntry 處理寵物比賽報名（NPC 80088）。
// Java: Npc_PetWar.action() — cmd = "ent,,<amuletObjID>"。
func handlePetMatchEntry(sess *net.Session, player *world.PlayerInfo, action string, deps *Deps) {
	if deps.PetMatch == nil {
		return
	}

	// 解析動作字串："ent,,<amuletObjID>"
	parts := strings.Split(action, ",")
	if len(parts) < 3 {
		return
	}
	amuletObjID := parseInt32(parts[2])
	if amuletObjID <= 0 {
		return
	}

	// 驗證物品存在於玩家背包
	collarItem := player.Inv.FindByObjectID(amuletObjID)
	if collarItem == nil {
		return
	}

	if !deps.PetMatch.EnterPetMatch(sess, player, amuletObjID) {
		// EnterPetMatch 內部已發送錯誤訊息
	}
}

// --- 投石車 NPC 動作 ---

// catapultHTMLMap 投石車 NPC ID → 對話 HTML ID（Java: ckenta/ckentd/cgirana/cgirand/corca/corcd）。
var catapultHTMLMap = map[int32]string{
	90327: "ckenta", 90328: "ckenta",
	90329: "ckentd", 90330: "ckentd",
	90331: "cgirana", 90332: "cgirana",
	90333: "cgirand", 90334: "cgirand",
	90335: "corca", 90336: "corca",
	90337: "corcd",
}

// handleCatapultAction 投石車 NPC 動作分派。
// Java: C_NPCAction.java:3625-3727。
func handleCatapultAction(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, action string, deps *Deps) {
	// 檢查攻城戰是否進行中
	castleID := deps.Castle.GetCastleIDByNpcLocation(npc.X, npc.Y, npc.MapID)
	if castleID == 0 || !deps.Castle.IsWarNow(castleID) {
		SendServerMessage(sess, 3683) // 攻城戰未進行
		return
	}

	// 必須是君主（血盟盟主或聯盟君主）
	if !world.IsClanLord(player.ClanRank) {
		SendServerMessage(sess, 2498) // 只有血盟君主才可
		return
	}

	// 檢查操作權限：攻擊方投石車只有宣戰方可用，防守方只有守城方可用
	ci := deps.Castle.GetCastle(castleID)
	if ci == nil {
		return
	}
	isAttacker := deps.Castle.IsCatapultAttacker(npc.NpcID)
	if isAttacker {
		// 攻擊方投石車 → 玩家必須是宣戰方（非城盟）
		if ci.OwnerClanID != 0 && player.ClanID == ci.OwnerClanID {
			SendServerMessage(sess, 3681) // 守城方不可用攻擊投石車
			return
		}
	} else {
		// 防守方投石車 → 玩家必須是城盟
		if ci.OwnerClanID == 0 || player.ClanID != ci.OwnerClanID {
			SendServerMessage(sess, 3682) // 攻擊方不可用防守投石車
			return
		}
	}

	// 初次點擊（action 為空或 "0"）→ 開啟對話 HTML
	if action == "" || action == "0" {
		htmlID, ok := catapultHTMLMap[npc.NpcID]
		if !ok {
			return
		}
		sendHypertext(sess, npc.ID, htmlID)
		return
	}

	// 砲彈發射指令（"0-N" 或 "1-N"）
	deps.Castle.HandleCatapultAction(sess, player, npc, action)
}

// --- 攻城戰時間查詢 ---

// guardCastleMap 近衛兵 NPC ID → 城堡 ID + HTML ID 映射。
// Java: C_NPCAction.java:742-772。
var guardCastleMap = map[int32]struct {
	castleID int32
	htmlID   string
}{
	60514: {1, "ktguard7"},  // 肯特
	60560: {2, "orcguard7"}, // 妖魔
	60552: {3, "wdguard7"},  // 風木
	60524: {4, "grguard7"},  // 奇巖
	60525: {4, "grguard7"},  // 奇巖
	60529: {4, "grguard7"},  // 奇巖
	70857: {5, "heguard7"},  // 海音
	60530: {6, "dcguard7"},  // 侏儒
	60531: {6, "dcguard7"},  // 侏儒
	60533: {7, "adguard7"},  // 亞丁
	60534: {7, "adguard7"},  // 亞丁
	81156: {8, "dfguard3"},  // 狄亞得
}

// handleAskWarTime 處理 askwartime NPC 動作（查詢攻城戰時間）。
// Java: C_NPCAction.java:742 — 依 NPC ID 查城堡 → makeWarTimeStrings → 發送 HTML。
func handleAskWarTime(sess *net.Session, npc *world.NpcInfo, deps *Deps) {
	entry, ok := guardCastleMap[npc.NpcID]
	if !ok {
		return
	}

	if deps.Castle == nil {
		return
	}
	ci := deps.Castle.GetCastle(entry.castleID)
	if ci == nil {
		return
	}

	// Java makeWarTimeStrings: 格式化攻城時間為字串陣列
	warTime := ci.WarTime
	year := strconv.Itoa(warTime.Year())
	month := strconv.Itoa(int(warTime.Month()))
	day := strconv.Itoa(warTime.Day())
	hour := strconv.Itoa(warTime.Hour())
	minute := strconv.Itoa(warTime.Minute())

	var htmldata []string
	if entry.castleID == 2 {
		// 妖魔城：5 個元素（無空前綴）
		htmldata = []string{year, month, day, hour, minute}
	} else {
		// 其他城堡：6 個元素（首元素為空）
		htmldata = []string{"", year, month, day, hour, minute}
	}

	sendHypertextWithData(sess, npc.ID, entry.htmlID, htmldata)
}

package handler

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// HandleEnterWorld processes C_ENTER_WORLD (opcode 137).
// Packet order matches Java: LoginGame → InvList → OwnCharStatus → MapID → OwnCharPack → SPMR → Weather
func HandleEnterWorld(sess *net.Session, r *packet.Reader, deps *Deps) {
	charName := r.ReadS()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Load and validate character
	ch, err := deps.CharRepo.LoadByName(ctx, charName)
	if err != nil || ch == nil {
		deps.Log.Warn("進入世界: 找不到角色", zap.String("name", charName))
		sess.Close()
		return
	}
	if ch.AccountName != sess.AccountName {
		deps.Log.Warn("進入世界: 帳號不符",
			zap.String("char", charName),
			zap.String("account", sess.AccountName),
		)
		sess.Close()
		return
	}

	// 比歷史最高等級低太多時拒絕登入（Java C_LoginToServer 步驟 5：LevelDownRange）
	if LevelDownExceeded(ch.HighLevel, ch.Level, deps) {
		deps.Log.Info("登入拒絕：超出降級容忍範圍",
			zap.String("char", charName), zap.Int16("high_level", ch.HighLevel), zap.Int16("level", ch.Level))
		sess.Close()
		return
	}

	sess.CharName = charName
	sess.SetState(packet.StateInWorld)

	// 死亡狀態自動復活：客戶端死亡時可能自動關閉，導致角色卡在死亡位置 HP=0。
	// 重新登入時若 HP <= 0，自動傳送到附近村莊並補滿基礎 HP/MP/飽食度。
	// Java C_Restart 復活行為等效（pc.setCurrentHp(pc.getLevel()), set_food(40)）。
	// 在特定地圖（船、試煉之塔、副本等）登出，登入時移到指定位置（Java: getback_restart）
	if loc, ok := deps.LoginRelocations.Get(ch.MapID); ok && ch.HP > 0 {
		ch.X, ch.Y, ch.MapID = loc.X, loc.Y, loc.MapID
	}

	revivedOnLogin := ch.HP <= 0
	if revivedOnLogin {
		oldX, oldY, oldMap := ch.X, ch.Y, ch.MapID
		loc := deps.Scripting.GetRespawnLocation(int(ch.MapID))
		if loc != nil {
			ch.X = int32(loc.X)
			ch.Y = int32(loc.Y)
			ch.MapID = int16(loc.Map)
		} else {
			ch.X, ch.Y, ch.MapID = 33084, 33391, 4 // fallback: 王城
		}
		ch.HP = int32(ch.Level)
		if ch.HP < 1 {
			ch.HP = 1
		}
		ch.MP = int32(ch.Level / 2)
		if ch.MP < 0 {
			ch.MP = 0
		}
		ch.Food = 40
		deps.Log.Info("死亡狀態登入自動復活",
			zap.String("name", ch.Name),
			zap.Int32("oldX", oldX), zap.Int32("oldY", oldY), zap.Int16("oldMap", oldMap),
			zap.Int32("newX", ch.X), zap.Int32("newY", ch.Y), zap.Int16("newMap", ch.MapID),
		)
	}

	if deps.Castle != nil && ch.AccessLevel < 200 { // 攻城時不能在別人的城堡裡上線
		if x, y, mapID, ok := deps.Castle.LoginExit(ch.ClanID, ch.X, ch.Y, ch.MapID); ok {
			ch.X, ch.Y, ch.MapID = x, y, mapID
		}
	}
	if ch.HellTime > 0 { // 刑期未滿的回到地獄
		ch.X, ch.Y, ch.MapID = HellX, HellY, HellMapID
	}

	deps.Log.Info(fmt.Sprintf("角色進入世界  帳號=%s  角色=%s", sess.AccountName, charName))

	// Register player in world state
	player := &world.PlayerInfo{
		SessionID:    sess.ID,
		Session:      sess,
		CharID:       ch.ID,
		Name:         ch.Name,
		X:            ch.X,
		Y:            ch.Y,
		MapID:        ch.MapID,
		Heading:      ch.Heading,
		ClassID:      ch.ClassID,
		Sex:          ch.Sex,
		ClassType:    ch.ClassType,
		Level:        ch.Level,
		Lawful:       ch.Lawful,
		Title:        ch.Title,
		ClanID:       ch.ClanID,
		ClanName:     ch.ClanName,
		ClanRank:     ch.ClanRank,
		HP:           ch.HP,
		MaxHP:        ch.MaxHP,
		MP:           ch.MP,
		MaxMP:        ch.MaxMP,
		Str:          ch.Str,
		Dex:          ch.Dex,
		Con:          ch.Con,
		Wis:          ch.Wis,
		Intel:        ch.Intel,
		Cha:          ch.Cha,
		Exp:          int32(ch.Exp),
		BonusStats:   ch.BonusStats,
		ElixirStats:  ch.ElixirStats,
		Food:         ch.Food, // 從 DB 載入飽食度
		FoodFullTime: -1,      // 還沒吃飽
		AccessLevel:  ch.AccessLevel,
		PKCount:      ch.PKCount,
		LastPK:       ch.LastPK,
		LastElfPK:    ch.LastElfPK,
		HellTime:     ch.HellTime,
		HomeTownID:   ch.HomeTownID,
		Contribution: ch.Contribution,
		TownPay:      ch.TownPay,
		PartnerID:    ch.PartnerID,
		HighLevel:    ch.HighLevel,
		ExpRes:       ch.ExpRes,
		ElfAttr:      ch.ElfAttr,
		Karma:        ch.Karma,
		AttackView:   damageNumbersEnabled(deps), // Java: is_attack_view 預設啟用浮動傷害數字
		Inv:          world.NewInventory(),
	}
	player.SetInitial(charcalc.InitialStatsFrom(ch.InitialStats))
	if player.Food >= 225 { // 已經吃飽的，從登入開始累積生存吶喊（Java: setCryOfSurvivalTime）
		player.FoodFullTime = time.Now().Unix()
	}
	// 載入帳號的倉庫密碼與權限。GM 權限可設在帳號或角色上，取較高者。
	if deps.AccountRepo != nil {
		acct, acctErr := deps.AccountRepo.Load(ctx, sess.AccountName)
		if acctErr == nil && acct != nil {
			player.WarehousePassword = acct.WarehousePassword
			player.AccessLevel = max(player.AccessLevel, acct.AccessLevel)
		}
	}

	// 任一項角色資料讀取失敗就中斷登入：帶著空白資料進遊戲，下次存檔會整批覆蓋原本的內容。
	// 必須在 AddPlayer 之前，斷線時才不會把這份不完整的資料存回去。
	buffRows, err := loadCharacterData(player, deps)
	if err != nil {
		deps.Log.Error("進入世界: 載入角色資料失敗", zap.String("name", player.Name), zap.Error(err))
		sess.Close()
		return
	}

	player.ShowID = SceneOn(player, player.MapID, deps) // 在旅館房間裡登入
	deps.World.AddPlayer(player)
	deps.ItemFlow.Baseline(player)
	onlineCtx, cancelOnline := context.WithTimeout(context.Background(), loginDBTimeout)
	if err := deps.CharRepo.SetOnline(onlineCtx, player.CharID, true); err != nil { // 只是給後台看的紀錄，失敗不擋登入
		deps.Log.Error("記錄角色上線失敗", zap.String("name", player.Name), zap.Error(err))
	}
	cancelOnline()

	// 死亡復活時標記 dirty，確保新位置與 HP 立刻被 batch save 持久化（避免再次崩潰仍卡舊位置）
	if revivedOnLogin {
		player.Dirty = true
	}

	// Load buddy list from DB
	loadBuddiesFromDB(player, deps)

	// Load exclude/block list from DB
	loadExcludesFromDB(player, deps)

	// 初始化裝備屬性（偵測套裝 + 設定基礎 AC + 計算裝備加成）
	if deps.Equip != nil {
		deps.Equip.InitEquipStats(player)
	}

	// Restore persisted buffs (including polymorph state)
	loadAndRestoreBuffs(player, deps, buffRows)

	// --- 發送初始化封包（順序參考 Java C_LoginToServer）---

	// 1. S_ENTER_WORLD_CHECK (opcode 223) — LoginToGame
	sendLoginGame(sess, ch.ClanID, ch.ID)

	// 2. S_ADD_INVENTORY_BATCH (opcode 5) — 背包列表
	sendInvList(sess, player.Inv, deps.Items)

	// 2b. 已開通的擴充裝備欄位（S_CharReset type=67）與已裝備欄位（S_EquipmentSlot, opcode 64 sub-type 0x42）。
	// 必須在 S_STATUS 之前：Java C_LoginToServer 是 setEquipments() 在 S_OwnCharStatus 之前；
	// 裝備欄位封包排在狀態之後，客戶端的防禦顯示會被洗成 0。
	sendUnlockedSlotExpansions(sess, player)
	if deps.Equip != nil {
		deps.Equip.SendEquipList(sess, player)
	}

	// 3. S_STATUS (opcode 8) — 角色狀態（使用 PlayerInfo 即時數據）
	sendPlayerStatus(sess, player)

	// 4. S_WORLD (opcode 206) — 地圖 ID（依 map_list.yaml underwater 設定送水的旗標）
	sendMapIDForPlayer(sess, player, ch.MapID, deps)

	// 5. S_PUT_OBJECT (opcode 87) — 自己角色外觀（支援變身 GFX）
	sendOwnCharPack(sess, ch, player.CurrentWeapon, PlayerGfx(player))
	if player.Invisible { // 穿著隱身斗篷登入
		SendInvisible(sess, player.CharID, true)
	}

	// 6. S_MAGIC_STATUS (opcode 37) — SP/MR（含裝備 + buff）
	sendMagicStatus(sess, byte(player.SP), uint16(player.MR))

	// 7. S_WEATHER (opcode 115)
	sendWeather(sess, deps.World.Weather)

	// 8. S_ABILITY_SCORES (opcode 174) — AC + 屬性抗性
	sendAbilityScores(sess, player)

	// 9. S_SkillList (opcode 164) — 已學魔法
	if deps.Skills != nil {
		var spells []*data.SkillInfo
		for _, sid := range player.KnownSpells {
			if sk := deps.Skills.Get(sid); sk != nil {
				spells = append(spells, sk)
			}
		}
		sendSkillList(sess, spells)
	}

	// 10. 已儲存書籤
	SendAllBookmarks(sess, player.Bookmarks)

	// 11. 角色設定（F5-F12 快捷鍵、UI 位置）
	loadAndSendCharConfig(sess, ch.ID, deps)

	// 11b. S_CharResetInfo (opcode 64, sub-type 0x04) — 角色屬性配點資訊
	SendInitialGrowth(sess, player)

	// 12. 血盟資訊
	if player.ClanID > 0 {
		sendClanName(sess, player.CharID, player.ClanName, player.ClanID, true)
		clan := deps.World.Clans.GetClan(player.ClanID)
		if clan != nil {
			sendPledgeEmblemStatus(sess, int(clan.EmblemStatus))
		}
		sendClanAttention(sess)
	}

	announceLogin(player, deps)

	// 12b. S_Karma — 善惡值
	SendKarma(sess, player.Karma)

	// 12c. 推薦血盟的提示
	sendClanHint(sess, player, deps)

	// 13. 屬性配點對話框（等級 51+）
	if CanAllocStat(player) {
		sendRaiseAttrDialog(sess, player.CharID)
	}

	// 初始化 Known 集合（VisibilitySystem 用於 AOI diff）
	player.Known = world.NewKnownEntities()

	// 初始化限時地圖計時器
	if player.MapTimeUsed == nil {
		player.MapTimeUsed = make(map[int]int)
	}

	// 檢查是否在限時地圖中（斷線重連場景）
	OnEnterTimedMap(sess, player, player.MapID, deps)

	// --- 發送附近玩家（AOI）+ 封鎖格子 + 填入 Known ---
	nearby := deps.World.GetNearbyPlayersInShow(ch.X, ch.Y, ch.MapID, sess.ID, player.ShowID)
	for _, other := range nearby {
		if player.CanSee(other) {
			ShowPlayer(player, other, deps.World)
			player.Known.Players[other.CharID] = world.KnownPos{X: other.X, Y: other.Y}
		}
		if other.CanSee(player) {
			ShowPlayer(other, player, deps.World)
		}
	}

	// --- 發送附近 NPC + 封鎖格子 + 填入 Known ---
	nearbyNpcs := deps.World.GetNearbyNpcsInShow(ch.X, ch.Y, ch.MapID, player.ShowID)
	for _, npc := range nearbyNpcs {
		SendNpcPack(sess, npc)
		player.Known.Npcs[npc.ID] = world.KnownPos{X: npc.X, Y: npc.Y}
	}

	// --- 發送附近寵伴 + 封鎖格子 + 填入 Known ---
	nearbySum := deps.World.GetNearbySummonsInShow(ch.X, ch.Y, ch.MapID, player.ShowID)
	for _, sum := range nearbySum {
		isOwner := sum.OwnerCharID == player.CharID
		masterName := ""
		if master := deps.World.GetByCharID(sum.OwnerCharID); master != nil {
			masterName = master.Name
		}
		SendSummonPack(sess, sum, isOwner, masterName)
		player.Known.Summons[sum.ID] = world.KnownPos{X: sum.X, Y: sum.Y}
	}
	nearbyDolls := deps.World.GetNearbyDollsInShow(ch.X, ch.Y, ch.MapID, player.ShowID)
	for _, doll := range nearbyDolls {
		masterName := ""
		if master := deps.World.GetByCharID(doll.OwnerCharID); master != nil {
			masterName = master.Name
		}
		SendDollPack(sess, doll, masterName)
		player.Known.Dolls[doll.ID] = world.KnownPos{X: doll.X, Y: doll.Y}
	}
	nearbyHierarchs := deps.World.GetNearbyHierarchsInShow(ch.X, ch.Y, ch.MapID, player.ShowID)
	for _, h := range nearbyHierarchs {
		masterName := ""
		if master := deps.World.GetByCharID(h.OwnerCharID); master != nil {
			masterName = master.Name
		}
		SendHierarchPack(sess, h, masterName)
		player.Known.Hierarchs[h.ID] = world.KnownPos{X: h.X, Y: h.Y}
	}
	nearbyFollowers := deps.World.GetNearbyFollowersInShow(ch.X, ch.Y, ch.MapID, player.ShowID)
	for _, f := range nearbyFollowers {
		SendFollowerPack(sess, f)
		player.Known.Followers[f.ID] = world.KnownPos{X: f.X, Y: f.Y}
	}
	nearbyPets := deps.World.GetNearbyPetsInShow(ch.X, ch.Y, ch.MapID, player.ShowID)
	for _, pet := range nearbyPets {
		isOwner := pet.OwnerCharID == player.CharID
		masterName := ""
		if master := deps.World.GetByCharID(pet.OwnerCharID); master != nil {
			masterName = master.Name
		}
		SendPetPack(sess, pet, isOwner, masterName)
		player.Known.Pets[pet.ID] = world.KnownPos{X: pet.X, Y: pet.Y}
	}

	// --- 發送附近地面物品 + 填入 Known ---
	nearbyGnd := deps.World.GetNearbyGroundItemsInShow(ch.X, ch.Y, ch.MapID, player.ShowID)
	for _, g := range nearbyGnd {
		SendDropItem(sess, g)
		player.Known.GroundItems[g.ID] = world.KnownPos{X: g.X, Y: g.Y}
	}

	// --- 發送附近門 + 填入 Known ---
	nearbyEffects := deps.World.GetNearbyGroundEffectsInShow(ch.X, ch.Y, ch.MapID, player.ShowID)
	for _, effect := range nearbyEffects {
		SendGroundEffectPack(sess, effect)
		player.Known.GroundEffects[effect.ID] = world.KnownPos{X: effect.X, Y: effect.Y}
	}

	nearbyDoors := deps.World.GetNearbyDoors(ch.X, ch.Y, ch.MapID)
	for _, d := range nearbyDoors {
		SendDoorPerceive(sess, d)
		player.Known.Doors[d.ID] = world.KnownPos{X: d.X, Y: d.Y}
	}

	// Mark player tile as impassable (for NPC pathfinding, matching Java)
	if deps.MapData != nil {
		deps.MapData.SetImpassable(player.MapID, player.X, player.Y, true)
	}

	// --- 恢復 buff 圖示（必須在所有初始化封包之後）---
	sendRestoredBuffIcons(player, deps)

	// 光源（Java C_LoginToServer: pc.turnOnOffLight()）
	player.LightSize = CalcPlayerLight(player)
	sendLight(sess, player.CharID, player.LightSize)

	// 城主皇冠標誌（Java: C_LoginToServer → S_CastleMaster）
	if castleID := lordCastle(player, deps.World); castleID != 0 {
		SendCastleMaster(sess, castleID, player.CharID)
	}

	// 攻城戰進行中通知（Java: C_LoginToServer → L1War.checkCastleWar）
	if deps.War != nil {
		deps.War.CheckCastleWar(sess)
	}

	// 新手保護圖示（Java C_LoginToServer: checkNoviceType）
	player.HighLevel = max(player.HighLevel, player.Level)
	UpdateNoviceStatus(player, deps)

	SendHellTime(player)

	for _, line := range deps.Config.Announcement.Login {
		SendSystemMessage(sess, line)
	}

	// 防禦、抗性、魔防最後再送一次，必須排在其他所有初始化封包（裝備欄位、buff 圖示、光源…）之後。
	// 全身穿裝備登入後防禦顯示 0，要再穿脫一件裝備才正常：穿脫裝備是在那些封包之後才重送狀態，
	// 所以登入時也在最後補送一次，讓客戶端最後收到的是計入裝備與 buff 的數值。
	sendPlayerStatus(sess, player)
	sendAbilityScores(sess, player)
	sendMagicStatus(sess, byte(player.SP), uint16(player.MR))

	// S_GameTime — 最後發送，避免干擾客戶端初始化
	sendGameTime(sess, world.GameTimeNow().Seconds())
}

func sendLoginGame(sess *net.Session, clanID int32, clanMemberID int32) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ENTER_WORLD_CHECK)
	w.WriteC(0x03) // language
	if clanID > 0 {
		w.WriteD(clanMemberID) // clan member ID — must be non-zero for client to recognize clan membership
	} else {
		w.WriteC(0x53)
		w.WriteC(0x01)
		w.WriteC(0x00)
		w.WriteC(0x8b)
	}
	w.WriteC(0x9c) // unknown
	w.WriteC(0x1f) // unknown
	sess.Send(w.Bytes())
}

// loadCharacterData 讀取會在存檔時整批覆蓋的角色資料，回傳待恢復的 buff。
func loadCharacterData(player *world.PlayerInfo, deps *Deps) ([]persist.BuffRow, error) {
	for _, load := range []func(*world.PlayerInfo, *Deps) error{
		loadInventoryFromDB,
		loadBookmarksFromDB,
		loadKnownSpellsFromDB,
		loadMapTimesFromDB,
		loadQuestsFromDB, // 已完成任務（欄位開通等）
	} {
		if err := load(player, deps); err != nil {
			return nil, err
		}
	}
	if deps.BuffRepo == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := deps.BuffRepo.LoadByCharID(ctx, player.CharID)
	if err != nil {
		return nil, fmt.Errorf("載入 buff: %w", err)
	}
	return rows, nil
}

// loadInventoryFromDB 載入背包與裝備。起始金幣在建角時發放，這裡不補發。
func loadInventoryFromDB(player *world.PlayerInfo, deps *Deps) error {
	if deps.ItemRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		items, err := deps.ItemRepo.LoadByCharID(ctx, player.CharID)
		if err != nil {
			return fmt.Errorf("載入背包: %w", err)
		} else if len(items) > 0 {
			for _, row := range items {
				itemInfo := deps.Items.Get(row.ItemID)
				if itemInfo == nil {
					continue
				}
				// 伺服器在副本進行中關閉時來不及刪除副本專用道具；登入一定不在副本裡，直接不載入
				if deps.QuestWorld != nil && deps.QuestWorld.IsDungeonItem(row.ItemID) {
					continue
				}
				stackable := itemInfo.Stackable || row.ItemID == world.AdenaItemID
				invItem := player.Inv.AddItemWithID(
					row.ObjID, // preserve persisted ObjectID for shortcut bar stability (0 → generate new)
					row.ItemID, row.Count, itemInfo.Name, itemInfo.InvGfx,
					itemInfo.Weight, stackable, byte(row.Bless),
				)
				invItem.EnchantLvl = int8(row.EnchantLvl)
				invItem.Identified = row.Identified
				invItem.UseType = itemInfo.UseTypeID
				invItem.Durability = int8(row.Durability)
				invItem.AttrEnchantKind = int8(row.AttrEnchantKind)
				invItem.AttrEnchantLevel = int8(row.AttrEnchantLevel)
				invItem.Acc = world.AccessoryBonusFrom(row.AccBonus)
				invItem.InnKeyID = row.InnKeyID
				invItem.InnNpcID = row.InnNpcID
				invItem.InnHall = row.InnHall
				invItem.InnDueTime = row.InnDueTime
				invItem.ChargeCount = row.ChargeCount
				invItem.LastUsedAt = row.LastUsedAt
				invItem.RemainTime = row.RemainTime
				// 自動修復：migration 前的魔杖 ChargeCount=0（DB default），恢復為最大充能
				if invItem.ChargeCount == 0 && itemInfo.MaxChargeCount > 0 {
					invItem.ChargeCount = int16(itemInfo.MaxChargeCount)
				}
				if row.Equipped && row.EquipSlot > 0 {
					invItem.Equipped = true
					slot := world.EquipSlot(row.EquipSlot)
					player.Equip.Set(slot, invItem)
					if slot == world.SlotWeapon {
						player.CurrentWeapon = world.WeaponVisualID(itemInfo.Type)
					}
				}
			}
		}
	}
	return nil
}

// loadBookmarksFromDB loads saved bookmarks from the JSONB column.
func loadBookmarksFromDB(player *world.PlayerInfo, deps *Deps) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	rows, err := deps.CharRepo.LoadBookmarks(ctx, player.Name)
	if err != nil {
		return fmt.Errorf("載入書籤: %w", err)
	}
	for _, row := range rows {
		player.Bookmarks = append(player.Bookmarks, world.Bookmark{
			ID:    row.ID,
			Name:  row.Name,
			X:     row.X,
			Y:     row.Y,
			MapID: row.MapID,
		})
	}
	return nil
}

// loadKnownSpellsFromDB loads saved known spells from the JSONB column.
func loadKnownSpellsFromDB(player *world.PlayerInfo, deps *Deps) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	spells, err := deps.CharRepo.LoadKnownSpells(ctx, player.Name)
	if err != nil {
		return fmt.Errorf("載入魔法書: %w", err)
	}
	player.KnownSpells = playerSpells(spells, deps.Skills)
	return nil
}

// playerSpells 把學到怪物專用版本的魔法換回玩家的同名魔法。舊版的技能書會教錯：
// 極道落雷、地裂術、龍捲風、震裂術學到的是怪物用的，客戶端放不出來。
func playerSpells(known []int32, skills *data.SkillTable) []int32 {
	if skills == nil {
		return known
	}
	fixed := make([]int32, 0, len(known))
	for _, id := range known {
		if s := skills.Get(id); s != nil {
			id = skills.GetByName(s.Name).SkillID
		}
		if !slices.Contains(fixed, id) {
			fixed = append(fixed, id)
		}
	}
	return fixed
}

// loadMapTimesFromDB 從 JSONB 欄位載入限時地圖已使用時間。
func loadMapTimesFromDB(player *world.PlayerInfo, deps *Deps) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	mt, err := deps.CharRepo.LoadMapTimes(ctx, player.Name)
	if err != nil {
		return fmt.Errorf("載入限時地圖時間: %w", err)
	}
	if mt != nil {
		player.MapTimeUsed = mt
	}
	return nil
}

// SendMapID 匯出 sendMapID — 供 system 套件發送地圖切換封包。
func SendMapID(sess *net.Session, mapID uint16, underwater bool) {
	sendMapID(sess, mapID, underwater)
}

// sendMapIDForPlayer 從 MapData 查詢 underwater 設定後發送 S_MapID。
// 若玩家有 WaterOff 旗標則強制不送水的旗標。
func sendMapIDForPlayer(sess *net.Session, player *world.PlayerInfo, mapID int16, deps *Deps) {
	underwater := false
	if deps != nil && deps.MapData != nil {
		if info := deps.MapData.GetInfo(mapID); info != nil {
			underwater = info.Underwater
		}
	}
	if player != nil && player.WaterOff {
		underwater = false
	}
	sendMapID(sess, uint16(mapID), underwater)
}

// SendMapIDForPlayer 匯出版 — 供 system 套件呼叫。
func SendMapIDForPlayer(sess *net.Session, player *world.PlayerInfo, mapID int16, deps *Deps) {
	sendMapIDForPlayer(sess, player, mapID, deps)
}

func sendMapID(sess *net.Session, mapID uint16, underwater bool) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_WORLD)
	w.WriteH(mapID)
	if underwater {
		w.WriteC(1)
	} else {
		w.WriteC(0)
	}
	w.WriteD(0)
	w.WriteD(0)
	w.WriteD(0)
	sess.Send(w.Bytes())
}

// sendOwnCharPack sends S_PUT_OBJECT (opcode 87) for the player's own character.
// Status byte uses 0x04 (bit 2 = PC flag) matching Java S_OwnCharPack.
// gfxID: use PlayerGfx(player) to support polymorph appearance on login.
func sendOwnCharPack(sess *net.Session, ch *persist.CharacterRow, currentWeapon byte, gfxID int32) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_PUT_OBJECT)
	w.WriteH(uint16(ch.X))
	w.WriteH(uint16(ch.Y))
	w.WriteD(ch.ID)
	w.WriteH(uint16(gfxID))
	w.WriteC(currentWeapon) // current weapon
	w.WriteC(byte(ch.Heading))
	w.WriteC(0) // light size
	w.WriteC(0) // move speed
	w.WriteD(1) // unknown (always 1)
	w.WriteH(uint16(ch.Lawful))
	w.WriteS(ch.Name)
	w.WriteS(ch.Title)
	w.WriteC(0x04) // status flags: bit 2 = PC
	w.WriteD(0)    // clan emblem ID
	w.WriteS(ch.ClanName)
	w.WriteS("") // null
	// Clan rank: rank << 4 if rank > 0, else 0xb0
	if ch.ClanRank > 0 {
		w.WriteC(byte(ch.ClanRank << 4))
	} else {
		w.WriteC(0xb0)
	}
	w.WriteC(0xff) // party HP (0xff = not in party)
	w.WriteC(0x00) // third speed
	w.WriteC(0x00) // PC = 0
	w.WriteC(0x00) // unknown
	w.WriteC(0xff) // unknown
	w.WriteC(0xff) // unknown
	w.WriteS("")   // null
	w.WriteC(0x00) // unknown
	sess.Send(w.Bytes())
}

// loadAndRestoreBuffs restores persisted buffs' stats/flags silently.
// NO PACKETS are sent here — call sendRestoredBuffIcons after init packets are done.
// Called after applyEquipStats so stat deltas stack correctly on top of equipment.
func loadAndRestoreBuffs(player *world.PlayerInfo, deps *Deps, rows []persist.BuffRow) {
	if deps.BuffRepo == nil {
		return
	}

	if len(rows) == 0 {
		return
	}

	for i := range rows {
		row := &rows[i]
		if row.RemainingTime <= 0 {
			continue // expired
		}
		if skipRestoredMoveSpeedBuffForHasteItem(player, row.SkillID, row.SetMoveSpeed) {
			continue
		}

		buff := &world.ActiveBuff{
			SkillID:       row.SkillID,
			TicksLeft:     row.RemainingTime * 5, // seconds → ticks (200ms each)
			DeltaAC:       row.DeltaAC,
			DeltaStr:      row.DeltaStr,
			DeltaDex:      row.DeltaDex,
			DeltaCon:      row.DeltaCon,
			DeltaWis:      row.DeltaWis,
			DeltaIntel:    row.DeltaIntel,
			DeltaCha:      row.DeltaCha,
			DeltaMaxHP:    row.DeltaMaxHP,
			DeltaMaxMP:    row.DeltaMaxMP,
			DeltaHitMod:   row.DeltaHitMod,
			DeltaDmgMod:   row.DeltaDmgMod,
			DeltaSP:       row.DeltaSP,
			DeltaMR:       row.DeltaMR,
			DeltaHPR:      row.DeltaHPR,
			DeltaMPR:      row.DeltaMPR,
			DeltaBowHit:   row.DeltaBowHit,
			DeltaBowDmg:   row.DeltaBowDmg,
			DeltaFireRes:  row.DeltaFireRes,
			DeltaWaterRes: row.DeltaWaterRes,
			DeltaWindRes:  row.DeltaWindRes,
			DeltaEarthRes: row.DeltaEarthRes,
			DeltaDodge:    row.DeltaDodge,
			SetMoveSpeed:  row.SetMoveSpeed,
			SetBraveSpeed: row.SetBraveSpeed,
		}
		switch buff.SkillID {
		case 90, 111, 160: // 舊紀錄把遠距離迴避存成近距離迴避
			buff.DeltaDodge = 0
		}

		player.AddBuff(buff)

		// 委派 SkillSystem 套用屬性加成（靜默，不發送封包）
		if deps.Skill != nil {
			deps.Skill.ApplyBuffStats(player, buff)
		}

		// Restore speed flags (state only, no packets)
		if buff.SetMoveSpeed > 0 {
			player.MoveSpeed = buff.SetMoveSpeed
			player.HasteTicks = buff.TicksLeft
		}
		if buff.SetBraveSpeed > 0 {
			player.BraveSpeed = buff.SetBraveSpeed
			player.BraveTicks = buff.TicksLeft
		}

		// Restore wisdom potion tracking fields (SP delta already applied above)
		if row.SkillID == SkillStatusWisdomPotion && buff.DeltaSP > 0 {
			player.WisdomSP = buff.DeltaSP
			player.WisdomTicks = buff.TicksLeft
		}

		// Restore polymorph state (state only, no packets)
		if row.SkillID == SkillShapeChange && row.PolyID > 0 {
			player.TempCharGfx = row.PolyID
			player.PolyID = row.PolyID
			if deps.Polys != nil {
				poly := deps.Polys.GetByID(row.PolyID)
				if poly != nil && player.CurrentWeapon != 0 {
					wpn := player.Equip.Weapon()
					if wpn != nil {
						wpnInfo := deps.Items.Get(wpn.ItemID)
						if wpnInfo != nil && !poly.IsWeaponEquipable(wpnInfo.Type) {
							player.CurrentWeapon = 0
						}
					}
				}
			}
		}
	}

	// Delete persisted buffs after loading (they live in memory now)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	if err := deps.BuffRepo.DeleteByCharID(ctx2, player.CharID); err != nil {
		deps.Log.Error("清除已載入buff失敗", zap.String("name", player.Name), zap.Error(err))
	}

	deps.Log.Info(fmt.Sprintf("恢復buff  角色=%s  數量=%d", player.Name, len(rows)))
}

func skipRestoredMoveSpeedBuffForHasteItem(player *world.PlayerInfo, skillID int32, setMoveSpeed byte) bool {
	if player == nil || player.HasteItemEquipped <= 0 || setMoveSpeed == 0 {
		return false
	}
	switch skillID {
	case 29, 43, 54, 76, 152, SkillStatusHaste:
		return true
	default:
		return false
	}
}

// sendRestoredBuffIcons sends buff icon/speed/poly packets for all active buffs.
// Must be called AFTER the init packet sequence (OwnCharPack etc.) is complete.
func sendRestoredBuffIcons(player *world.PlayerInfo, deps *Deps) {
	if len(player.ActiveBuffs) == 0 {
		return
	}
	sess := player.Session
	for _, buff := range player.ActiveBuffs {
		if SendBloodstain(sess, buff.SkillID, buff.TicksLeft/300) {
			continue // 長達三天，秒數放不進一般圖示的欄位
		}
		remainSec := uint16(buff.TicksLeft / 5)
		if remainSec == 0 || SendCookingIcon(sess, player, buff.SkillID, int(remainSec)) {
			continue
		}

		// Speed packets
		if buff.SetMoveSpeed > 0 {
			sendSpeedPacket(sess, player.CharID, buff.SetMoveSpeed, remainSec)
		}
		if buff.SetBraveSpeed > 0 {
			sendBravePacket(sess, player.CharID, buff.SetBraveSpeed, remainSec)
		}

		// Polymorph icon
		if buff.SkillID == SkillShapeChange && player.PolyID > 0 {
			sendPolyIcon(sess, remainSec)
		} else {
			// Other buff icons
			sendBuffIcon(player, buff.SkillID, remainSec, deps)
		}
	}
}

// loadAndSendCharConfig loads the saved character config from DB and sends it to the client.
func loadAndSendCharConfig(sess *net.Session, charID int32, deps *Deps) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	data, err := deps.CharRepo.LoadCharConfig(ctx, charID)
	if err != nil {
		deps.Log.Error("載入角色設定失敗", zap.Int32("charID", charID), zap.Error(err))
		return
	}
	if len(data) > 0 {
		sendCharConfig(sess, data)
	}
}

// SendInitialGrowth 告訴客戶端創角時各項能力比職業預設值多多少，能力視窗的加成說明就是看這個
// （S_CharResetInfo，opcode 64 子類型 4）。沒有紀錄的舊角色都是 0。
func SendInitialGrowth(sess *net.Session, player *world.PlayerInfo) {
	class := charcalc.CreateData(int(player.ClassType))
	if class == nil {
		return
	}
	pair := func(high int16, highBase int, low int16, lowBase int) byte { // 高 4 位與低 4 位各放一項
		return byte(min(max(int(high)-highBase, 0), 15)<<4 | min(max(int(low)-lowBase, 0), 15))
	}
	s := player.Initial
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CHARSYNACK)
	w.WriteC(0x04)
	w.WriteC(pair(s.Int, class.BaseINT, s.Str, class.BaseSTR))
	w.WriteC(pair(s.Dex, class.BaseDEX, s.Wis, class.BaseWIS))
	w.WriteC(pair(s.Cha, class.BaseCHA, s.Con, class.BaseCON))
	w.WriteC(0)
	w.WriteH(0)
	sess.Send(w.Bytes())
}

// sendUnlockedSlotExpansions 對已開通的擴充欄位發送 S_CharReset(67) 圖示解鎖封包。
// 登入時呼叫，在 S_EquipmentSlot 之前發送，讓客戶端知道哪些擴充欄位已可用。
func sendUnlockedSlotExpansions(sess *net.Session, player *world.PlayerInfo) {
	if player.IsQuestDone(79) {
		sendSlotExpansion(sess, 79) // Ring3（Lv76 戒指欄）
	}
	if player.IsQuestDone(80) {
		sendSlotExpansion(sess, 80) // Ring4（Lv81 戒指欄）
	}

}

// loadQuestsFromDB 載入角色所有任務進度到 Quests map。
func loadQuestsFromDB(player *world.PlayerInfo, deps *Deps) error {
	if deps.QuestRepo == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	quests, err := deps.QuestRepo.LoadAll(ctx, player.CharID)
	if err != nil {
		return fmt.Errorf("載入任務: %w", err)
	}
	player.Quests = quests
	return nil
}

// loadBuddiesFromDB loads the buddy list from the character_buddys table.
func loadBuddiesFromDB(player *world.PlayerInfo, deps *Deps) {
	if deps.BuddyRepo == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	rows, err := deps.BuddyRepo.LoadByCharID(ctx, player.CharID)
	if err != nil {
		deps.Log.Error("載入好友失敗", zap.String("name", player.Name), zap.Error(err))
		return
	}
	for _, row := range rows {
		player.Buddies = append(player.Buddies, world.BuddyEntry{
			CharID: row.BuddyID,
			Name:   row.BuddyName,
		})
	}
}

// loadExcludesFromDB loads the exclude/block list from the character_excludes table.
func loadExcludesFromDB(player *world.PlayerInfo, deps *Deps) {
	if deps.ExcludeRepo == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	names, err := deps.ExcludeRepo.LoadByCharID(ctx, player.CharID)
	if err != nil {
		deps.Log.Error("載入黑名單失敗", zap.String("name", player.Name), zap.Error(err))
		return
	}
	player.ExcludeList = names
}

// 上線時通知親友（Java: C_LoginToServer）。
const (
	msgClanMemberOnline = 843 // 血盟成員 %0 進入遊戲了。
	msgPartnerIsHere    = 548 // 你的伴侶目前在遊戲中。
	msgPartnerArrived   = 549 // 你的伴侶剛剛登入遊戲。
)

// announceLogin 告訴線上的盟員與伴侶，這名玩家上線了。
func announceLogin(player *world.PlayerInfo, deps *Deps) {
	if clan := deps.World.Clans.GetClan(player.ClanID); clan != nil {
		for charID := range clan.Members {
			if m := deps.World.GetByCharID(charID); m != nil && m != player {
				SendServerMessageArgs(m.Session, msgClanMemberOnline, player.Name)
			}
		}
	}
	if player.PartnerID == 0 {
		return
	}
	if partner := deps.World.GetByCharID(player.PartnerID); partner != nil && partner.PartnerID == player.CharID {
		SendServerMessage(player.Session, msgPartnerIsHere)
		SendServerMessage(partner.Session, msgPartnerArrived)
	}
}

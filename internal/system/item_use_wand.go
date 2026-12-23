package system

import (
	"math/rand"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// ---------- 魔杖使用 ----------

// 創造怪物魔杖隨機召喚怪物列表（Java: Create_Monster_Magic_Wand.java）
var wandMonsterIDs = [...]int32{
	45008, 45140, 45016, 45021, 45025,
	45033, 45099, 45147, 45123, 45130,
	45046, 45092, 45138, 45098, 45127,
	45143, 45149, 45171, 45040, 45155,
	45192, 45173, 45213, 45079, 45144,
}

const (
	stormWalkItem  int32 = 42501 // 暴風疾走
	stormWalkMP    int32 = 10
	stormWalkRange int32 = 20 // 畫面內
)

// useStormWalk 瞬間移動到點選的位置。Java 沒有檢查目的地，這裡加上距離與能否站立，避免穿牆到任意座標。
func (s *ItemUseSystem) useStormWalk(sess *net.Session, player *world.PlayerInfo, x, y int32) {
	if chebyshev32(player.X, player.Y, x, y) > stormWalkRange || s.deps.MapData != nil && !s.deps.MapData.IsPassablePoint(player.MapID, x, y) {
		handler.SendServerMessage(sess, 79)
		return
	}
	if player.MP < stormWalkMP {
		handler.SendServerMessage(sess, 278) // 因魔力不足而無法使用魔法
		return
	}
	player.MP -= stormWalkMP
	player.Dirty = true
	handler.SendMpUpdate(sess, player)
	handler.TeleportPlayer(sess, player, x, y, player.MapID, player.Heading, s.deps)
}

// UseWand 處理魔杖使用邏輯。根據 itemID 分派到對應的魔杖效果。
// targetObjID/targetX/targetY 僅在 spell_long 類魔杖（烏木、楓木）時有值。
func (s *ItemUseSystem) UseWand(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem,
	targetObjID int32, targetX, targetY int16) {

	s.deps.Log.Info("UseWand",
		zap.Int32("item_id", invItem.ItemID),
		zap.Int16("charge", invItem.ChargeCount),
		zap.Int32("target", targetObjID),
	)

	if invItem.ItemID == stormWalkItem { // 沒有次數限制，消耗魔力
		s.useStormWalk(sess, player, int32(uint16(targetX)), int32(uint16(targetY)))
		return
	}

	// 黑暗安特的樹枝、樹皮是一次性的魔杖，用掉一個就等於用盡次數
	if handler.IsDarkEntWand(invItem.ItemID) {
		invItem.ChargeCount = 1
	}

	// 充能次數檢查
	if invItem.ChargeCount <= 0 {
		handler.SendServerMessage(sess, 79) // 沒有任何事情發生
		return
	}

	switch invItem.ItemID {
	case 40006, 140006, 40412: // 創造怪物魔杖（Java: Create_Monster_Magic_Wand）
		s.useCreateMonsterWand(sess, player, invItem)
	case 40007: // 烏木魔杖 — 閃電（Java: Lightning_Magic_Wand）
		s.useLightningWand(sess, player, invItem, targetObjID, targetX, targetY)
	case 40008, 140008, 40410: // 楓木魔杖 — 變身（Java: Poly_Magic_Wand）
		s.usePolyMorphWand(sess, player, invItem, targetObjID)
	default:
		handler.SendServerMessage(sess, 79)
	}
	if handler.IsDarkEntWand(invItem.ItemID) && invItem.ChargeCount <= 0 {
		s.consumeUsedItem(sess, player, invItem)
	}
}

// useCreateMonsterWand 創造怪物魔杖 — 在玩家位置隨機召喚一隻怪物。
func (s *ItemUseSystem) useCreateMonsterWand(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem) {
	// 廣播魔杖使用動作（Java: ACTION_Wand = 17）
	nearby := s.itemUseViewers(player, 0)
	actionData := handler.BuildActionGfx(player.CharID, 17)
	handler.BroadcastToPlayers(nearby, actionData)

	// 隨機選擇怪物
	npcID := wandMonsterIDs[rand.Intn(len(wandMonsterIDs))]
	tmpl := s.deps.Npcs.Get(npcID)
	if tmpl == nil {
		s.deps.Log.Warn("創造怪物魔杖：未知 NPC", zap.Int32("npc_id", npcID))
		handler.SendServerMessage(sess, 79)
		return
	}

	// 在玩家位置附近生成怪物
	spawnX := player.X + int32(rand.Intn(3)) - 1
	spawnY := player.Y + int32(rand.Intn(3)) - 1

	// 取得動作速度
	atkSpeed := tmpl.AtkSpeed
	moveSpeed := tmpl.PassiveSpeed
	if s.deps.SprTable != nil {
		gfx := int(tmpl.GfxID)
		if tmpl.AtkSpeed != 0 {
			if v := s.deps.SprTable.GetAttackSpeed(gfx, data.ActAttack); v > 0 {
				atkSpeed = int16(v)
			}
		}
		if tmpl.PassiveSpeed != 0 {
			if v := s.deps.SprTable.GetMoveSpeed(gfx, data.ActWalk); v > 0 {
				moveSpeed = int16(v)
			}
		}
	}

	mob := &world.NpcInfo{
		ID:                world.NextNpcID(),
		NpcID:             tmpl.NpcID,
		Impl:              tmpl.Impl,
		GfxID:             tmpl.GfxID,
		Name:              tmpl.Name,
		NameID:            tmpl.NameID,
		Level:             tmpl.Level,
		X:                 spawnX,
		Y:                 spawnY,
		MapID:             player.MapID,
		Heading:           int16(rand.Intn(8)),
		HP:                tmpl.HP,
		MaxHP:             tmpl.HP,
		MP:                tmpl.MP,
		MaxMP:             tmpl.MP,
		AC:                tmpl.AC,
		STR:               tmpl.STR,
		DEX:               tmpl.DEX,
		Intel:             tmpl.INT,
		Exp:               tmpl.Exp,
		Lawful:            tmpl.Lawful,
		Size:              tmpl.Size,
		MR:                tmpl.MR,
		Undead:            tmpl.Undead,
		UndeadType:        tmpl.UndeadType,
		TurnUndeadable:    tmpl.EffectiveTurnUndeadable(),
		TurnUndeadableSet: true,
		Hard:              tmpl.Hard,
		CantResurrect:     tmpl.CantResurrect,
		Agro:              tmpl.Agro,
		Family:            tmpl.Family,
		AgroFamily:        tmpl.AgroFamily,
		AtkDmg:            int32(tmpl.Level) + int32(tmpl.STR)/3,
		Ranged:            tmpl.Ranged,
		AtkSpeed:          atkSpeed,
		AtkMagicSpeed:     tmpl.AtkMagicSpeed,
		SubMagicSpeed:     tmpl.SubMagicSpeed,
		MoveSpeed:         moveSpeed,
		PoisonAtk:         tmpl.PoisonAtk,
		FireRes:           tmpl.FireRes,
		WaterRes:          tmpl.WaterRes,
		WindRes:           tmpl.WindRes,
		EarthRes:          tmpl.EarthRes,
		WeakAttr:          tmpl.WeakAttr,
		WeaponRequired:    tmpl.WeaponRequired,
		SpawnX:            spawnX,
		SpawnY:            spawnY,
		SpawnMapID:        player.MapID,
		Summoned:          true,
	}

	s.deps.World.AddNpc(mob)
	if s.deps.MapData != nil {
		s.deps.MapData.SetImpassable(mob.MapID, mob.X, mob.Y, true)
	}

	// 通知附近玩家顯示新 NPC
	for _, viewer := range nearby {
		sendNpcPack(viewer.Session, mob)
	}

	// 扣減充能次數
	invItem.ChargeCount--

	if invItem.ChargeCount <= 0 && !handler.IsDarkEntWand(invItem.ItemID) {
		// 次數用盡 → 刪除物品（Java: Create_Monster_Magic_Wand deleteItem）
		player.Inv.RemoveItem(invItem.ObjectID, 1)
		handler.SendRemoveInventoryItem(sess, invItem.ObjectID)
	}
	// 注意：不發送 S_AddItem 更新充能 — S_AddItem 會在客戶端新增重複物品

	handler.SendWeightUpdate(sess, player)
	player.Dirty = true
}

// ==================== 烏木魔杖（閃電）====================

// useLightningWand 烏木魔杖 — 對目標施放閃電傷害。
// Java: Lightning_Magic_Wand.java — dmg = rand(-5..5) + INT，最低 1。
func (s *ItemUseSystem) useLightningWand(sess *net.Session, player *world.PlayerInfo,
	invItem *world.InvItem, targetObjID int32, targetX, targetY int16) {

	const lightningGfx = 6598 // 閃電動畫 GFX ID

	nearby := s.itemUseViewers(player, 0)
	sendWandAction := func() {
		actionData := handler.BuildActionGfx(player.CharID, 17)
		handler.BroadcastToPlayers(nearby, actionData)
	}
	defer func() {
		// Java execute 即使 doWandAction 因目標/LOS 早退，仍會扣一次 chargeCount。
		invItem.ChargeCount--
		player.Dirty = true
	}()

	// 傷害公式（Java: random.nextInt(11) - 5 + INT）
	dmg := int32(rand.Intn(11)-5) + int32(player.Intel)
	if dmg < 1 {
		dmg = 1
	}

	// 查找目標 — NPC 或玩家
	npc := s.deps.World.GetNpc(targetObjID)
	if npc != nil && !npc.Dead {
		if s.itemUseLineOfSightBlockedLikeJava(player, npc.X, npc.Y) {
			return
		}
		// 對 NPC 施放閃電
		sendWandAction()
		effectData := handler.BuildSkillEffect(npc.ID, lightningGfx)
		handler.BroadcastToPlayers(nearby, effectData)

		damageBlocked := npcImmuneToPlayer(player, npc)
		if !damageBlocked {
			npc.HP -= dmg
			if npc.HP < 0 {
				npc.HP = 0
			}

			// 累加仇恨
			AddPlayerHateLikeJava(s.deps.World, npc, player, dmg)
		}

		// 受傷動畫
		dmgData := handler.BuildActionGfx(npc.ID, 2) // ACTION_Damage = 2
		handler.BroadcastToPlayers(nearby, dmgData)

		if !damageBlocked {
			// 血量更新
			hpRatio := int16(0)
			if npc.MaxHP > 0 {
				hpRatio = int16((npc.HP * 100) / npc.MaxHP)
			}
			for _, viewer := range nearby {
				handler.SendHpMeter(viewer.Session, npc.ID, hpRatio)
			}

			// 死亡檢查
			if npc.HP <= 0 {
				s.deps.Combat.HandleNpcDeath(npc, player, nearby)
			}
		}
	} else {
		// 嘗試查找玩家目標（Java: findObject 通用查找 → L1PcInstance 分支）
		targetPlayer := s.deps.World.GetByCharID(targetObjID)
		if targetPlayer != nil && targetPlayer.CharID != player.CharID && !targetPlayer.Dead {
			if s.itemUseLineOfSightBlockedLikeJava(player, targetPlayer.X, targetPlayer.Y) {
				return
			}
			// 安全區檢查
			if s.deps.MapData != nil && s.deps.MapData.IsSafetyZone(targetPlayer.MapID, targetPlayer.X, targetPlayer.Y) {
				// 安全區內不可攻擊
			} else {
				sendWandAction()
				// 閃電效果
				effectData := handler.BuildSkillEffect(targetPlayer.CharID, lightningGfx)
				handler.BroadcastToPlayers(nearby, effectData)

				// 扣 HP
				newHP := targetPlayer.HP - dmg
				if newHP < 1 {
					newHP = 1 // 魔杖不致死（簡化處理）
				}
				targetPlayer.HP = newHP
				handler.SendHpUpdate(targetPlayer.Session, targetPlayer)

				// 受傷動畫
				dmgData := handler.BuildActionGfx(targetPlayer.CharID, 2)
				handler.BroadcastToPlayers(nearby, dmgData)

				targetPlayer.Dirty = true
			}
		}
		// else: 目標不存在 → 3.80C 客戶端自行播放投射物動畫（無需伺服器處理）
	}
}

// ==================== 楓木魔杖（變身）====================

// 變身魔杖隨機怪物 GFX 列表（Java: Poly_Magic_Wand.java polyId[]）
var wandPolyGfxIDs = [...]int32{
	29, 945, 947, 979, 1037, 1039,
	3860, 3861, 3862, 3863, 3864, 3865,
	3904, 3906,
	95, 146, 2374, 2376, 2377, 2378,
	3866, 3867, 3868, 3869, 3870, 3871,
	3872, 3873, 3874, 3875, 3876,
}

// 禁止變身的 Boss NPC ID（Java: Poly_Magic_Wand.polyAction）
var polyBannedNpcIDs = map[int32]bool{
	45464: true, 45473: true, 45488: true, 45497: true, // 四色龍
	45458: true, // 德雷克
	45752: true, // 炎魔
	45492: true, // 庫曼
	46035: true, // 殭屍王
	99006: true, // 牛鬼
}

// 禁止使用變身魔杖的水域地圖（Java: Poly_Magic_Wand.execute）
var polyBannedMaps = map[int16]bool{
	63: true, 552: true, 555: true, 557: true, 558: true, 779: true,
}

// usePolyMorphWand 楓木魔杖 — 對目標施放變身。
// Java: Poly_Magic_Wand.java — 成功率 = 3*(攻方LV-目標LV) + 100 - 目標MR。
func (s *ItemUseSystem) usePolyMorphWand(sess *net.Session, player *world.PlayerInfo,
	invItem *world.InvItem, targetObjID int32) {

	// 地圖限制（水域地圖不可使用）
	if polyBannedMaps[player.MapID] {
		handler.SendServerMessage(sess, 563) // 這裡無法使用。
		return
	}

	// 廣播魔杖使用動作（Java: ACTION_Wand = 17）
	nearby := s.itemUseViewers(player, 0)
	actionData := handler.BuildActionGfx(player.CharID, 17)
	handler.BroadcastToPlayers(nearby, actionData)

	// 隨機選擇變身 GFX
	polyGfx := wandPolyGfxIDs[rand.Intn(len(wandPolyGfxIDs))]

	// 查找目標
	npc := s.deps.World.GetNpc(targetObjID)
	if npc != nil && !npc.Dead {
		// 對 NPC 施放變身
		if npc.Level >= 50 {
			handler.SendServerMessage(sess, 79)
			return
		}
		if polyBannedNpcIDs[npc.NpcID] {
			handler.SendServerMessage(sess, 79)
			return
		}

		// 成功率（Java: probability = 3*(攻LV-防LV) + 100 - 防MR）
		prob := 3*int(player.Level-npc.Level) + 100 - int(npc.MR)
		if rand.Intn(100)+1 > prob {
			handler.SendServerMessage(sess, 79) // 失敗
		} else {
			// 變身成功 — NPC 改變外觀
			npc.GfxID = polyGfx

			// 廣播外觀變化
			for _, viewer := range nearby {
				handler.SendNpcPack(viewer.Session, npc)
			}
		}
	} else {
		// 對玩家施放變身（只能對自己）
		targetPlayer := s.deps.World.GetByCharID(targetObjID)
		if targetPlayer == nil || targetPlayer.CharID != player.CharID {
			handler.SendServerMessage(sess, 79)
			return
		}
		if isDragonKnightAwakened(player) {
			handler.SendServerMessage(sess, 1384) // 目前狀態中無法變身。
			return
		}

		// 使用變身系統
		if s.deps.Polymorph != nil {
			s.deps.Polymorph.DoPoly(player, polyGfx, 1800, data.PolyCauseMagic) // 30 分鐘
		}
	}

	// 扣減充能次數（Java: 只更新 chargeCount，不刪除物品）
	// 注意：不發送 S_AddItem — 會在客戶端新增重複物品。充能數僅伺服器端追蹤。
	invItem.ChargeCount--
	player.Dirty = true
}

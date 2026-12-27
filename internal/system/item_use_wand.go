package system

import (
	"math/rand"
	"slices"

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
	if invItem.ChargeCount <= 0 { // 次數用完就消失
		s.consumeUsedItem(sess, player, invItem)
		return
	}
	if s.deps.Items != nil {
		sendItemNameUpdate(sess, invItem, s.deps.Items.Get(invItem.ItemID)) // 名稱後面的剩餘次數
	}
}

// useCreateMonsterWand 創造怪物魔杖 — 在玩家位置隨機召喚一隻怪物。
func (s *ItemUseSystem) useCreateMonsterWand(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem) {
	if s.deps.MapData != nil {
		if m := s.deps.MapData.GetInfo(player.MapID); m != nil && !m.Painwand {
			handler.SendServerMessage(sess, 79)
			return
		}
	}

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

	mob := world.NewNpc(tmpl, spawnX, spawnY, player.MapID, int16(rand.Intn(8)), s.deps.SprTable)
	mob.Summoned = true

	s.deps.World.AddNpc(mob)
	if s.deps.MapData != nil {
		s.deps.MapData.SetImpassable(mob.MapID, mob.X, mob.Y, true)
	}

	// 通知附近玩家顯示新 NPC
	for _, viewer := range nearby {
		sendNpcPack(viewer.Session, mob)
	}

	// 扣減充能次數
	// 注意：不發送 S_AddItem 更新充能 — S_AddItem 會在客戶端新增重複物品
	invItem.ChargeCount--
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
		dmg = playerDamageToNpc(player, npc, dmg)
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
			handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, hpRatio))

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
			if eitherInSafetyZone(s.deps, targetPlayer.MapID, player.X, player.Y, targetPlayer.X, targetPlayer.Y) {
				// 安全區內不可攻擊
			} else {
				sendWandAction()
				// 閃電效果
				effectData := handler.BuildSkillEffect(targetPlayer.CharID, lightningGfx)
				handler.BroadcastToPlayers(nearby, effectData)

				// 絕對屏障、冰凍與大地屏障擋得住（Java: doWandAction）
				if playerDamageBlockedBySkm0LikeJava(targetPlayer) {
					return
				}
				hurtPlayerBy(s.deps, targetPlayer, dmg, hitter{player: player})
				handler.SendHpUpdate(targetPlayer.Session, targetPlayer)

				// 受傷動畫
				dmgData := handler.BuildActionGfx(targetPlayer.CharID, 2)
				handler.BroadcastToPlayers(nearby, dmgData)

				if targetPlayer.HP <= 0 {
					s.deps.Death.KillPlayerBy(targetPlayer, player)
				}
			}
		}
		// else: 目標不存在 → 3.80C 客戶端自行播放投射物動畫（無需伺服器處理）
	}
}

// ==================== 楓木魔杖（變身）====================

// 變身魔杖隨機怪物 GFX 列表（Java: Poly_Magic_Wand.java polyId[]）
// wandPolyImmune 是楓木魔杖變不了的怪物（l1j-tw C_ItemUSe.polyAction），和變形術的名單不同。
var wandPolyImmune = map[int32]bool{
	45338: true, 45370: true, 45456: true, // 巨大鱷魚、強盜頭目、魔法師
	45464: true, 45473: true, 45488: true, 45497: true, // 西瑪、巴土瑟、卡士伯、馬庫爾
	45516: true, 45529: true, 45458: true, // 伊弗利特、飛龍、德雷克
}

// 禁止使用變身魔杖的水域地圖（Java: Poly_Magic_Wand.execute）
var polyBannedMaps = map[int16]bool{
	63: true, 552: true, 555: true, 557: true, 558: true, 779: true,
}

// usePolyMorphWand 楓木魔杖與黑暗安特的樹皮：把目標變成隨機的外型（l1j-tw C_ItemUSe.polyAction）。
// 自己和盟友一定成功，其他人與怪物看等級差和魔防；只要有目標，失敗也會用掉一次。
func (s *ItemUseSystem) usePolyMorphWand(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, targetObjID int32) {
	if polyBannedMaps[player.MapID] {
		handler.SendServerMessage(sess, 563) // 這裡無法使用。
		return
	}
	nearby := s.itemUseViewers(player, 0)
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(player.CharID, 17)) // ACTION_Wand

	npc := s.deps.World.GetNpc(targetObjID)
	target := s.deps.World.GetByCharID(targetObjID)
	switch {
	case npc != nil && !npc.Dead:
		s.polyNpcByWand(sess, player, npc, nearby)
	case target != nil && !target.Dead && slices.Contains(nearby, target):
		s.polyPlayerByWand(sess, player, target)
	default:
		handler.SendServerMessage(sess, 79)
		return
	}
	invItem.ChargeCount-- // 不發送 S_AddItem：會在客戶端新增重複的物品
	player.Dirty = true
}

func (s *ItemUseSystem) polyNpcByWand(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, nearby []*world.PlayerInfo) {
	if !wandPolyHits(player, npc.Level, npc.CurrentMR()) {
		handler.SendServerMessage(sess, 79)
		return
	}
	if npc.Impl != "L1Monster" || npc.Level >= 50 || wandPolyImmune[npc.NpcID] {
		return
	}
	applyShapeChangeToNpc(npc, randomShapeChangePolyID(), s.wandPolySeconds())
	for _, viewer := range nearby {
		handler.SendChangeShape(viewer.Session, npc.ID, npc.GfxID, 0)
	}
}

func (s *ItemUseSystem) polyPlayerByWand(sess *net.Session, player, target *world.PlayerInfo) {
	self := target.CharID == player.CharID
	if !self && !sameClan(player, target) && !wandPolyHits(player, target.Level, int(handler.TotalMR(target))) {
		handler.SendServerMessage(sess, 79)
		return
	}
	if isDragonKnightAwakened(target) {
		msg := uint16(79)
		if self {
			msg = 1384 // 目前狀態中無法變身。
		}
		handler.SendServerMessage(sess, msg)
		return
	}
	if hasPolymorphControlRing(target) { // 戴著變形控制戒指的人自己選
		target.PendingPolySkill = true
		handler.SendShowPolyList(target.Session, target.CharID)
		return
	}
	if s.deps.Polymorph == nil {
		return
	}
	if !self {
		handler.SendServerMessageArgs(target.Session, 241, player.Name) // %0 把你變身。
	}
	s.deps.Polymorph.DoPoly(target, randomShapeChangePolyID(), s.wandPolySeconds(), data.PolyCauseMagic)
}

// wandPolyHits 擲骰決定變身成不成功；比變形術難 100%。
func wandPolyHits(player *world.PlayerInfo, level int16, mr int) bool {
	return world.RandInt(100)+1 <= 3*(int(player.Level)-int(level))+100-mr
}

// wandPolySeconds 是變身多久，和變形術一樣。
func (s *ItemUseSystem) wandPolySeconds() int {
	if s.deps.Skills == nil {
		return shapeChangeDuration(nil)
	}
	return shapeChangeDuration(s.deps.Skills.Get(handler.SkillShapeChange))
}

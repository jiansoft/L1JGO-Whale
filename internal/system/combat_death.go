package system

import (
	"fmt"

	"github.com/l1jgo/server/internal/core/event"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// ==================== NPC 死亡處理 ====================

// handleNpcDeath 處理 NPC 死亡：動畫、經驗、重生計時。
// 回傳 NpcKillResult 供 CombatSystem 發出事件。
func handleNpcDeath(npc *world.NpcInfo, killer *world.PlayerInfo, nearby []*world.PlayerInfo, deps *handler.Deps) *handler.NpcKillResult {
	if transformNpc(npc, nearby, deps) {
		return nil
	}
	// 沒有宣戰的人打不倒守護塔，平時誰都打不倒：魔法、火牆、魔杖都會走到這裡（Java: L1TowerInstance.receiveDamage）
	if npc.Impl == "L1Tower" && deps.Castle != nil && (killer == nil || !deps.Castle.CanDamageTower(killer, npc)) {
		npc.HP = 1
		if !deps.Castle.IsWarNow(deps.Castle.GetCastleIDByNpcLocation(npc.X, npc.Y, npc.MapID)) {
			npc.HP = npc.MaxHP
		}
		return nil
	}
	// 木人打不倒：魔法、火牆、魔杖都會走到這裡
	if npc.Impl == "L1Scarecrow" {
		npc.HP = npc.MaxHP
		ClearHateList(npc)
		handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, 100))
		hitScarecrow(npc, killer, nearby, deps)
		return nil
	}
	npc.Dead = true
	npc.AggroTarget = 0
	dropHeldItems(deps, npc)

	// 守護塔死亡 → 生成王冠（Java: L1TowerInstance.Death）
	if npc.Impl == "L1Tower" && deps.Castle != nil {
		deps.Castle.OnTowerDeath(npc)
		// 塔不給經驗、不掉落、不重生
		deps.World.NpcDied(npc)
		if deps.MapData != nil {
			deps.MapData.SetImpassable(npc.MapID, npc.X, npc.Y, false)
		}
		for _, viewer := range nearby {
			handler.SendActionGfx(viewer.Session, npc.ID, 8)
			handler.SendNpcDeadPack(viewer.Session, npc)
		}
		npc.DeleteTimer = 50
		return nil
	}

	// 投石車死亡（Java: L1CatapultInstance — 不給經驗、不掉落、不重生）
	if npc.Impl == "L1Catapult" {
		deps.World.NpcDied(npc)
		if deps.MapData != nil {
			deps.MapData.SetImpassable(npc.MapID, npc.X, npc.Y, false)
		}
		for _, viewer := range nearby {
			handler.SendActionGfx(viewer.Session, npc.ID, 8)
			handler.SendNpcDeadPack(viewer.Session, npc)
		}
		npc.DeleteTimer = 50
		return nil
	}

	moveCrystalDoor(deps, npc, true)

	// 死亡聊天（Java: ChatTiming=DEAD）
	StartNpcChat(npc, data.ChatTimingDead, deps.NpcChats)

	// 從 NPC AOI 網格移除（死亡 NPC 不阻擋）
	deps.World.NpcDied(npc)

	// 清除格子碰撞
	if deps.MapData != nil {
		deps.MapData.SetImpassable(npc.MapID, npc.X, npc.Y, false)
	}

	// 廣播死亡動畫 + 屍體狀態
	for _, viewer := range nearby {
		handler.SendActionGfx(viewer.Session, npc.ID, 8) // 播放死亡動畫
		handler.SendNpcDeadPack(viewer.Session, npc)     // 設定屍體姿態（HP%=0xFF）
	}

	// 延遲移除（Java: NPC_DELETION_TIME = 10 秒 = 50 ticks）
	npc.DeleteTimer = 50

	// 守衛：無經驗、無善惡、無掉落（Java: L1GuardInstance 無獎勵邏輯）
	expGain := int32(0)
	if npc.Impl != "L1Guard" {
		// 經驗、善惡依仇恨分給所有攻擊者與寵物，隊伍有加成（Java CalcExp）
		expGain = scaledExp(npc.Exp, deps.Config.Rates.ExpRate)
		distributeNpcExp(npc, killer, deps)

		addKillKarma(deps, killer, npc.NpcID)

		// 掉落物品（支援自動分配隊伍）
		handler.GiveDrops(killer, npc, deps)
	}

	// 清空仇恨列表（防止殘留影響重生）
	ClearHateList(npc)

	// 群體隊長死亡處理（Java: L1MobGroupInfo.removeMember）
	handleMobGroupDeath(npc)

	// 副本 NPC 死亡 → 通知 QuestWorld（追蹤 round 進度 + 觸發 on_round_clear）
	if npc.ShowID > 0 && deps.QuestWorld != nil {
		deps.QuestWorld.OnNpcDeath(npc)
	}

	if !npc.IsMinion {
		npc.ScheduleRespawn()
	}

	deps.Log.Info(fmt.Sprintf("NPC 被擊殺  擊殺者=%s  NPC=%s  經驗=%d", killer.Name, npc.Name, expGain))

	killResult := &handler.NpcKillResult{
		KillerSessionID: killer.SessionID,
		KillerCharID:    killer.CharID,
		NpcID:           npc.ID,
		NpcTemplateID:   npc.NpcID,
		ExpGained:       expGain,
		MapID:           npc.MapID,
		X:               npc.X,
		Y:               npc.Y,
	}

	// 發出 EntityKilled 事件（下一 tick 可讀取）
	if deps.Bus != nil {
		event.Emit(deps.Bus, event.EntityKilled{
			KillerSessionID: killResult.KillerSessionID,
			KillerCharID:    killResult.KillerCharID,
			NpcID:           killResult.NpcID,
			NpcTemplateID:   killResult.NpcTemplateID,
			ExpGained:       killResult.ExpGained,
			MapID:           killResult.MapID,
			X:               killResult.X,
			Y:               killResult.Y,
		})
	}

	return killResult
}

// moveCrystalDoor 在水晶洞窟看門的冰之女王禁衛兵倒下時開門，重生時關門。
func moveCrystalDoor(deps *handler.Deps, guard *world.NpcInfo, open bool) {
	doorID := handler.CrystalDoorOf(guard.NpcID)
	if doorID == 0 {
		return
	}
	for _, door := range deps.World.GetDoorsByMap(guard.SpawnMapID) {
		switch {
		case door.DoorID != doorID:
		case open && door.Open():
			handler.BroadcastDoorOpen(door, deps)
		case !open && door.Close():
			handler.BroadcastDoorClose(door, deps)
		}
	}
}

// ==================== 群體死亡處理 ====================

// handleMobGroupDeath 處理群體成員死亡。
// Java: L1MobGroupInfo.removeMember — 隊長死亡時：
//   - removeGroupOnDeath=true → 解散群體，所有隊員禁止重生
//   - removeGroupOnDeath=false → 自動晉升下一個成員為隊長
func handleMobGroupDeath(npc *world.NpcInfo) {
	gi := npc.GroupInfo
	if gi == nil {
		return
	}

	// 從成員列表移除死者
	for i, m := range gi.Members {
		if m == npc {
			gi.Members = append(gi.Members[:i], gi.Members[i+1:]...)
			break
		}
	}
	npc.GroupInfo = nil

	// 不是隊長 → 單純移除即可
	if gi.Leader != npc {
		return
	}

	if gi.RemoveGroupOnDeath {
		// 解散群體：所有隊員清除群體關聯、禁止重生
		for _, m := range gi.Members {
			m.GroupInfo = nil
			m.IsMinion = true  // 確保不重生
			m.RespawnDelay = 0 // 額外保險
		}
	} else {
		// 自動晉升：第一個存活成員成為新隊長
		if len(gi.Members) > 0 {
			gi.Leader = gi.Members[0]
		}
	}
}

// ==================== 經驗值與升級 ====================

const (

	// 對齊 Java ExpTable.MAX_LEVEL / MAX_EXP（與 expcalc.MaxLevel / MaxExp 相同）
	playerMaxLevel int16 = 99
	playerMaxExp   int32 = 1859065562 // 0x6ecf16da
)

// clampPlayerExp 以 int64 計算 cur+gain，並夾在 [0, playerMaxExp]，避免 int32 溢位。
// 對齊 Java L1PcInstance.addExp（超過 MAX_EXP 即截斷）。
func clampPlayerExp(cur, gain int32) int32 {
	v := int64(cur) + int64(gain)
	if v > int64(playerMaxExp) {
		return playerMaxExp
	}
	if v < 0 {
		return 0
	}
	return int32(v)
}

// addExp 增加經驗值並檢查升級。
// 升級 HP/MP 公式在 internal/charcalc。
// 經驗值表在 internal/expcalc。
func addExp(player *world.PlayerInfo, expGain int32, deps *handler.Deps) {
	repairLegacyExp(player, deps)
	player.Exp = clampPlayerExp(player.Exp, expGain)
	gap := syncLevelWithExp(player, deps)

	// 等級沒變才送 S_Exp。升降級時由 afterLevelChange 的 S_OwnCharStatus 首次帶出新等級與經驗（Java levelUp），
	// 先送 S_Exp 會讓客戶端提早更新等級，看不出升級（不播升級特效）。
	if gap == 0 {
		handler.SendExpUpdate(player.Session, player.Level, player.Exp)
	}
	if expGain > 0 {
		handler.SendShowDrop(player.Session, handler.ShowDropExp, expGain)
	}
	afterLevelChange(player, gap, deps)
}

// repairLegacyExp 把低於目前等級門檻的經驗值補到門檻。
// 舊版（51 級以上用直線公式、死亡扣經驗不降級）存下的角色會有這種資料，
// 不補的話下一次經驗變動就會被判定降級。現行邏輯扣經驗後會立即降級，不會再產生這種狀態。
func repairLegacyExp(player *world.PlayerInfo, deps *handler.Deps) {
	floor := int32(deps.Scripting.ExpForLevel(int(player.Level)))
	if player.Exp >= floor {
		return
	}
	deps.Log.Info(fmt.Sprintf("修正舊版經驗值  角色=%s  等級=%d  經驗=%d→%d", player.Name, player.Level, player.Exp, floor))
	player.Exp = floor
	player.Dirty = true
}

// syncLevelWithExp 對齊 Java L1PcInstance.onChangeExp：由累積經驗反查等級（上限 99），
// gap > 0 升級、gap < 0 降級，回傳等級差。只改數值，不送封包。
func syncLevelWithExp(player *world.PlayerInfo, deps *handler.Deps) int16 {
	newLevel := int16(deps.Scripting.LevelFromExp(int(player.Exp)))
	if newLevel > playerMaxLevel {
		newLevel = playerMaxLevel
	}
	if newLevel < 1 {
		newLevel = 1
	}
	gap := newLevel - player.Level

	base := handler.BaseStats(player) // 裝備與輔助魔法加的體質、精神不影響升級
	// 升級（Java levelUp）：每級擲骰 HP/MP 成長，基礎值不超過職業上限
	for newLevel > player.Level {
		player.Level++
		result := deps.Scripting.CalcLevelUpWithin(int(player.ClassType), int(base.Con), int(base.Wis), int(base.MaxHP), int(base.MaxMP), player.InitBonus)
		base.MaxHP += int32(result.HP)
		base.MaxMP += int32(result.MP)
		player.MaxHP += int32(result.HP)
		player.MaxMP += int32(result.MP)
		player.HP = player.MaxHP // 升級時滿血
		player.MP = player.MaxMP
	}

	// 降級（Java levelDown）：每級以同一套擲骰公式扣回 HP/MP 上限
	for newLevel < player.Level {
		player.Level--
		result := deps.Scripting.CalcLevelUp(int(player.ClassType), int(base.Con), int(base.Wis), player.InitBonus)
		player.MaxHP -= int32(result.HP)
		player.MaxMP -= int32(result.MP)
	}
	if gap < 0 {
		if player.MaxHP < 1 {
			player.MaxHP = 1
		}
		if player.MaxMP < 0 {
			player.MaxMP = 0
		}
		if player.HP > player.MaxHP {
			player.HP = player.MaxHP
		}
		if player.MP > player.MaxMP {
			player.MP = player.MaxMP
		}
	}
	return gap
}

// afterLevelChange 等級變動後的存檔標記、狀態封包、加點對話框與日誌。
func afterLevelChange(player *world.PlayerInfo, gap int16, deps *handler.Deps) {
	if gap == 0 {
		return
	}
	player.Dirty = true
	handler.SyncBaseACMR(player)
	// 發送完整狀態更新（客戶端偵測等級變化後自動播放升級特效）
	handler.SendPlayerStatus(player.Session, player)
	defer handler.ApplyLevelRules(player, gap > 0, deps)

	if gap < 0 {
		deps.Log.Info(fmt.Sprintf("玩家降級  角色=%s  等級=%d  經驗=%d  最大HP=%d  最大MP=%d", player.Name, player.Level, player.Exp, player.MaxHP, player.MaxMP))
		return
	}

	// 51 級以上顯示加點對話框
	if handler.CanAllocStat(player) {
		handler.SendRaiseAttrDialog(player.Session, player.CharID)
	}

	deps.Log.Info(fmt.Sprintf("玩家升級  角色=%s  等級=%d  經驗=%d  最大HP=%d  最大MP=%d", player.Name, player.Level, player.Exp, player.MaxHP, player.MaxMP))
}

// ==================== 戰鬥工具函式 ====================

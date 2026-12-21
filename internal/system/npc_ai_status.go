package system

import (
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// ---------- NPC Debuff 計時 ----------

// tickNpcDebuffs 遞減 NPC 的所有 debuff 計時器。到期時清除狀態並廣播解除封包。
func tickNpcDebuffs(npc *world.NpcInfo, ws *world.State, deps *handler.Deps) {
	if len(npc.ActiveDebuffs) == 0 {
		return
	}
	refreshGrey := false // 凍結類 debuff 是否需要定期重發灰色色調
	for skillID, ticksLeft := range npc.ActiveDebuffs {
		ticksLeft--
		if ticksLeft <= 0 {
			delete(npc.ActiveDebuffs, skillID)
			removeNpcDebuffEffect(npc, skillID, ws)
		} else {
			npc.ActiveDebuffs[skillID] = ticksLeft
			// 3.80C 客戶端的 S_Poison 灰色色調會自動淡出，需定期重發維持視覺
			if !refreshGrey && isFreezeDebuff(skillID) && ticksLeft%25 == 0 {
				refreshGrey = true
			}
		}
	}
	if refreshGrey && npc.Paralyzed {
		nearby := nearbyNpcViewersFromState(ws, npc, npc.X, npc.Y, npc.MapID)
		handler.BroadcastToPlayers(nearby, handler.BuildPoison(npc.ID, 2))
	}
}

// isFreezeDebuff 判斷是否為凍結類 debuff（需要維持灰色色調的技能）。
func isFreezeDebuff(skillID int32) bool {
	switch skillID {
	case 22, 30, 50, 80, 157, 194:
		return true
	}
	return false
}

// removeNpcDebuffEffect 清除 NPC 的 debuff 狀態旗標，並廣播視覺解除封包。
func removeNpcDebuffEffect(npc *world.NpcInfo, skillID int32, ws *world.State) {
	nearby := nearbyNpcViewersFromState(ws, npc, npc.X, npc.Y, npc.MapID)
	clearPoison := handler.BuildPoison(npc.ID, 0) // 預建清除色調封包

	switch skillID {
	case 87, skillCopyShockStun, 192, 208: // 衝擊之暈、屠宰者暈眩、奪命之雷、骷髏毀壞 — 解除麻痺
		npc.Paralyzed = false
	case 194: // 寒冰噴吐 — 解除凍結 + 灰色色調
		npc.Paralyzed = false
		handler.BroadcastToPlayers(nearby, clearPoison)
	case 157: // 大地屏障 — 解除凍結 + 灰色色調
		npc.Paralyzed = false
		handler.BroadcastToPlayers(nearby, clearPoison)
	case 33: // 木乃伊詛咒 階段一到期 → 進入階段二（真正麻痺 4 秒）
		npc.Paralyzed = true
		npc.AddDebuff(4001, 20) // 4 秒 = 20 ticks
	case 4001: // 木乃伊詛咒 階段二到期 — 解除麻痺
		npc.Paralyzed = false
		handler.BroadcastToPlayers(nearby, clearPoison)
	case 62, 66: // 沉睡之霧 — 解除睡眠
		npc.Sleeped = false
	case 103: // 暗黑盲咒 — 解除睡眠（Java 用 skill 66 的效果）
		npc.Sleeped = false
	case 20, 40: // 闇盲咒術 — 致盲（NPC 無視覺，僅計時）
		// NPC 致盲不影響行動旗標
	case handler.SkillShapeChange: // 變形術 — 還原 NPC 原始圖像
		removeShapeChangeFromNpc(npc)
		for _, viewer := range nearby {
			handler.SendChangeShape(viewer.Session, npc.ID, npc.GfxID, 0)
		}
	case 29, 76, 152: // 緩速系列 — NPC debuff 到期
		// 速度恢復由 calcNpcMoveTicks 自動處理（不再有 slow debuff → 不翻倍）
	case cubeStatusQuakeEnemy: // 立方：地裂 — 解除短暫束縛
		npc.Paralyzed = false
	case 11: // 毒咒 — 清除傷害毒
		npc.PoisonDmgAmt = 0
		npc.PoisonDmgTimer = 0
		poisonNearby := nearbyNpcPoisonX8Viewers(ws, npc)
		if npc.Paralyzed {
			// NPC 仍在凍結中 → 清除綠色後重發灰色色調
			handler.BroadcastToPlayers(poisonNearby, handler.BuildPoison(npc.ID, 2))
		} else {
			handler.BroadcastToPlayers(poisonNearby, clearPoison)
		}
	case 80: // 冰雪颶風 — 解除凍結
		npc.Paralyzed = false
		handler.BroadcastToPlayers(nearby, clearPoison)
	case 22: // 寒冰氣息 — 解除凍結 + 灰色色調
		npc.Paralyzed = false
		handler.BroadcastToPlayers(nearby, clearPoison)
	case 30: // 岩牢 — 解除凍結 + 灰色色調
		npc.Paralyzed = false
		handler.BroadcastToPlayers(nearby, clearPoison)
	case 50: // 冰矛 — 解除凍結 + 灰色色調
		npc.Paralyzed = false
		handler.BroadcastToPlayers(nearby, clearPoison)
	case 47: // 弱化術 — 僅計時自動清除
	case skillElementalFallDown: // 弱化屬性 — 還原被降低的單一屬性抗性
		removeElementalFallDownFromNpc(npc)
	case 56: // 疾病術 — 僅計時自動清除
	}
}

// calcNpcMoveTicks 計算 NPC 移動間隔 tick 數。
// 緩速 debuff（29/76/152）時移動間隔翻倍。
func calcNpcMoveTicks(npc *world.NpcInfo) int {
	moveTicks := 4
	if npc.MoveSpeed > 0 {
		moveTicks = int(npc.MoveSpeed) / 200
		if moveTicks < 2 {
			moveTicks = 2
		}
	}
	// 緩速術效果：移動間隔翻倍（Java: moveSpeed 設為 2 = slow）
	if npc.HasDebuff(29) || npc.HasDebuff(76) || npc.HasDebuff(152) {
		moveTicks *= 2
	}
	return moveTicks
}

// tickNpcPoison 處理 NPC 的法術中毒效果（Java L1DamagePoison 對 NPC）。
// 每 15 tick（3 秒）造成 PoisonDmgAmt 傷害。毒傷害不會殺死 NPC（HP 最低 1）。
func tickNpcPoison(npc *world.NpcInfo, ws *world.State, deps *handler.Deps) {
	if npc.PoisonDmgAmt <= 0 || npc.Dead {
		return
	}

	// 計時（與 debuff 11 綁定）
	if !npc.HasDebuff(11) {
		// debuff 到期 → 清除中毒
		npc.PoisonDmgAmt = 0
		npc.PoisonDmgTimer = 0
		npc.PoisonAttackerSID = 0
		nearby := nearbyNpcPoisonX8Viewers(ws, npc)
		if npc.Paralyzed {
			// NPC 仍在凍結中 → 維持灰色色調
			handler.BroadcastToPlayers(nearby, handler.BuildPoison(npc.ID, 2))
		} else {
			handler.BroadcastToPlayers(nearby, handler.BuildPoison(npc.ID, 0))
		}
		return
	}

	// 仇恨歸屬：毒傷害累加仇恨（Java: NPC 會追擊施毒者）
	if npc.PoisonAttackerSID != 0 {
		AddHate(npc, npc.PoisonAttackerSID, npc.PoisonDmgAmt)
	}

	npc.PoisonDmgTimer++
	if npc.PoisonDmgTimer >= 15 {
		npc.PoisonDmgTimer = 0
		if npcDamageBlockedBySkm0LikeJava(npc) {
			return
		}
		npc.HP -= npc.PoisonDmgAmt
		// 毒傷害不可殺死 NPC — HP 最低 1
		if npc.HP <= 1 {
			npc.HP = 1
		}
		// 廣播 HP 條給所有附近玩家
		nearby := nearbyNpcViewersFromState(ws, npc, npc.X, npc.Y, npc.MapID)
		hpRatio := int16(0)
		if npc.MaxHP > 0 {
			hpRatio = int16((npc.HP * 100) / npc.MaxHP)
		}
		handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, hpRatio))
	}
}

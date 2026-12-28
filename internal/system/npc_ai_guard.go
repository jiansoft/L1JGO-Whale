package system

import (
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// ---------- Guard AI (Go-only) ----------

// tickGuardAI processes a single guard NPC's AI each tick.
// Guards hunt wanted players (isWanted), counter-attack when hit, and return home when idle.
func (s *NpcAISystem) tickGuardAI(npc *world.NpcInfo) {
	// NPC 法術中毒 tick（每 3 秒扣血）
	tickNpcPoison(npc, s.world, s.deps)

	// 負面狀態：麻痺/暈眩/凍結/睡眠時跳過所有行動
	if npc.Paralyzed || npc.Sleeped {
		tickNpcDebuffs(npc, s.world, s.deps)
		return
	}
	tickNpcDebuffs(npc, s.world, s.deps)

	// Decrement timers
	if npc.AttackTimer > 0 {
		npc.AttackTimer--
	}
	if npc.MoveTimer > 0 {
		npc.MoveTimer--
	}

	// --- Target validation ---
	var target *world.PlayerInfo
	if npc.AggroTarget != 0 {
		target = s.world.GetBySession(npc.AggroTarget)
		if target == nil || target.Dead || target.MapID != npc.MapID {
			npc.AggroTarget = 0
			target = nil
		}
		// Lose aggro if target is too far (Java: getTileLineDistance() > 30)
		if target != nil && chebyshev32(npc.X, npc.Y, target.X, target.Y) > 30 {
			npc.AggroTarget = 0
			target = nil
		}
	}

	// --- Target search: scan for wanted players ---
	if target == nil {
		nearby := s.nearbyNpcViewersAt(npc, npc.X, npc.Y, npc.MapID)
		bestDist := int32(999)
		for _, p := range nearby {
			if p.Dead || p.Invisible {
				continue
			}
			// Java L1GuardInstance.searchTarget(): 只追殺通緝犯（isWanted）
			// PinkName（桃紅名＝暫時攻擊他人）不觸發警衛追殺
			if !p.Wanted() {
				continue
			}
			dist := chebyshev32(npc.X, npc.Y, p.X, p.Y)
			if dist <= 8 && dist < bestDist {
				bestDist = dist
				target = p
			}
		}
		if target != nil {
			npc.AggroTarget = target.SessionID
			npc.MoveTimer = 0
		}
	}

	// --- Has target: chase and attack ---
	if target != nil {
		dist := chebyshev32(npc.X, npc.Y, target.X, target.Y)
		atkRange := int32(npc.Ranged)
		if atkRange < 1 {
			atkRange = 1
		}

		if dist <= atkRange {
			if npc.AttackTimer <= 0 {
				if npc.Ranged > 1 {
					// 遠程攻擊需要視線
					if s.deps.MapData != nil && !s.deps.MapData.HasLineOfSight(npc.MapID, npc.X, npc.Y, target.X, target.Y) {
						// LOS 失敗 → 嘗試靠近目標
						if npc.MoveTimer <= 0 {
							npcMoveToward(s.world, npc, target.X, target.Y, s.deps.MapData)
							npc.MoveTimer = calcNpcMoveTicks(npc)
						}
					} else {
						s.npcRangedAttack(npc, target)
						setNpcAtkCooldown(npc)
					}
				} else {
					s.npcMeleeAttack(npc, target)
					setNpcAtkCooldown(npc)
				}
			}
		} else if npc.MoveTimer <= 0 && !darknessBlocksChase(npc, target) {
			npcMoveToward(s.world, npc, target.X, target.Y, s.deps.MapData)
			npc.MoveTimer = calcNpcMoveTicks(npc)
		}
		return
	}

	// --- No target: return home ---
	if npc.X != npc.SpawnX || npc.Y != npc.SpawnY {
		homeDist := chebyshev32(npc.X, npc.Y, npc.SpawnX, npc.SpawnY)
		if homeDist > 30 {
			s.guardTeleportHome(npc)
			return
		}
		if npc.MoveTimer <= 0 {
			x, y := npc.X, npc.Y
			npcMoveToward(s.world, npc, npc.SpawnX, npc.SpawnY, s.deps.MapData)
			if npc.X == x && npc.Y == y { // 被牆擋住走不回去（Java: noTarget 找不到方向就傳送回去）
				s.guardTeleportHome(npc)
				return
			}
			npc.MoveTimer = calcNpcMoveTicks(npc)
		}
	}
}

// guardTeleportHome instantly moves a guard back to its spawn point.
func (s *NpcAISystem) guardTeleportHome(npc *world.NpcInfo) {
	oldX, oldY := npc.X, npc.Y

	// 通知舊位置附近玩家：移除 NPC + 解鎖格子
	oldNearby := s.nearbyNpcViewersAt(npc, oldX, oldY, npc.MapID)
	rmData := handler.BuildRemoveObject(npc.ID)
	handler.BroadcastToPlayers(oldNearby, rmData)

	// Update map passability
	if s.deps.MapData != nil {
		s.deps.MapData.SetImpassable(npc.MapID, oldX, oldY, false)
		s.deps.MapData.SetImpassable(npc.SpawnMapID, npc.SpawnX, npc.SpawnY, true)
	}

	// Update position (NPC AOI grid + entity grid)
	s.world.UpdateNpcPosition(npc.ID, npc.SpawnX, npc.SpawnY, 0)
	npc.MapID = npc.SpawnMapID

	// 通知新位置附近玩家：顯示 NPC + 封鎖格子
	newNearby := s.nearbyNpcViewersAt(npc, npc.X, npc.Y, npc.MapID)
	for _, viewer := range newNearby {
		sendNpcPack(viewer.Session, npc)
	}
}

// npcTeleportHome 將怪物瞬移回出生點（附近無玩家時觸發）。
func (s *NpcAISystem) npcTeleportHome(npc *world.NpcInfo) {
	// 回家時回滿血（Java: NPC 回家 = 重置狀態）
	npc.HP = npc.MaxHP
	npc.MP = npc.MaxMP
	s.npcTeleport(npc, npc.SpawnMapID, npc.SpawnX, npc.SpawnY, 0)
}

// npcTeleport 讓 NPC 從原地消失並出現在新位置。
func (s *NpcAISystem) npcTeleport(npc *world.NpcInfo, mapID int16, x, y int32, heading int16) {
	oldNearby := s.nearbyNpcViewersAt(npc, npc.X, npc.Y, npc.MapID)
	handler.BroadcastToPlayers(oldNearby, handler.BuildRemoveObject(npc.ID))

	if s.deps.MapData != nil {
		s.deps.MapData.SetImpassable(npc.MapID, npc.X, npc.Y, false)
		s.deps.MapData.SetImpassable(mapID, x, y, true)
	}

	s.world.UpdateNpcPosition(npc.ID, x, y, heading)
	npc.MapID = mapID

	// 通知新位置附近玩家
	newNearby := s.nearbyNpcViewersAt(npc, npc.X, npc.Y, npc.MapID)
	for _, viewer := range newNearby {
		sendNpcPack(viewer.Session, npc)
	}
}

func (s *NpcAISystem) nearbyNpcViewersAt(npc *world.NpcInfo, x, y int32, mapID int16) []*world.PlayerInfo {
	return nearbyNpcViewersFromState(s.world, npc, x, y, mapID)
}

func nearbyNpcViewersFromState(ws *world.State, npc *world.NpcInfo, x, y int32, mapID int16) []*world.PlayerInfo {
	if ws == nil || npc == nil {
		return nil
	}
	return ws.GetNearbyPlayersInShow(x, y, mapID, 0, npc.ShowID)
}

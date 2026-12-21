package system

import (
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/handler"
	gonet "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// CompanionAISystem processes AI ticks for summons, dolls, followers, and pets.
// Runs in Phase 2 (Update), after NpcAISystem.
type CompanionAISystem struct {
	world *world.State
	deps  *handler.Deps
}

func NewCompanionAISystem(ws *world.State, deps *handler.Deps) *CompanionAISystem {
	return &CompanionAISystem{world: ws, deps: deps}
}

func (s *CompanionAISystem) Phase() coresys.Phase { return coresys.PhaseUpdate }

func (s *CompanionAISystem) Update(_ time.Duration) {
	s.tickSummons()
	s.tickDolls()
	s.tickFollowers()
	s.tickPets()
	s.tickHierarchs()
	// 寵物比賽計時器
	if s.deps.PetMatch != nil {
		s.deps.PetMatch.TickPetMatches()
	}
}

// ========================================================================
//  Summon AI
// ========================================================================

func (s *CompanionAISystem) tickSummons() {
	ws := s.world
	// Collect IDs to avoid modifying map during iteration
	var toRemove []int32
	ws.AllSummons(func(sum *world.SummonInfo) {
		if sum.Dead {
			return
		}

		master := ws.GetByCharID(sum.OwnerCharID)
		if master == nil {
			// Master offline — remove summon
			toRemove = append(toRemove, sum.ID)
			return
		}

		// Timer expiry (non-zero = has duration)
		if sum.TimerTicks > 0 {
			sum.TimerTicks--
			if sum.TimerTicks <= 0 {
				toRemove = append(toRemove, sum.ID)
				return
			}
		}

		// Decrement cooldowns
		if sum.AttackTimer > 0 {
			sum.AttackTimer--
		}
		if sum.MoveTimer > 0 {
			sum.MoveTimer--
		}

		// Check if on same map as master
		if sum.MapID != master.MapID {
			// Teleport to master
			s.summonTeleportToMaster(sum, master)
			return
		}

		dist := chebyshev32(sum.X, sum.Y, master.X, master.Y)

		switch sum.Status {
		case world.SummonRest:
			// Stay in place, clear aggro
			sum.AggroTarget = 0
			sum.AggroPlayerID = 0

		case world.SummonAggressive:
			// Priority 1: Leash — if too far from master (>5 tiles), drop target and follow
			if dist > 5 {
				sum.AggroTarget = 0
				if sum.MoveTimer <= 0 {
					s.companionMoveToward(sum.ID, sum.X, sum.Y, sum.MapID, sum.ShowID, master.X, master.Y,
						func(id int32, x, y int32, h int16) { ws.UpdateSummonPosition(id, x, y, h) })
					sum.MoveTimer = 2
				}
				break
			}
			// Priority 2: Follow master if > 2 tiles and no target
			if dist > 2 && sum.AggroTarget == 0 && sum.MoveTimer <= 0 {
				s.companionMoveToward(sum.ID, sum.X, sum.Y, sum.MapID, sum.ShowID, master.X, master.Y,
					func(id int32, x, y int32, h int16) { ws.UpdateSummonPosition(id, x, y, h) })
				sum.MoveTimer = 2
			}
			// Priority 3: Scan for target if none
			if sum.AggroTarget == 0 {
				s.summonScanForTarget(sum)
			}
			// Priority 4: Attack target
			if sum.AggroTarget != 0 && sum.AttackTimer <= 0 {
				s.summonAttackTarget(sum)
			}

		case world.SummonDefensive:
			// Leash — if too far from master (>5 tiles), drop target and follow
			if dist > 5 {
				sum.AggroTarget = 0
				if sum.MoveTimer <= 0 {
					s.companionMoveToward(sum.ID, sum.X, sum.Y, sum.MapID, sum.ShowID, master.X, master.Y,
						func(id int32, x, y int32, h int16) { ws.UpdateSummonPosition(id, x, y, h) })
					sum.MoveTimer = 2
				}
				break
			}
			// Only counterattack (aggro set by being attacked)
			if sum.AggroTarget != 0 && sum.AttackTimer <= 0 {
				s.summonAttackTarget(sum)
			}
			// Follow master
			if dist > 2 && sum.MoveTimer <= 0 {
				s.companionMoveToward(sum.ID, sum.X, sum.Y, sum.MapID, sum.ShowID, master.X, master.Y,
					func(id int32, x, y int32, h int16) { ws.UpdateSummonPosition(id, x, y, h) })
				sum.MoveTimer = 2
			}

		case world.SummonExtend:
			// Move away from master if too close
			if dist < 5 && sum.MoveTimer <= 0 {
				awayX := sum.X + (sum.X - master.X)
				awayY := sum.Y + (sum.Y - master.Y)
				s.companionMoveToward(sum.ID, sum.X, sum.Y, sum.MapID, sum.ShowID, awayX, awayY,
					func(id int32, x, y int32, h int16) { ws.UpdateSummonPosition(id, x, y, h) })
				sum.MoveTimer = 3
			}

		case world.SummonAlert:
			// Leash — if too far from master (>5 tiles), drop target and follow
			if dist > 5 {
				sum.AggroTarget = 0
				if sum.MoveTimer <= 0 {
					s.companionMoveToward(sum.ID, sum.X, sum.Y, sum.MapID, sum.ShowID, master.X, master.Y,
						func(id int32, x, y int32, h int16) { ws.UpdateSummonPosition(id, x, y, h) })
					sum.MoveTimer = 2
				}
				break
			}
			// Guard position: attack nearby, return to home if drifted
			homeDist := chebyshev32(sum.X, sum.Y, sum.HomeX, sum.HomeY)
			if homeDist > 1 && sum.AggroTarget == 0 && sum.MoveTimer <= 0 {
				s.companionMoveToward(sum.ID, sum.X, sum.Y, sum.MapID, sum.ShowID, sum.HomeX, sum.HomeY,
					func(id int32, x, y int32, h int16) { ws.UpdateSummonPosition(id, x, y, h) })
				sum.MoveTimer = 2
			}
			if sum.AggroTarget == 0 {
				s.summonScanForTarget(sum)
			}
			if sum.AggroTarget != 0 && sum.AttackTimer <= 0 {
				s.summonAttackTarget(sum)
			}
		}
	})

	// Remove expired/orphaned summons
	for _, id := range toRemove {
		sum := ws.RemoveSummon(id)
		if sum == nil {
			continue
		}
		nearby := companionViewersAt(ws, sum.X, sum.Y, sum.MapID, sum.ShowID)
		for _, viewer := range nearby {
			sendCompanionSoundEffect(viewer.Session, sum.ID, 169) // death sound
			sendCompanionRemove(viewer.Session, sum.ID)
		}
	}
}

// summonScanForTarget finds the closest alive monster within range 3.
// Java: summons only aggro nearby enemies; range 3 prevents chasing distant mobs.
// 只攻擊怪物（L1Monster），不攻擊商店、守衛等友好 NPC。
// 安全區內不主動攻擊。
func (s *CompanionAISystem) summonScanForTarget(sum *world.SummonInfo) {
	// 安全區內不主動攻擊
	if s.deps.MapData != nil && s.deps.MapData.IsSafetyZone(sum.MapID, sum.X, sum.Y) {
		return
	}
	nearby := s.world.GetNearbyNpcs(sum.X, sum.Y, sum.MapID)
	var bestDist int32 = 999
	for _, npc := range nearby {
		if npc.Dead || npc.Impl != "L1Monster" {
			continue
		}
		d := chebyshev32(sum.X, sum.Y, npc.X, npc.Y)
		if d <= 3 && d < bestDist {
			bestDist = d
			sum.AggroTarget = npc.ID
		}
	}
}

// summonAttackTarget makes the summon attack its current target NPC.
func (s *CompanionAISystem) summonAttackTarget(sum *world.SummonInfo) {
	ws := s.world
	targetNpc := ws.GetNpc(sum.AggroTarget)
	if targetNpc == nil || targetNpc.Dead {
		sum.AggroTarget = 0
		return
	}

	dist := chebyshev32(sum.X, sum.Y, targetNpc.X, targetNpc.Y)
	if dist > int32(sum.Ranged) || dist > 1 && sum.Ranged <= 1 {
		// Move toward target instead of attacking
		if sum.MoveTimer <= 0 {
			s.companionMoveToward(sum.ID, sum.X, sum.Y, sum.MapID, sum.ShowID, targetNpc.X, targetNpc.Y,
				func(id int32, x, y int32, h int16) { ws.UpdateSummonPosition(id, x, y, h) })
			sum.MoveTimer = 2
		}
		return
	}

	// Calculate damage (simplified: AtkDmg ± random variance)
	dmg := sum.AtkDmg
	if dmg <= 0 {
		dmg = int32(sum.Level)/2 + 1
	}
	variance := int32(world.RandInt(int(dmg/4+1))) - dmg/8
	dmg += variance
	if dmg < 1 {
		dmg = 1
	}
	if npcDamageBlockedBySkm0LikeJava(targetNpc) {
		dmg = 0
	}

	if dmg > 0 {
		targetNpc.HP -= dmg
	}
	heading := calcNpcHeading(sum.X, sum.Y, targetNpc.X, targetNpc.Y)

	// 廣播攻擊動畫
	nearby := companionViewersAt(ws, sum.X, sum.Y, sum.MapID, sum.ShowID)
	atkData := buildNpcAttack(sum.ID, targetNpc.ID, dmg, heading)
	handler.BroadcastToPlayers(nearby, atkData)

	// 傷害歸屬主人（仇恨累加到主人 SessionID）
	master := ws.GetByCharID(sum.OwnerCharID)
	if master != nil && dmg > 0 {
		addCompanionHate(targetNpc, master, sum.ID, dmg)
		sendCompanionHpMeter(master.Session, sum.ID, sum.HP, sum.MaxHP)
	}

	// 攻擊冷卻
	atkCooldown := 10
	if sum.AtkSpeed > 0 {
		atkCooldown = int(sum.AtkSpeed) / 200
		if atkCooldown < 3 {
			atkCooldown = 3
		}
	}
	sum.AttackTimer = atkCooldown

	// NPC 死亡 → 統一走 handleNpcDeath（含經驗分配、掉落、善惡）
	if targetNpc.HP <= 0 {
		targetNpc.HP = 0
		sum.AggroTarget = 0
		if master != nil {
			handleNpcDeath(targetNpc, master, nearby, s.deps)
		} else {
			// 主人離線：僅做基礎死亡處理（無經驗/掉落）
			targetNpc.Dead = true
			ws.NpcDied(targetNpc)
			targetNpc.DeleteTimer = 50
			if targetNpc.RespawnDelay > 0 {
				targetNpc.RespawnTimer = targetNpc.RespawnDelay * 5
			}
			ClearHateList(targetNpc)
			for _, viewer := range nearby {
				handler.SendActionGfx(viewer.Session, targetNpc.ID, 8)
				handler.SendNpcDeadPack(viewer.Session, targetNpc)
			}
		}
	}
}

// ========================================================================
//  Doll AI
// ========================================================================

func (s *CompanionAISystem) tickDolls() {
	ws := s.world
	var toRemove []int32

	ws.AllDolls(func(doll *world.DollInfo) {
		master := ws.GetByCharID(doll.OwnerCharID)
		if master == nil || master.Dead || master.Invisible {
			toRemove = append(toRemove, doll.ID)
			return
		}

		// Timer countdown
		if doll.TimerTicks > 0 {
			doll.TimerTicks--
			if doll.TimerTicks <= 0 {
				toRemove = append(toRemove, doll.ID)
				return
			}
		}

		// Decrement move cooldown
		if doll.MoveTimer > 0 {
			doll.MoveTimer--
		}

		// Java DollHprTimer / DollMprTimer — 週期性回復主人 HP / MP。
		s.tickDollRegen(doll, master)

		// 跨地圖 → 瞬移到主人身邊
		if doll.MapID != master.MapID {
			s.dollTeleportToMaster(doll, master)
			return
		}

		// 跟隨主人
		dist := chebyshev32(doll.X, doll.Y, master.X, master.Y)

		// 距離過遠（>15 格）→ 同地圖瞬移
		if dist > 15 {
			s.dollTeleportToMaster(doll, master)
			return
		}

		// 距離 > 2 格 → 向主人移動
		if dist > 2 && doll.MoveTimer <= 0 {
			s.companionMoveToward(doll.ID, doll.X, doll.Y, doll.MapID, doll.ShowID, master.X, master.Y,
				func(id int32, x, y int32, h int16) { ws.UpdateDollPosition(id, x, y, h) })
			doll.MoveTimer = 2 // 2 ticks = 400ms
		}
	})

	// Remove expired dolls (bonuses must be removed by the calling handler)
	for _, id := range toRemove {
		doll := ws.RemoveDoll(id)
		if doll == nil {
			continue
		}
		// Revert bonuses on the master
		master := ws.GetByCharID(doll.OwnerCharID)
		if master != nil {
			if s.deps.DollMgr != nil {
				s.deps.DollMgr.RemoveDollBonuses(master, doll)
			}
			sendCompanionSoundEffect(master.Session, doll.ID, 5936) // dismiss sound
			sendDollTimerClear(master.Session)
			handler.SendPlayerStatus(master.Session, master)
		}
		nearby := companionViewersAt(ws, doll.X, doll.Y, doll.MapID, doll.ShowID)
		for _, viewer := range nearby {
			sendCompanionRemove(viewer.Session, doll.ID)
		}
	}
}

// tickDollRegen 處理魔法娃娃週期性回復（hp_regen_tick / mp_regen_tick）。
// 對應 Java DollHprTimer / DollMprTimer：每 Interval ticks 觸發一次，
// 回復 Amount 點到主人的 HP / MP，並透過 S_HitPoint / S_ManaPoint 同步給客戶端。
func (s *CompanionAISystem) tickDollRegen(doll *world.DollInfo, master *world.PlayerInfo) {
	if master.Dead {
		return
	}
	if doll.RegenHPAmount > 0 && doll.RegenHPInterval > 0 {
		doll.RegenHPCounter++
		if doll.RegenHPCounter >= doll.RegenHPInterval {
			doll.RegenHPCounter = 0
			if master.HP < master.MaxHP {
				master.HP += int32(doll.RegenHPAmount)
				if master.HP > master.MaxHP {
					master.HP = master.MaxHP
				}
				handler.SendHpUpdate(master.Session, master)
			}
		}
	}
	if doll.RegenMPAmount > 0 && doll.RegenMPInterval > 0 {
		doll.RegenMPCounter++
		if doll.RegenMPCounter >= doll.RegenMPInterval {
			doll.RegenMPCounter = 0
			if master.MP < master.MaxMP {
				master.MP += int32(doll.RegenMPAmount)
				if master.MP > master.MaxMP {
					master.MP = master.MaxMP
				}
				handler.SendMpUpdate(master.Session, master)
			}
		}
	}
}

// dollTeleportToMaster 將娃娃瞬移到主人身邊。
// 處理跨地圖和同地圖遠距離兩種情況，正確更新 AOI 網格並發送視覺封包。
func (s *CompanionAISystem) dollTeleportToMaster(doll *world.DollInfo, master *world.PlayerInfo) {
	ws := s.world

	// 先對舊位置的觀察者發送移除封包
	oldViewers := companionViewersAt(ws, doll.X, doll.Y, doll.MapID, doll.ShowID)
	for _, viewer := range oldViewers {
		sendCompanionRemove(viewer.Session, doll.ID)
	}

	// 在主人附近隨機位置
	newX := master.X + int32(world.RandInt(3)) - 1
	newY := master.Y + int32(world.RandInt(3)) - 1

	// 使用 TeleportDoll 正確更新 MapID + AOI 網格
	ws.TeleportDoll(doll.ID, newX, newY, master.MapID, master.Heading)

	// 對新位置的觀察者發送出生封包
	newViewers := companionViewersAt(ws, doll.X, doll.Y, doll.MapID, doll.ShowID)
	for _, viewer := range newViewers {
		handler.SendDollPack(viewer.Session, doll, master.Name)
	}
}

// ========================================================================
//  Follower AI
// ========================================================================

func (s *CompanionAISystem) tickFollowers() {
	ws := s.world
	var toRemove []int32

	ws.AllFollowers(func(f *world.FollowerInfo) {
		if f.Dead {
			return
		}

		master := ws.GetByCharID(f.OwnerCharID)
		if master == nil || master.Dead {
			toRemove = append(toRemove, f.ID)
			return
		}

		// Different map — dismiss
		if f.MapID != master.MapID {
			toRemove = append(toRemove, f.ID)
			return
		}

		// Too far from master (>13 tiles) — dismiss
		dist := chebyshev32(f.X, f.Y, master.X, master.Y)
		if dist > 13 {
			toRemove = append(toRemove, f.ID)
			return
		}

		// Follow master
		if f.MoveTimer > 0 {
			f.MoveTimer--
		}
		if dist > 2 && f.MoveTimer <= 0 {
			s.companionMoveToward(f.ID, f.X, f.Y, f.MapID, f.ShowID, master.X, master.Y,
				func(id int32, x, y int32, h int16) { ws.UpdateFollowerPosition(id, x, y, h) })
			f.MoveTimer = 2
		}
	})

	// Remove dismissed followers — respawn original NPC
	for _, id := range toRemove {
		f := ws.RemoveFollower(id)
		if f == nil {
			continue
		}
		nearby := companionViewersAt(ws, f.X, f.Y, f.MapID, f.ShowID)
		for _, viewer := range nearby {
			sendCompanionRemove(viewer.Session, f.ID)
		}
		// Respawn the original NPC at spawn position
		s.respawnOriginalNpc(f)
	}
}

// respawnOriginalNpc recreates the original NPC from a dismissed follower.
func (s *CompanionAISystem) respawnOriginalNpc(f *world.FollowerInfo) {
	if f.OrigNpcID == 0 {
		return
	}
	tmpl := s.deps.Npcs.Get(f.OrigNpcID)
	if tmpl == nil {
		return
	}
	npc := &world.NpcInfo{
		ID:                world.NextNpcID(),
		NpcID:             f.OrigNpcID,
		Impl:              tmpl.Impl,
		GfxID:             tmpl.GfxID,
		Name:              tmpl.Name,
		NameID:            tmpl.NameID,
		Level:             tmpl.Level,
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
		PoisonAtk:         tmpl.PoisonAtk,
		X:                 f.SpawnX,
		Y:                 f.SpawnY,
		MapID:             f.SpawnMapID,
		ShowID:            f.ShowID,
		SpawnX:            f.SpawnX,
		SpawnY:            f.SpawnY,
		SpawnMapID:        f.SpawnMapID,
	}
	s.world.AddNpc(npc)
	nearby := companionViewersAt(s.world, npc.X, npc.Y, npc.MapID, npc.ShowID)
	for _, viewer := range nearby {
		sendNpcPack(viewer.Session, npc)
	}
}


// ========================================================================
//  Shared companion movement
// ========================================================================

type updatePosFunc func(id int32, x, y int32, heading int16)

// companionMoveToward moves a companion one step toward the target position.
// Uses the same pathfinding logic as npcMoveToward.
func companionViewersAt(ws *world.State, x, y int32, mapID int16, showID int32) []*world.PlayerInfo {
	if ws == nil {
		return nil
	}
	return ws.GetNearbyPlayersInShow(x, y, mapID, 0, showID)
}

func (s *CompanionAISystem) companionMoveToward(objID int32, curX, curY int32, mapID int16, showID int32, tx, ty int32, updatePos updatePosFunc) {
	dx := tx - curX
	dy := ty - curY
	if dx == 0 && dy == 0 {
		return
	}

	type candidate struct{ x, y int32 }
	candidates := make([]candidate, 0, 3)

	mx, my := curX, curY
	if dx > 0 {
		mx++
	} else if dx < 0 {
		mx--
	}
	if dy > 0 {
		my++
	} else if dy < 0 {
		my--
	}
	candidates = append(candidates, candidate{mx, my})

	if dx != 0 && dy != 0 {
		candidates = append(candidates, candidate{mx, curY})
		candidates = append(candidates, candidate{curX, my})
	} else if dx != 0 {
		candidates = append(candidates, candidate{mx, curY + 1})
		candidates = append(candidates, candidate{mx, curY - 1})
	} else if dy != 0 {
		candidates = append(candidates, candidate{curX + 1, my})
		candidates = append(candidates, candidate{curX - 1, my})
	}

	maps := s.deps.MapData
	ws := s.world
	if maps == nil {
		return
	}

	for _, c := range candidates {
		if c.x == curX && c.y == curY {
			continue
		}
		h := calcNpcHeading(curX, curY, c.x, c.y)
		if !maps.IsPassable(mapID, curX, curY, int(h)) {
			continue
		}
		// Allow companions to pass through other NPCs (only block on players)
		occupant := ws.OccupantAt(c.x, c.y, mapID)
		if occupant > 0 && occupant < 200_000_000 {
			continue // player blocking
		}

		oldX, oldY := curX, curY
		updatePos(objID, c.x, c.y, h)

		// Broadcast movement
		nearby := companionViewersAt(ws, c.x, c.y, mapID, showID)
		for _, viewer := range nearby {
			sendCompanionMovePacket(viewer.Session, objID, oldX, oldY, h)
		}
		return
	}
	// All blocked — try pass-through as last resort
	h := calcNpcHeading(curX, curY, mx, my)
	if maps.IsPassableIgnoreOccupant(mapID, curX, curY, int(h)) {
		oldX, oldY := curX, curY
		updatePos(objID, mx, my, h)
		nearby := companionViewersAt(ws, mx, my, mapID, showID)
		for _, viewer := range nearby {
			sendCompanionMovePacket(viewer.Session, objID, oldX, oldY, h)
		}
	}
}

// summonTeleportToMaster 將召喚獸瞬移到主人身邊（跨地圖或距離過遠）。
func (s *CompanionAISystem) summonTeleportToMaster(sum *world.SummonInfo, master *world.PlayerInfo) {
	for _, viewer := range companionViewersAt(s.world, sum.X, sum.Y, sum.MapID, sum.ShowID) {
		sendCompanionRemove(viewer.Session, sum.ID)
	}
	newX, newY := tileNear(master)
	s.world.TeleportSummon(sum.ID, newX, newY, master.MapID, master.Heading)
	sum.AggroTarget, sum.AggroPlayerID = 0, 0
	for _, viewer := range companionViewersAt(s.world, sum.X, sum.Y, sum.MapID, sum.ShowID) {
		handler.SendSummonPack(viewer.Session, sum, viewer.CharID == master.CharID, master.Name)
	}
}

// petTeleportToMaster 將寵物瞬移到主人身邊（跨地圖或距離過遠）。
func (s *CompanionAISystem) petTeleportToMaster(pet *world.PetInfo, master *world.PlayerInfo) {
	for _, viewer := range companionViewersAt(s.world, pet.X, pet.Y, pet.MapID, pet.ShowID) {
		sendCompanionRemove(viewer.Session, pet.ID)
	}
	newX, newY := tileNear(master)
	pet.ShowID = master.ShowID
	s.world.TeleportPet(pet.ID, newX, newY, master.MapID, master.Heading)
	pet.AggroTarget, pet.AggroPlayerID, pet.AggroPetID = 0, 0, 0
	for _, viewer := range companionViewersAt(s.world, pet.X, pet.Y, pet.MapID, pet.ShowID) {
		handler.SendPetPack(viewer.Session, pet, viewer.CharID == master.CharID, master.Name)
	}
}

// tileNear 回傳主人周圍一格內的隨機座標。
func tileNear(master *world.PlayerInfo) (int32, int32) {
	return master.X + int32(world.RandInt(3)) - 1, master.Y + int32(world.RandInt(3)) - 1
}

// ========================================================================
//  Packet helpers (system-local to avoid circular imports)
// ========================================================================

func sendCompanionMovePacket(sess *gonet.Session, objID int32, prevX, prevY int32, heading int16) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_MOVE_OBJECT)
	w.WriteD(objID)
	w.WriteH(uint16(prevX))
	w.WriteH(uint16(prevY))
	w.WriteC(byte(heading))
	sess.Send(w.Bytes())
}

func sendCompanionRemove(sess *gonet.Session, objID int32) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_REMOVE_OBJECT)
	w.WriteD(objID)
	sess.Send(w.Bytes())
}

func sendCompanionSoundEffect(sess *gonet.Session, objID int32, gfxID int32) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EFFECT)
	w.WriteD(objID)
	w.WriteH(uint16(gfxID))
	sess.Send(w.Bytes())
}

func sendCompanionHpMeter(sess *gonet.Session, objID int32, hp, maxHP int32) {
	ratio := byte(0xFF)
	if maxHP > 0 {
		r := hp * 100 / maxHP
		if r > 100 {
			r = 100
		}
		ratio = byte(r)
	}
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_HP_METER)
	w.WriteD(objID)
	w.WriteC(ratio)
	sess.Send(w.Bytes())
}

func sendDollTimerClear(sess *gonet.Session) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteH(56)
	w.WriteD(0) // clear timer
	sess.Send(w.Bytes())
}

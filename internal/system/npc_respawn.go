package system

import (
	"cmp"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// NpcRespawnSystem processes NPC delete timers and respawn timers each tick.
// Flow: NPC dies → DeleteTimer counts down → send S_RemoveObject →
// RespawnTimer counts down → respawn at spawn point. Phase 2 (Update).
type NpcRespawnSystem struct {
	world *world.State
	maps  *data.MapDataTable
	deps  *handler.Deps
	busy  sieve
}

func NewNpcRespawnSystem(ws *world.State, maps *data.MapDataTable, deps *handler.Deps) *NpcRespawnSystem {
	return &NpcRespawnSystem{world: ws, maps: maps, deps: deps}
}

func (s *NpcRespawnSystem) Phase() coresys.Phase { return coresys.PhaseUpdate }

func (s *NpcRespawnSystem) Update(_ time.Duration) {
	for _, door := range s.world.TickDoors() {
		handler.BroadcastDoorClose(door, s.deps)
	}
	for _, npc := range s.busy.pick(s.world.NpcList(), needsRespawnTick) {
		if s.world.GetNpc(npc.ID) != npc {
			continue // 隊長重生時移走的隊員
		}
		if !npc.Dead {
			npc.TickRegen()
			healBuried(npc)
			expireSummoned(s.deps, npc)
			continue
		}

		// Phase 1: Delete timer — wait for death animation to finish before removing
		if npc.DeleteTimer > 0 {
			npc.DeleteTimer--
			if npc.DeleteTimer <= 0 {
				// 屍體消失 — 從 AOI 網格移除 + 通知客戶端
				s.world.NpcCorpseCleanup(npc)
				nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
				rmData := handler.BuildRemoveObject(npc.ID)
				handler.BroadcastToPlayers(nearby, rmData)
				// 群體隊員由隊長重生時重新產生，自己不會重生；留著只會越積越多
				if npc.Summoned || npc.IsMinion {
					s.world.RemoveNpc(npc.ID)
				}
			}
			continue // 等刪除階段完成才開始重生計時
		}

		// Phase 2: Respawn timer
		if npc.RespawnTimer > 0 {
			npc.RespawnTimer--
			if npc.RespawnTimer <= 0 {
				s.respawnNpc(npc)
			}
		}
	}
}

// needsRespawnTick 判斷 NPC 是不是正在等屍體消失、等重生、回血，或是時間到了會消失。
func needsRespawnTick(npc *world.NpcInfo) bool {
	return npc.Dead || npc.LifeTicks > 0 || npc.Regenerating()
}

func (s *NpcRespawnSystem) respawnNpc(npc *world.NpcInfo) {
	var maps npcSpawnMap
	if s.maps != nil {
		maps = s.maps
	}
	spawnX, spawnY, ok := findRespawnPoint(npc, s.world, maps)
	if !ok {
		npc.RespawnTimer = 15 // 玩家看得到或沒有空位，3 秒後再試
		return
	}

	resetNpcStatus(npc) // 要在套用模板之前，否則弱化屬性會還原到新的抗性上
	npc.ManaDrained = 0
	npc.Dead, npc.Resurrected = false, false
	npc.HP = npc.MaxHP
	npc.MP = npc.MaxMP
	if s.deps != nil && s.deps.Npcs != nil {
		tmpl := s.deps.Npcs.Get(cmp.Or(npc.BornNpcID, npc.NpcID))
		switch {
		case tmpl == nil:
		case tmpl.NpcID != npc.NpcID || npc.Mimicking || npc.GfxID != tmpl.GfxID: // 變身過的怪物、模仿玩家的變形怪要變回來
			npc.ApplyTemplate(tmpl, s.deps.SprTable)
		case tmpl.RandomLevel > 0:
			npc.RollStats(tmpl) // 等級有範圍的怪物每次重生重新抽
		}
	}
	npc.X = spawnX
	npc.Y = spawnY
	npc.MapID = npc.SpawnMapID
	npc.SpawnX = spawnX
	npc.SpawnY = spawnY
	npc.AggroTarget = 0
	npc.HateList = nil // 清空仇恨列表
	npc.Provoked = false
	npc.CompanionHate = nil
	npc.Fed = nil
	npc.Held = nil
	npc.PickupID = 0
	npc.Teleported = false
	npc.Stock = nil
	npc.RefillAt = time.Time{}
	npc.AttackTimer = 0
	npc.MoveTimer = 0
	npc.StuckTicks = 0
	ApplyNpcInitialHideLikeJava(npc)

	// 重置聊天計時器（重生後重新觸發出現聊天）
	StopNpcChat(npc)
	npc.ChatFirstAttack = false
	npc.ChatAppearStarted = false

	// Set tile as blocked (map passability for NPC pathfinding)
	if s.maps != nil {
		s.maps.SetImpassable(npc.MapID, npc.X, npc.Y, true)
	}

	// Re-add to NPC AOI grid + entity grid
	s.world.NpcRespawn(npc)

	if s.deps != nil {
		moveCrystalDoor(s.deps, npc, false)
	}

	// 通知附近玩家：顯示 NPC + 封鎖格子
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	for _, viewer := range nearby {
		sendNpcPack(viewer.Session, npc)
	}

	// 群體隊長重生：重新生成隊員（Java: L1MobGroupSpawn.doSpawn）
	if npc.MobGroupID > 0 && s.deps.MobGroups != nil && s.deps.Npcs != nil {
		group := s.deps.MobGroups.Get(npc.MobGroupID)
		if group != nil {
			s.respawnMobGroup(npc, group)
		}
	}
}

// respawnMobGroup 隊長重生時重新生成群體隊員。
func (s *NpcRespawnSystem) respawnMobGroup(leader *world.NpcInfo, group *data.MobGroup) {
	groupInfo := &world.MobGroupInfo{
		Leader:             leader,
		Members:            []*world.NpcInfo{leader},
		RemoveGroupOnDeath: group.RemoveGroupIfLeaderDie,
	}
	leader.GroupInfo = groupInfo

	for _, minion := range group.Minions {
		if minion.NpcID == 0 || minion.Count == 0 {
			continue
		}
		mTmpl := s.deps.Npcs.Get(minion.NpcID)
		if mTmpl == nil {
			continue
		}
		for j := 0; j < minion.Count; j++ {
			rule := NpcSpawnRule{
				MapID: leader.MapID,
				X:     leader.X,
				Y:     leader.Y,
				LocX1: leader.X - 2,
				LocY1: leader.Y - 2,
				LocX2: leader.X + 3,
				LocY2: leader.Y + 3,
			}
			mx, my, ok := FindNpcSpawnPoint(rule, s.world, s.maps, 0, nil)
			if !ok {
				continue
			}

			mob := s.createMinion(mTmpl, mx, my, leader)
			mob.GroupInfo = groupInfo // 隊員也要回指群體，打隊員時全隊才會一起反擊
			s.world.AddNpc(mob)
			if s.maps != nil {
				s.maps.SetImpassable(mob.MapID, mob.X, mob.Y, true)
			}
			groupInfo.Members = append(groupInfo.Members, mob)

			// 通知附近玩家
			nearby := s.world.GetNearbyPlayersInShow(mob.X, mob.Y, mob.MapID, 0, mob.ShowID)
			for _, viewer := range nearby {
				sendNpcPack(viewer.Session, mob)
			}
		}
	}
}

// createMinion 從模板建立隊員 NPC。
func (s *NpcRespawnSystem) createMinion(tmpl *data.NpcTemplate, x, y int32, leader *world.NpcInfo) *world.NpcInfo {
	mob := world.NewNpc(tmpl, x, y, leader.MapID, leader.Heading, s.deps.SprTable)
	mob.SpawnX = leader.SpawnX
	mob.SpawnY = leader.SpawnY
	mob.SpawnMapID = leader.SpawnMapID
	mob.RoamLimit, mob.StandStill = leader.RoamLimit, leader.StandStill
	mob.IsMinion = true
	mob.ShowID = leader.ShowID
	ApplyNpcMinionHideLikeJava(mob, leader)
	return mob
}

package system

import (
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// TimeSpawnSystem 在遊戲時間的指定時段生成怪物，時段結束時移除（Java: spawnlist_time，delete_at_endtime）。
// 時段內的死亡重生交給 NpcRespawnSystem。Phase 2 (Update)。
type TimeSpawnSystem struct {
	world  *world.State
	maps   *data.MapDataTable
	deps   *handler.Deps
	spawns []data.TimeSpawn
	active []bool
	npcs   [][]*world.NpcInfo
	minute func() int
}

func NewTimeSpawnSystem(ws *world.State, maps *data.MapDataTable, deps *handler.Deps, spawns []data.TimeSpawn) *TimeSpawnSystem {
	return &TimeSpawnSystem{
		world:  ws,
		maps:   maps,
		deps:   deps,
		spawns: spawns,
		active: make([]bool, len(spawns)),
		npcs:   make([][]*world.NpcInfo, len(spawns)),
		minute: func() int { gt := world.GameTimeNow(); return gt.Hour()*60 + gt.Minute() },
	}
}

func (s *TimeSpawnSystem) Phase() coresys.Phase { return coresys.PhaseUpdate }

func (s *TimeSpawnSystem) Update(_ time.Duration) {
	minute := s.minute()
	for i := range s.spawns {
		active := s.spawns[i].Active(minute)
		if active == s.active[i] {
			continue
		}
		s.active[i] = active
		if active {
			s.spawn(i)
		} else {
			s.remove(i)
		}
	}
}

func (s *TimeSpawnSystem) spawn(i int) {
	sp := s.spawns[i]
	tmpl := s.deps.Npcs.Get(sp.NpcID)
	if tmpl == nil {
		return
	}
	rule := NpcSpawnRule{
		MapID: sp.MapID, X: sp.X, Y: sp.Y, Count: sp.Count,
		LocX1: sp.LocX1, LocY1: sp.LocY1, LocX2: sp.LocX2, LocY2: sp.LocY2, AvoidPC: true,
	}
	var m npcSpawnMap
	if s.maps != nil {
		m = s.maps
	}
	for range sp.Count {
		x, y, ok := FindNpcSpawnPoint(rule, s.world, m, 0, nil)
		if !ok { // 玩家把整個範圍都看在眼裡：還是要出現，不然這個時段就沒有了
			seen := rule
			seen.AvoidPC = false
			if x, y, ok = FindNpcSpawnPoint(seen, s.world, m, 0, nil); !ok {
				continue
			}
		}
		npc := world.NewNpc(tmpl, x, y, sp.MapID, 0, s.deps.SprTable)
		npc.RespawnDelay, npc.RespawnMin = sp.RespawnDelay, sp.RespawnMin
		ApplyNpcSpawnRule(npc, rule)
		SettleNpcHome(npc)
		ApplyNpcInitialHideLikeJava(npc)
		s.world.AddNpc(npc)
		if s.maps != nil {
			s.maps.SetImpassable(npc.MapID, npc.X, npc.Y, true)
		}
		for _, viewer := range s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID) {
			sendNpcPack(viewer.Session, npc)
		}
		s.npcs[i] = append(s.npcs[i], npc)
	}
}

// remove 移除時段內生成的怪物（含死亡等待重生的）。
func (s *TimeSpawnSystem) remove(i int) {
	for _, npc := range s.npcs[i] {
		if s.world.GetNpc(npc.ID) != npc {
			continue
		}
		if !npc.Dead || npc.DeleteTimer > 0 {
			if s.maps != nil && !npc.Dead {
				s.maps.SetImpassable(npc.MapID, npc.X, npc.Y, false)
			}
			nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
			handler.BroadcastToPlayers(nearby, handler.BuildRemoveObject(npc.ID))
		}
		s.world.RemoveNpc(npc.ID)
	}
	s.npcs[i] = nil
}

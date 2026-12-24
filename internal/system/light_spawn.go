package system

import (
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// LightSpawnSystem 路燈生成系統 — 夜晚生成光源 NPC，白天移除。
// Phase 3（PostUpdate），與 WeatherSystem 同階段。
type LightSpawnSystem struct {
	state       *world.State
	spawns      []data.LightSpawnEntry
	npcTable    *data.NpcTable
	lastIsNight bool
	initialized bool
	lightNpcIDs []int32 // 已生成的路燈 NPC object ID
	log         *zap.Logger
}

func NewLightSpawnSystem(ws *world.State, spawns []data.LightSpawnEntry, npcTable *data.NpcTable, log *zap.Logger) *LightSpawnSystem {
	return &LightSpawnSystem{
		state:    ws,
		spawns:   spawns,
		npcTable: npcTable,
		log:      log,
	}
}

func (s *LightSpawnSystem) Phase() coresys.Phase { return coresys.PhasePostUpdate }

func (s *LightSpawnSystem) Update(_ time.Duration) {
	isNight := world.GameTimeNow().IsNight()
	if !s.initialized {
		s.initialized = true
		s.lastIsNight = isNight
		if isNight {
			s.spawnLights()
		}
		return
	}
	if isNight == s.lastIsNight {
		return
	}
	s.lastIsNight = isNight
	if isNight {
		s.spawnLights()
	} else {
		s.removeLights()
	}
}

// spawnLights 生成所有路燈 NPC。
func (s *LightSpawnSystem) spawnLights() {
	s.lightNpcIDs = make([]int32, 0, len(s.spawns))
	for i := range s.spawns {
		sp := &s.spawns[i]
		tmpl := s.npcTable.Get(sp.NpcID)
		if tmpl == nil {
			continue
		}
		npc := &world.NpcInfo{
			ID:        world.NextNpcID(),
			NpcID:     tmpl.NpcID,
			Impl:      tmpl.Impl,
			GfxID:     tmpl.GfxID,
			LightSize: byte(tmpl.LightSize),
			Name:      tmpl.Name,
			NameID:    tmpl.NameID,
			X:         sp.X,
			Y:         sp.Y,
			MapID:     sp.MapID,
			MaxHP:     1,
			HP:        1,
		}
		s.state.AddNpc(npc)
		s.lightNpcIDs = append(s.lightNpcIDs, npc.ID)
	}
	s.log.Debug("天黑點亮路燈", zap.Int("數量", len(s.lightNpcIDs)))
}

// removeLights 移除所有路燈 NPC。
// VisibilitySystem 會自動對附近玩家發送 S_RemoveObject。
func (s *LightSpawnSystem) removeLights() {
	s.log.Debug("天亮熄滅路燈", zap.Int("數量", len(s.lightNpcIDs)))
	for _, id := range s.lightNpcIDs {
		s.state.RemoveNpc(id)
	}
	s.lightNpcIDs = nil
}

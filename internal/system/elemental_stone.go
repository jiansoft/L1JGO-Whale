package system

import (
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 精靈石生成範圍與節奏（Java: ElementalStoneGenerator）。
const (
	stoneItemID    int32 = 40515
	stoneMapID     int16 = 4
	stoneX1        int32 = 32911
	stoneY1        int32 = 32210
	stoneX2        int32 = 33141
	stoneY2        int32 = 32500
	stoneInterval        = 3 * 5   // ticks
	stoneFullDelay       = 300 * 5 // 全部放滿後的休息時間
)

// ElementalStoneSystem 在妖精森林的地上定時放置精靈石，數量由設定決定。Phase 3 (PostUpdate)。
type ElementalStoneSystem struct {
	world  *world.State
	deps   *handler.Deps
	stones []int32 // 還在地上的精靈石
	wait   int
}

func NewElementalStoneSystem(ws *world.State, deps *handler.Deps) *ElementalStoneSystem {
	return &ElementalStoneSystem{world: ws, deps: deps}
}

func (s *ElementalStoneSystem) Phase() coresys.Phase { return coresys.PhasePostUpdate }

func (s *ElementalStoneSystem) Update(_ time.Duration) {
	if s.wait > 0 {
		s.wait--
		return
	}
	s.wait = stoneInterval - 1

	left := s.stones[:0]
	for _, id := range s.stones {
		if s.world.GetGroundItem(id) != nil {
			left = append(left, id)
		}
	}
	s.stones = left

	if len(s.stones) >= s.deps.Config.Gameplay.ElementalStoneAmount {
		s.wait = stoneFullDelay - 1
		return
	}
	s.place()
}

// place 放一顆精靈石；位置不能走或附近有玩家時略過，下次再試。
func (s *ElementalStoneSystem) place() {
	info := s.deps.Items.Get(stoneItemID)
	if info == nil {
		return
	}
	x := stoneX1 + int32(world.RandInt(int(stoneX2-stoneX1)+1))
	y := stoneY1 + int32(world.RandInt(int(stoneY2-stoneY1)+1))
	if s.deps.MapData != nil && !s.deps.MapData.IsPassablePoint(stoneMapID, x, y) {
		return
	}
	if len(s.world.GetNearbyPlayers(x, y, stoneMapID, 0)) > 0 {
		return
	}
	stone := &world.GroundItem{
		ID: world.NextGroundItemID(), ItemID: stoneItemID, Count: 1, Name: info.Name, GrdGfx: info.GrdGfx,
		X: x, Y: y, MapID: stoneMapID, NoExpire: true,
	}
	s.world.AddGroundItem(stone)
	s.stones = append(s.stones, stone.ID)
}

package system

import (
	"math/rand"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// ---------- NPC Movement ----------

type npcStepCandidate struct{ x, y int32 }

func npcStepCandidatesToward(npc *world.NpcInfo, tx, ty int32) []npcStepCandidate {
	if npc == nil {
		return nil
	}
	dx := tx - npc.X
	dy := ty - npc.Y
	candidates := make([]npcStepCandidate, 0, 3)

	mx, my := npc.X, npc.Y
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
	candidates = append(candidates, npcStepCandidate{mx, my})

	if dx != 0 && dy != 0 {
		candidates = append(candidates, npcStepCandidate{mx, npc.Y})
		candidates = append(candidates, npcStepCandidate{npc.X, my})
	} else if dx != 0 {
		candidates = append(candidates, npcStepCandidate{mx, npc.Y + 1})
		candidates = append(candidates, npcStepCandidate{mx, npc.Y - 1})
	} else if dy != 0 {
		candidates = append(candidates, npcStepCandidate{npc.X + 1, my})
		candidates = append(candidates, npcStepCandidate{npc.X - 1, my})
	}
	return candidates
}

// npcMoveToward moves NPC 1 tile toward a target position.
// If the direct path is blocked, tries two alternate side-step directions.
func npcMoveToward(ws *world.State, npc *world.NpcInfo, tx, ty int32, maps *data.MapDataTable) {
	if maps == nil {
		return
	}
	dx := tx - npc.X
	dy := ty - npc.Y

	type candidate struct{ x, y int32 }
	candidates := make([]candidate, 0, 3)

	// Primary: direct toward target
	mx, my := npc.X, npc.Y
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

	// Side-steps
	if dx != 0 && dy != 0 {
		candidates = append(candidates, candidate{mx, npc.Y})
		candidates = append(candidates, candidate{npc.X, my})
	} else if dx != 0 {
		candidates = append(candidates, candidate{mx, npc.Y + 1})
		candidates = append(candidates, candidate{mx, npc.Y - 1})
	} else if dy != 0 {
		candidates = append(candidates, candidate{npc.X + 1, my})
		candidates = append(candidates, candidate{npc.X - 1, my})
	}

	for _, c := range candidates {
		if c.x == npc.X && c.y == npc.Y {
			continue
		}
		h := calcNpcHeading(npc.X, npc.Y, c.x, c.y)

		if !maps.IsPassable(npc.MapID, npc.X, npc.Y, int(h)) {
			continue
		}
		occupant := ws.OccupantAt(c.x, c.y, npc.MapID)
		if occupant > 0 && occupant < 200_000_000 {
			continue
		}

		npcExecuteMove(ws, npc, c.x, c.y, h, maps)
		return
	}
	// All candidates blocked — last resort: pass through
	h := calcNpcHeading(npc.X, npc.Y, mx, my)
	if maps.IsPassableIgnoreOccupant(npc.MapID, npc.X, npc.Y, int(h)) {
		npcExecuteMove(ws, npc, mx, my, h, maps)
	}
}

// npcExecuteMove performs the actual NPC position update and broadcasts.
func npcExecuteMove(ws *world.State, npc *world.NpcInfo, moveX, moveY int32, heading int16, maps *data.MapDataTable) {
	oldX, oldY := npc.X, npc.Y

	if maps == nil || !maps.IsPassableIgnoreOccupant(npc.MapID, oldX, oldY, int(heading)) {
		return
	}
	maps.SetImpassable(npc.MapID, oldX, oldY, false)
	maps.SetImpassable(npc.MapID, moveX, moveY, true)

	ws.UpdateNpcPosition(npc.ID, moveX, moveY, heading)

	nearby := ws.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	data := buildNpcMove(npc.ID, oldX, oldY, npc.Heading)
	handler.BroadcastToPlayers(nearby, data)
}

// npcFleeFrom 讓 NPC 遠離目標移動 1 格。
// Java 參考：L1NpcInstance.setHomeDir() — 計算反向方向。
func npcFleeFrom(ws *world.State, npc *world.NpcInfo, tx, ty int32, maps *data.MapDataTable) {
	// 計算反向（從目標 → 自己的方向 = 遠離方向）
	dx := npc.X - tx
	dy := npc.Y - ty

	type candidate struct{ x, y int32 }
	candidates := make([]candidate, 0, 3)

	// 主要方向：直接遠離目標
	mx, my := npc.X, npc.Y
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

	// 側向備選
	if dx != 0 && dy != 0 {
		candidates = append(candidates, candidate{mx, npc.Y})
		candidates = append(candidates, candidate{npc.X, my})
	} else if dx != 0 {
		candidates = append(candidates, candidate{mx, npc.Y + 1})
		candidates = append(candidates, candidate{mx, npc.Y - 1})
	} else if dy != 0 {
		candidates = append(candidates, candidate{npc.X + 1, my})
		candidates = append(candidates, candidate{npc.X - 1, my})
	}

	for _, c := range candidates {
		if c.x == npc.X && c.y == npc.Y {
			continue
		}
		h := calcNpcHeading(npc.X, npc.Y, c.x, c.y)
		if maps != nil && !maps.IsPassable(npc.MapID, npc.X, npc.Y, int(h)) {
			continue
		}
		occupant := ws.OccupantAt(c.x, c.y, npc.MapID)
		if occupant > 0 && occupant < 200_000_000 {
			continue
		}
		npcExecuteMove(ws, npc, c.x, c.y, h, maps)
		return
	}
}

// npcWander handles idle wandering. dir: 0-7=new direction, -1=continue, -2=toward spawn.
func npcWander(ws *world.State, npc *world.NpcInfo, dir int, maps *data.MapDataTable) {
	wanderTicks := calcNpcMoveTicks(npc)

	if dir >= 8 {
		npc.WanderDist = 0
		npc.MoveTimer = wanderTicks
		return
	}

	if dir == -1 {
		// Continue current direction
	} else if dir == -2 {
		npc.WanderDir = calcNpcHeading(npc.X, npc.Y, npc.SpawnX, npc.SpawnY)
		npc.WanderDist = rand.Intn(5) + 2
	} else {
		npc.WanderDir = int16(dir)
		npc.WanderDist = rand.Intn(5) + 2
	}

	if npc.WanderDist <= 0 {
		return
	}

	if maps != nil && !maps.IsPassable(npc.MapID, npc.X, npc.Y, int(npc.WanderDir)) {
		npc.WanderDist = 0
		return
	}

	moveX := npc.X + npcHeadingDX[npc.WanderDir]
	moveY := npc.Y + npcHeadingDY[npc.WanderDir]
	npc.WanderDist--
	npc.MoveTimer = wanderTicks

	oldX, oldY := npc.X, npc.Y

	if maps != nil {
		maps.SetImpassable(npc.MapID, oldX, oldY, false)
		maps.SetImpassable(npc.MapID, moveX, moveY, true)
	}

	ws.UpdateNpcPosition(npc.ID, moveX, moveY, npc.WanderDir)

	nearby := ws.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	data := buildNpcMove(npc.ID, oldX, oldY, npc.Heading)
	handler.BroadcastToPlayers(nearby, data)
}

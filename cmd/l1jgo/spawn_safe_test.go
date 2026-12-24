package main

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 出生點的活動範圍與站著不動要帶到怪物身上。
func TestSpawnCarriesRoamSettings(t *testing.T) {
	npcs, err := data.LoadNpcTable("../../data/yaml/npc_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	groups, err := data.LoadMobGroupTable("../../data/yaml/mobgroup_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	maps, err := data.LoadMapData("../../data/yaml/map_list.yaml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws := world.NewState()
	n := spawnNpcsSafe(ws, npcs, []data.SpawnEntry{
		{NpcID: 45005, MapID: 4, X: 33100, Y: 32700, Count: 1, MovementDist: 50, Rest: true, MobGroupID: 1},
	}, maps, nil, groups, zap.NewNop())
	if n < 2 {
		t.Fatalf("應生成隊長與隨從，只有 %d 隻", n)
	}
	for _, npc := range ws.NpcList() {
		if npc.RoamLimit != 50 || !npc.StandStill {
			t.Errorf("%s：範圍 %d、站著不動 %v", npc.Name, npc.RoamLimit, npc.StandStill)
		}
	}
}

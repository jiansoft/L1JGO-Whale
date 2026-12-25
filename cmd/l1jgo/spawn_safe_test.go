package main

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/system"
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

// 商人與傳送師要站在資料寫的位置（櫃台後面、攤位裡），不能因為那一格不能走就被挪到外面。
func TestShopkeepersStandAtTheirPosts(t *testing.T) {
	npcs, err := data.LoadNpcTable("../../data/yaml/npc_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spawns, err := data.LoadSpawnList("../../data/yaml/spawn_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	maps, err := data.LoadMapData("../../data/yaml/map_list.yaml", "../../map")
	if err != nil {
		t.Fatal(err)
	}
	keepers := slices.DeleteFunc(spawns, func(s data.SpawnEntry) bool {
		npc := npcs.Get(s.NpcID)
		return npc == nil || npc.Impl != "L1Merchant" && npc.Impl != "L1Teleporter" || npc.PassiveSpeed != 0 || s.Count != 1 || s.RandomX != 0 || s.LocX1 != 0
	})
	ws := world.NewState()
	spawnNpcsSafe(ws, npcs, keepers, maps, nil, nil, zap.NewNop())
	for _, s := range keepers {
		if !ws.IsOccupied(s.X, s.Y, s.MapID, 0) {
			t.Errorf("%s（%d）不在地圖 %d 的 (%d,%d)", npcs.Get(s.NpcID).Name, s.NpcID, s.MapID, s.X, s.Y)
		}
	}
	if len(keepers) < 300 {
		t.Errorf("只檢查到 %d 個商人與傳送師", len(keepers))
	}
}

// 資料裡重生時間寫 0 秒的怪物與守衛，屍體消失後要馬上再出現；當成不重生的話，打死一次就要等伺服器重啟。
// 守護塔例外：倒下後由攻城戰重新放置。
func TestZeroDelayRespawnsAtOnce(t *testing.T) {
	const slime, guard, tower = 45060, 60501, 81111
	npcs, err := data.LoadNpcTable("../../data/yaml/npc_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	maps, err := data.LoadMapData("../../data/yaml/map_list.yaml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws := world.NewState()
	spawnNpcsSafe(ws, npcs, []data.SpawnEntry{
		{NpcID: slime, MapID: 4, X: 33100, Y: 32700, Count: 1},
		{NpcID: guard, MapID: 4, X: 33110, Y: 32700, Count: 1},
		{NpcID: tower, MapID: 4, X: 33120, Y: 32700, Count: 1},
	}, maps, nil, nil, zap.NewNop())
	for _, npc := range ws.NpcList() {
		npc.Dead, npc.DeleteTimer, npc.RespawnTimer = true, 50, npc.RespawnDelay*5
		ws.NpcDied(npc)
	}
	respawn := system.NewNpcRespawnSystem(ws, maps, &handler.Deps{World: ws, Npcs: npcs})
	for range 60 {
		respawn.Update(0)
	}
	if n := len(ws.NpcList()); n != 3 {
		t.Fatalf("應該有 3 個 NPC，卻是 %d", n)
	}
	for _, npc := range ws.NpcList() {
		if npc.Dead != (npc.NpcID == tower) {
			t.Errorf("%s（%d）：12 秒後死亡狀態是 %v", npc.Name, npc.NpcID, npc.Dead)
		}
	}
}

// 資料要帶著 l1j-tw 的最短重生時間與重生位置規則。
func TestSpawnListFollowsRespawnRules(t *testing.T) {
	npcs, err := data.LoadNpcTable("../../data/yaml/npc_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spawns, err := data.LoadSpawnList("../../data/yaml/spawn_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ranged, near := 0, 0
	for _, s := range spawns {
		if npc := npcs.Get(s.NpcID); npc == nil || npc.Impl != "L1Monster" {
			continue
		}
		if s.RespawnMin > 0 {
			ranged++
			if s.RespawnMin >= s.RespawnDelay {
				t.Errorf("%d@%d：最短 %d 秒，最長 %d 秒", s.NpcID, s.MapID, s.RespawnMin, s.RespawnDelay)
			}
		}
		if s.NearPlayer {
			near++
		}
		if s.AvoidPC == s.RespawnScreen {
			t.Errorf("%d@%d：避開玩家與可在畫面內重生不能同時 %v", s.NpcID, s.MapID, s.AvoidPC)
		}
	}
	if ranged < 3000 || near < 400 {
		t.Errorf("有時間範圍的只有 %d 筆，在玩家附近重生的只有 %d 筆", ranged, near)
	}
}

package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

type openField struct{}

func (openField) IsInMap(int16, int32, int32) bool         { return true }
func (openField) IsPassablePoint(int16, int32, int32) bool { return true }

func herd(count int, shortest, longest int) *world.NpcInfo {
	npc := &world.NpcInfo{ID: 200_000_001, X: 400, Y: 600, MapID: 4, RespawnMin: shortest, RespawnDelay: longest}
	ApplyNpcSpawnRule(npc, NpcSpawnRule{MapID: 4, X: 500, Y: 500, Count: count, LocX1: 100, LocY1: 100, LocX2: 900, LocY2: 900, AvoidPC: true})
	SettleNpcHome(npc)
	return npc
}

// 成群的怪物回到最初出生點的 8 格內；只有一隻或重生很慢的，在整個範圍重新挑。
func TestRespawnsNearHome(t *testing.T) {
	tests := []struct {
		name string
		npc  *world.NpcInfo
		home bool
	}{
		{"成群", herd(10, 60, 120), true},
		{"只有一隻", herd(1, 60, 120), false},
		{"重生很慢", herd(10, 300, 900), false},
		{"固定秒數很慢", herd(10, 0, 480), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			far := int32(0)
			for range 300 {
				x, y, ok := findRespawnPoint(tt.npc, world.NewState(), openField{})
				if !ok {
					t.Fatal("附近沒有玩家，應該可以重生")
				}
				far = max(far, chebyshevDist(x, y, 400, 600))
			}
			if tt.home != (far <= homeRange) {
				t.Errorf("離最初出生點最遠 %d 格", far)
			}
		})
	}
}

// 玩家看得到的地方先不重生；資料寫了可以在畫面內重生的不受限制。
func TestRespawnWaitsUntilUnseen(t *testing.T) {
	ws := world.NewState()
	p := &world.PlayerInfo{SessionID: 1, CharID: 1001, Name: "甲", X: 402, Y: 600, MapID: 4}
	ws.AddPlayer(p)
	npc := herd(10, 60, 120)
	npc.ID, npc.Dead, npc.RespawnTimer = 200_000_001, true, 1
	ws.AddNpc(npc)
	s := &NpcRespawnSystem{world: ws}
	s.respawnNpc(npc)
	if !npc.Dead || npc.RespawnTimer != 15 {
		t.Fatalf("玩家看得到，應該 3 秒後再試：死亡 %v，計時 %d", npc.Dead, npc.RespawnTimer)
	}
	npc.SpawnAvoidPC = false
	if _, _, ok := findRespawnPoint(npc, ws, openField{}); !ok {
		t.Error("可以在畫面內重生的怪物不用等")
	}
}

// 看不看得到，以客戶端斜的畫面為準：同樣是前後左右十幾格，斜角那邊在畫面外，不用等人走開。
func TestRespawnsJustOffScreen(t *testing.T) {
	npc := &world.NpcInfo{ID: 200_000_001}
	ApplyNpcSpawnRule(npc, NpcSpawnRule{MapID: 4, X: 500, Y: 500, Count: 1, AvoidPC: true})
	for _, tt := range []struct {
		off  int32 // 玩家往斜的方向離幾格
		want bool
	}{{9, false}, {12, true}} {
		ws := world.NewState()
		ws.AddPlayer(&world.PlayerInfo{SessionID: 1, CharID: 1001, Name: "甲", X: 500 + tt.off, Y: 500 + tt.off, MapID: 4})
		if _, _, ok := findRespawnPoint(npc, ws, openField{}); ok != tt.want {
			t.Errorf("玩家在斜角 %d 格外：可以重生 %v，應該是 %v", tt.off, ok, tt.want)
		}
		if got := isValidNpcSpawnPoint(4, 500, 500, ws, openField{}, 0, true); got != tt.want {
			t.Errorf("玩家在斜角 %d 格外：可以放怪物 %v，應該是 %v", tt.off, got, tt.want)
		}
		if got := isUsableNpcFallbackPoint(4, 500, 500, ws, 0, true); got != tt.want {
			t.Errorf("玩家在斜角 %d 格外：原地可以放怪物 %v，應該是 %v", tt.off, got, tt.want)
		}
	}
}

// 傲慢之塔那類怪物在同地圖的玩家附近重生；沒有玩家時照一般規則。
func TestRespawnsNearPlayer(t *testing.T) {
	ws := world.NewState()
	npc := herd(10, 0, 1)
	npc.SpawnNearPC = true
	if x, y, _ := findRespawnPoint(npc, ws, openField{}); chebyshevDist(x, y, 400, 600) > homeRange {
		t.Errorf("地圖上沒有玩家，應該回到出生點附近，卻在 (%d,%d)", x, y)
	}
	ws.AddPlayer(&world.PlayerInfo{SessionID: 1, CharID: 1001, Name: "甲", X: 700, Y: 700, MapID: 4})
	ws.AddPlayer(&world.PlayerInfo{SessionID: 2, CharID: 1002, Name: "乙", X: 50, Y: 50, MapID: 5})
	placed := 0
	for range 300 {
		x, y, ok := findRespawnPoint(npc, ws, openField{})
		if d := chebyshevDist(x, y, 700, 700); d > nearPCRange {
			t.Fatalf("離玩家 %d 格", d)
		}
		if ok {
			placed++
		}
	}
	if placed == 0 || placed == 300 {
		t.Errorf("300 次有 %d 次重生；畫面內的要再等，畫面外的可以", placed)
	}
}

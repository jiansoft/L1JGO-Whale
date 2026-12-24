package world

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
)

func TestSweepGroundItems(t *testing.T) {
	ws := NewState()
	for id := range int32(4) {
		ws.AddGroundItem(&GroundItem{ID: id + 1, NoExpire: id == 0})
	}
	swept := ws.SweepGroundItems(func(g *GroundItem) bool { return !g.NoExpire })
	if len(swept) != 3 || ws.GetGroundItem(1) == nil || ws.GetGroundItem(2) != nil {
		t.Fatalf("清掉 %d 件", len(swept))
	}
}

// 每個陷阱都要有自己的物件編號，GM 畫面才能分辨。
func TestTrapsHaveUniqueIDs(t *testing.T) {
	mgr := NewTrapManager(&data.TrapData{
		Templates: map[int32]*data.TrapTemplate{1: {TrapID: 1}},
		Spawns:    []data.TrapSpawn{{TrapID: 1, MapID: 4, X: 100, Y: 100, Count: 3}},
	}, nil)
	seen := map[int32]bool{}
	for _, trap := range mgr.GetTrapsInScreen(100, 100, 4) {
		if trap.ID == 0 || seen[trap.ID] {
			t.Fatalf("陷阱編號 %d 重複或為 0", trap.ID)
		}
		seen[trap.ID] = true
	}
	if len(seen) != 3 {
		t.Fatalf("陷阱 %d 個", len(seen))
	}
}

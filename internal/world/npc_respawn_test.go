package world

import "testing"

// 重生時間在最短與最長之間隨機；沒寫最短的固定，0 秒的不重生。
func TestScheduleRespawn(t *testing.T) {
	seen := map[int]bool{}
	for range 2000 {
		npc := NpcInfo{RespawnDelay: 120, RespawnMin: 60}
		npc.ScheduleRespawn()
		if npc.RespawnTimer < 60*5 || npc.RespawnTimer >= 120*5 {
			t.Fatalf("重生計時 %d，應該在 60～120 秒之間", npc.RespawnTimer)
		}
		seen[npc.RespawnTimer] = true
	}
	if len(seen) < 30 {
		t.Errorf("只出現 %d 種時間，不夠隨機", len(seen))
	}
	for _, tt := range []struct{ delay, shortest, want int }{{30, 0, 150}, {30, 30, 150}, {0, 0, 0}, {0, 20, 0}} {
		npc := NpcInfo{RespawnDelay: tt.delay, RespawnMin: tt.shortest}
		if npc.ScheduleRespawn(); npc.RespawnTimer != tt.want {
			t.Errorf("%+v：計時 %d", tt, npc.RespawnTimer)
		}
	}
}

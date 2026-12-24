package combat

import "testing"

// 掉落率逐點對照 Java L1PcInstance.Death.run 的公式。
func TestDeathDropRate(t *testing.T) {
	for _, tt := range []struct {
		lawful int32
		want   int
	}{
		{32767, 0},
		{32000, 0},
		{31982, 1},
		{20000, 48},
		{0, 128},
		{-1, 256},
		{-10000, 336},
		{-32768, 520},
	} {
		if got := deathDropRate(tt.lawful); got != tt.want {
			t.Errorf("正義值 %d 的掉落率 %d，應為 %d", tt.lawful, got, tt.want)
		}
	}
}

func TestDeathItemDropCount(t *testing.T) {
	const n = 20000
	for _, tt := range []struct {
		lawful int32
		most   int
	}{
		{32767, 0}, {0, 1}, {-9999, 1}, {-10000, 2}, {-20000, 3}, {-30000, 4},
	} {
		dropped, most := 0, 0
		for range n {
			if c := DeathItemDrop(tt.lawful); c > 0 {
				dropped++
				most = max(most, c)
			}
		}
		if most != tt.most {
			t.Errorf("正義值 %d 最多掉 %d 件，應為 %d", tt.lawful, most, tt.most)
		}
		if got, want := dropped*1000/n, deathDropRate(tt.lawful); got < want-25 || got > want+25 {
			t.Errorf("正義值 %d 掉落率 %d‰，應約 %d‰", tt.lawful, got, want)
		}
	}
}

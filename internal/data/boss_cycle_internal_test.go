package data

import (
	"testing"
	"time"
)

// 不合理的時段會修正成仍可出生的區間；壞的週期與起算點要回報錯誤。
func TestBossCycleInitNormalisesWindow(t *testing.T) {
	startup := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	for _, c := range []struct{ start, end time.Duration }{
		{-time.Hour, 0}, {2 * time.Hour, 2 * time.Hour}, {time.Hour, time.Hour},
		{10 * time.Minute, 10 * time.Minute}, {0, 0}, {30 * time.Minute, 90 * time.Minute},
	} {
		cycle := &BossCycle{Period: time.Hour, Start: c.start, End: c.end}
		if err := cycle.init(startup); err != nil {
			t.Fatal(err)
		}
		if cycle.Start >= cycle.End || cycle.End > cycle.Period+time.Minute || cycle.Start < -time.Minute {
			t.Errorf("%v-%v 修正成 %v-%v", c.start, c.end, cycle.Start, cycle.End)
		}
		if latest := cycle.Latest(startup); cycle.Latest(startup.Add(cycle.Period)) != latest+1 {
			t.Errorf("%v-%v：輪次未隨週期遞增", c.start, c.end)
		}
	}
	if (&BossCycle{}).init(startup) == nil {
		t.Error("週期 0 應回報錯誤")
	}
	if (&BossCycle{Period: time.Hour, BaseDate: "壞掉"}).init(startup) == nil {
		t.Error("壞的起算點應回報錯誤")
	}
}

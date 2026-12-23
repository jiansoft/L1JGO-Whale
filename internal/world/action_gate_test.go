package world

import (
	"testing"
	"time"
)

func TestActionGateLimitsAverageRate(t *testing.T) {
	const interval, burst = 500 * time.Millisecond, 2 * time.Second
	start := time.Unix(1000, 0)
	count := func(g *ActionGate, from time.Time, step time.Duration, n int) (allowed int) {
		for i := range n {
			if g.Allow(from.Add(time.Duration(i)*step), interval, burst) {
				allowed++
			}
		}
		return allowed
	}

	var steady ActionGate
	if got := count(&steady, start, interval, 1000); got != 1000 {
		t.Fatalf("照理論間隔的動作應全部放行，放行 %d", got)
	}
	var spam ActionGate // 每秒 100 次，持續 60 秒
	if got := count(&spam, start, 10*time.Millisecond, 6000); got < 120 || got > 125 {
		t.Fatalf("60 秒最多 120 次加上累積額度，放行 %d", got)
	}
	var idle ActionGate // 停手很久也不能無限累積
	idle.Allow(start, interval, burst)
	if got := count(&idle, start.Add(time.Hour), 0, 100); got != 5 {
		t.Fatalf("停手後一次最多 5 下，放行 %d", got)
	}
}

func TestActionGateReportsOncePerMagnitude(t *testing.T) {
	var g ActionGate
	now := time.Unix(1000, 0)
	var reports []int
	for range 1500 {
		if n, report := g.Exceed(now); report {
			reports = append(reports, n)
		}
	}
	if len(reports) != 3 || reports[0] != 10 || reports[1] != 100 || reports[2] != 1000 {
		t.Fatalf("只該在第 10、100、1000 次回報：%v", reports)
	}
	if n, report := g.Exceed(now.Add(time.Minute)); n != 1 || report {
		t.Fatalf("過一分鐘要重新計數，得到 %d %v", n, report)
	}
}

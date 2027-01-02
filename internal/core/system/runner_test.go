package system

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

type recorder struct {
	phase Phase
	log   *[]Phase
}

func (r recorder) Phase() Phase         { return r.phase }
func (r recorder) Update(time.Duration) { *r.log = append(*r.log, r.phase) }

func TestRunnerOrdersByPhase(t *testing.T) {
	var log []Phase
	runner := NewRunner()
	for _, p := range []Phase{PhaseOutput, PhaseInput, PhaseUpdate} {
		runner.Register(recorder{p, &log})
	}
	runner.Tick(time.Second)
	if !slices.Equal(log, []Phase{PhaseInput, PhaseUpdate, PhaseOutput}) {
		t.Fatalf("順序=%v", log)
	}
	log = nil
	runner.TickPhase(PhaseUpdate, time.Second)
	if !slices.Equal(log, []Phase{PhaseUpdate}) {
		t.Fatalf("單一階段=%v", log)
	}
}

type sleeper struct {
	phase Phase
	d     time.Duration
}

func (s sleeper) Phase() Phase         { return s.phase }
func (s sleeper) Update(time.Duration) { time.Sleep(s.d) }

func TestRunnerReportsSlowTickWithSlowestSystem(t *testing.T) {
	runner := NewRunner()
	runner.Register(sleeper{PhaseInput, 0})
	runner.Register(sleeper{PhaseUpdate, 20 * time.Millisecond})
	var got []SlowTick
	runner.OnSlowTick(10*time.Millisecond, func(s SlowTick) { got = append(got, s) })
	runner.Tick(time.Second)
	if len(got) != 1 {
		t.Fatalf("應回報一次，got=%v", got)
	}
	s := got[0]
	if len(s.Costs) != 2 || s.Costs[0].Name != "system.sleeper" || s.Costs[0].Spent < 20*time.Millisecond || s.Costs[1].Spent > s.Costs[0].Spent || s.Total < s.Costs[0].Spent {
		t.Fatalf("內容錯誤：%+v", s)
	}
}

// 輸入階段在兩個 tick 之間單獨執行，卡住時也要回報，而且只算那個階段的 System。
func TestRunnerReportsSlowPhase(t *testing.T) {
	runner := NewRunner()
	runner.Register(sleeper{PhaseInput, 20 * time.Millisecond})
	runner.Register(sleeper{PhaseUpdate, time.Second}) // 不會輪到它；電腦忙的時候多睡一點也分得出來
	var got []SlowTick
	runner.OnSlowTick(10*time.Millisecond, func(s SlowTick) { got = append(got, s) })
	runner.TickPhase(PhaseInput, 0)
	runner.TickPhase(PhaseCleanup, 0) // 沒有這個階段的 System
	if len(got) != 1 || len(got[0].Costs) != 1 || got[0].Total >= time.Second {
		t.Fatalf("應只回報輸入階段一次，got=%+v", got)
	}
}

func TestRunnerStaysQuietWithinThreshold(t *testing.T) {
	runner := NewRunner()
	called := false
	runner.OnSlowTick(time.Hour, func(SlowTick) { called = true })
	runner.Tick(time.Second) // 沒有任何 System
	runner.Register(sleeper{PhaseUpdate, 0})
	runner.Tick(time.Second)
	if called {
		t.Fatal("未超過門檻不應回報")
	}
}

// 各系統花的時間會累加，花最多的在前面；拿走以後重新開始算。
func TestRunnerTakeCosts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		runner := NewRunner()
		runner.Register(sleeper{PhaseUpdate, 30 * time.Millisecond})
		runner.Register(sleeper{PhaseInput, 20 * time.Millisecond})
		runner.Tick(time.Second)
		runner.TickPhase(PhaseInput, 0)
		want := []Cost{{"system.sleeper", 40 * time.Millisecond}, {"system.sleeper", 30 * time.Millisecond}}
		if got := runner.TakeCosts(); !slices.Equal(got, want) {
			t.Errorf("花的時間 %v，應該是 %v", got, want)
		}
		for _, c := range runner.TakeCosts() {
			if c.Spent != 0 {
				t.Errorf("拿走以後要重新開始算：%v", c)
			}
		}
	})
}

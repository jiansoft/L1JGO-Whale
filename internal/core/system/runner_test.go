package system

import (
	"slices"
	"testing"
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
	if s.Slowest != "system.sleeper" || s.SlowestPhase != PhaseUpdate || s.SlowestSpent < 20*time.Millisecond || s.Total < s.SlowestSpent {
		t.Fatalf("內容錯誤：%+v", s)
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

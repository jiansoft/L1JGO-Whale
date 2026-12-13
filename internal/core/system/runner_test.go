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

package system

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Runner executes systems in phase order each tick.
type Runner struct {
	systems []timed
	sorted  bool

	slowThreshold time.Duration
	onSlowTick    func(SlowTick)
}

// timed 是一個 System 和它從上次 TakeCosts 到現在總共花的時間。
type timed struct {
	System
	spent time.Duration
	last  time.Duration // 最近一次花的時間
}

// Cost 是一個 System 花的時間。
type Cost struct {
	Name  string
	Spent time.Duration
}

// TakeCosts 回傳上次呼叫到現在各 System 花的時間，花最多的在前面，並重新開始算。
func (r *Runner) TakeCosts() []Cost {
	costs := costsOf(r.systems, func(s *timed) time.Duration { return s.spent })
	for i := range r.systems {
		r.systems[i].spent = 0
	}
	return costs
}

// costsOf 列出各 System 花的時間，花最多的在前面。
func costsOf(systems []timed, spent func(*timed) time.Duration) []Cost {
	costs := make([]Cost, len(systems))
	for i := range systems {
		s := &systems[i]
		costs[i] = Cost{strings.TrimPrefix(fmt.Sprintf("%T", s.System), "*system."), spent(s)}
	}
	SortCosts(costs)
	return costs
}

// SortCosts 把花最多時間的排在前面。
func SortCosts(costs []Cost) {
	slices.SortStableFunc(costs, func(a, b Cost) int { return cmp.Compare(b.Spent, a.Spent) })
}

// SlowTick 描述一次超時的 tick 或單一階段，附上各 System 花的時間方便直接定位瓶頸。
type SlowTick struct {
	Total time.Duration // 整個 tick 或階段的耗時
	Costs []Cost        // 這一次各 System 的耗時，花最多的在前面
}

// OnSlowTick 設定超時回呼：完整 tick 或 TickPhase 耗時超過 threshold 時呼叫 fn。
// fn 在遊戲迴圈的 goroutine 上同步執行，不可做耗時工作。
func (r *Runner) OnSlowTick(threshold time.Duration, fn func(SlowTick)) {
	r.slowThreshold = threshold
	r.onSlowTick = fn
}

func NewRunner() *Runner {
	return &Runner{
		systems: make([]timed, 0, 16),
	}
}

func (r *Runner) Register(s System) {
	r.systems = append(r.systems, timed{System: s})
	r.sorted = false
}

func (r *Runner) Tick(dt time.Duration) {
	r.ensureSorted()
	r.run(r.systems, dt)
}

// run 依序執行 systems，超時就回報。
func (r *Runner) run(systems []timed, dt time.Duration) {
	start := time.Now()
	last := start
	for i := range systems {
		s := &systems[i]
		s.Update(dt)
		now := time.Now()
		s.last = now.Sub(last)
		s.spent += s.last
		last = now
	}
	total := last.Sub(start)
	if r.onSlowTick == nil || total <= r.slowThreshold {
		return
	}
	// 名稱只在超時時才組字串，正常 tick 不配置記憶體
	r.onSlowTick(SlowTick{Total: total, Costs: costsOf(systems, func(s *timed) time.Duration { return s.last })})
}

// TickPhase 只執行指定 Phase 的 System。
// 用於高頻輸入輪詢：在系統 tick 之間只跑 Phase 0，
// 讓封包處理延遲從 0~200ms 降至 0~2ms，同時保持架構合規。
func (r *Runner) TickPhase(phase Phase, dt time.Duration) {
	r.ensureSorted()
	first := 0
	for first < len(r.systems) && r.systems[first].Phase() < phase {
		first++
	}
	end := first
	for end < len(r.systems) && r.systems[end].Phase() == phase {
		end++
	}
	r.run(r.systems[first:end], dt)
}

func (r *Runner) ensureSorted() {
	if !r.sorted {
		slices.SortStableFunc(r.systems, func(a, b timed) int { return cmp.Compare(a.Phase(), b.Phase()) })
		r.sorted = true
	}
}

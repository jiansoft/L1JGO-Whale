package parallel

import (
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// 每一件事剛好做一次；同一個 worker 同時只做一份。
func TestDo(t *testing.T) {
	for _, n := range []int{0, 1, 9, 10, 11, 37, 1000} {
		done, owner := make([]int, n), make([]int, (n+9)/10)
		var busy [MaxWorkers]atomic.Bool
		parts := Do(n, 10, func(worker, part, from, to int) {
			if busy[worker].Swap(true) {
				t.Errorf("worker %d 同時做兩份", worker)
			}
			defer busy[worker].Store(false)
			owner[part]++
			for i := from; i < to; i++ {
				done[i]++
			}
		})
		once := func(times int) bool { return times != 1 }
		if parts != len(owner) || slices.ContainsFunc(owner, once) || slices.ContainsFunc(done, once) {
			t.Errorf("%d 件事分成 %d 份，每一件、每一份都要剛好做一次：%v %v", n, parts, done, owner)
		}
	}
}

// 不管是誰做到一半出錯，都要等大家停下來，再讓呼叫的人知道是哪裡錯了。
func TestDoReportsPanic(t *testing.T) {
	for _, n := range []int{5, 1000} { // 自己做、分給大家做
		var working atomic.Int32
		func() {
			defer func() {
				message, _ := recover().(string)
				if !strings.Contains(message, "壞掉了") || n > 10 && !strings.Contains(message, "parallel_test.go") {
					t.Errorf("要說明哪裡出錯：%q", message)
				}
				if working.Load() != 0 {
					t.Error("還有人在做就回來了")
				}
			}()
			Do(n, 10, func(_, _, from, _ int) {
				working.Add(1)
				defer working.Add(-1)
				if from == n/20*10 {
					panic("壞掉了")
				}
			})
		}()
	}
}

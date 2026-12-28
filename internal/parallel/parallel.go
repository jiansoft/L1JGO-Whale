// Package parallel 把主迴圈一圈裡互不相干的事分給幾個核心一起做。
package parallel

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
)

// MaxWorkers 是一件事最多由幾個核心一起做。一萬人在線時，16 個比 8 個每圈平均少花約 7 毫秒。
const MaxWorkers = 16

// Do 把 n 件事切成每份 size 件，由幾個核心一起做，全部做完才回傳；parts 是共有幾份。
// 呼叫的人自己也一份一份搶著做，不等還沒醒來的幫手，所以再忙也不會比全部自己做慢多少。
//
// work 處理第 from 件到第 to 件（不含），part 是第幾份；worker 是誰在做，同一個 worker 同時只做一份，
// 可以用來分配各自的暫存空間（0 到 MaxWorkers-1）。
//
// 主迴圈呼叫時，做完之前不會有別的程式改到世界，所以 work 可以放心讀世界的狀態，但只可以寫自己那一份。
// work 裡的 panic 會等大家停下來以後，在呼叫的人這裡再 panic 一次，主迴圈才來得及替玩家存檔。
func Do(n, size int, work func(worker, part, from, to int)) (parts int) {
	parts = (n + size - 1) / size
	workers := min(runtime.GOMAXPROCS(0), MaxWorkers, parts)
	if workers <= 1 {
		for part := range parts {
			work(0, part, part*size, min(n, (part+1)*size))
		}
		return parts
	}

	var next atomic.Int64
	var failed atomic.Pointer[string]
	var left sync.WaitGroup
	left.Add(parts)
	do := func(worker, part int) {
		defer left.Done()
		defer func() {
			if value := recover(); value != nil {
				message := fmt.Sprintf("%v\n%s", value, debug.Stack())
				failed.CompareAndSwap(nil, &message)
			}
		}()
		work(worker, part, part*size, min(n, (part+1)*size))
	}
	take := func(worker int) {
		for part := int(next.Add(1)) - 1; part < parts; part = int(next.Add(1)) - 1 {
			do(worker, part)
		}
	}
	for worker := 1; worker < workers; worker++ {
		go take(worker) // 份數有限，拿不到就結束；太晚醒來時一份都拿不到
	}
	take(0)
	left.Wait()
	if message := failed.Load(); message != nil {
		panic(*message)
	}
	return parts
}

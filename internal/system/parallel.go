package system

import (
	"runtime"
	"sync"
)

// maxWorkers 是一件事最多分給幾個核心；再多時，等大家做完的時間反而比省下的多。
const maxWorkers = 8

// inParallel 把 n 件互不相干的事平分給幾個核心一起做，全部做完才回傳。每一份至少 share 件，事情少時就自己做。
// work 處理第 from 件到第 to 件（不含），worker 是第幾份，回傳共有幾份。
//
// 主迴圈在這裡等，不會有別的程式改到世界，所以 work 可以放心讀世界的狀態，但只可以寫自己那一份。
func inParallel(n, share int, work func(worker, from, to int)) (workers int) {
	workers = max(1, min(runtime.GOMAXPROCS(0), maxWorkers, n/share))
	var wg sync.WaitGroup
	for i := range workers - 1 {
		wg.Go(func() { work(i, n*i/workers, n*(i+1)/workers) })
	}
	work(workers-1, n*(workers-1)/workers, n) // 最後一份自己做
	wg.Wait()
	return workers
}

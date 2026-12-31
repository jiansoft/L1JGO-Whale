package net

import (
	"slices"
	"sync"
)

// keepSlots 是寫出完成後最多留著重用的格數；尖峰時長大的就丟掉，不讓每條連線一直佔著。
const keepSlots = 128

// OutQueue 是等著寫出的封包，順序就是送出的順序。
// channel 一建立就把整個容量配好（2,048 格約 49 KB），幾千條連線大多用不到，所以改成用多少長多少。
type OutQueue struct {
	mu    sync.Mutex
	items [][]byte
	limit int
	ready chan struct{} // 從沒有東西變成有東西時放一個，叫醒寫出的 goroutine
}

// NewOutQueue 建立最多放 limit 個封包的佇列。
func NewOutQueue(limit int) *OutQueue {
	return &OutQueue{limit: limit, ready: make(chan struct{}, 1)}
}

// Cap 是最多放幾個。
func (q *OutQueue) Cap() int { return q.limit }

// Len 是現在放著幾個。
func (q *OutQueue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

// Push 照順序放進放得下的部分，回傳放了幾個。
func (q *OutQueue) Push(packets ...[]byte) int {
	q.mu.Lock()
	had := len(q.items)
	n := min(len(packets), q.limit-had)
	q.items = append(q.items, packets[:n]...)
	q.mu.Unlock()
	if had == 0 && n > 0 {
		select {
		case q.ready <- struct{}{}:
		default:
		}
	}
	return n
}

// Pop 拿出最早放進來的一個，沒有東西時是 nil。
func (q *OutQueue) Pop() []byte {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return nil
	}
	data := q.items[0]
	q.items = slices.Delete(q.items, 0, 1)
	return data
}

// take 拿走全部，之後放進來的寫到 spare 裡。
func (q *OutQueue) take(spare [][]byte) [][]byte {
	q.mu.Lock()
	defer q.mu.Unlock()
	items := q.items
	q.items = spare[:0]
	return items
}

// recycle 放掉寫完的封包，回傳可以給下一次用的底層陣列。
func recycle(packets [][]byte) [][]byte {
	if cap(packets) > keepSlots {
		return nil
	}
	clear(packets)
	return packets[:0]
}

package main

import (
	"cmp"
	"sync"
	"sync/atomic"
)

// memoSize 是每一代最多記幾筆。身邊的怪物只有幾十種，夠放好幾組能力值。
const memoSize = 256

// memo 記住算過的估值，最多留兩代：新的記滿了，舊的那一代整批丟掉。
// 鍵裡有等級、防禦、智力這些，一變就是新的一批；不丟掉的話會一直長。
type memo[K comparable, V any] struct{ fresh, stale map[K]V }

func (m *memo[K, V]) load(key K) (V, bool) {
	if v, ok := m.fresh[key]; ok {
		return v, true
	}
	v, ok := m.stale[key]
	if ok {
		m.store(key, v) // 還在用的搬到新的一代
	}
	return v, ok
}

func (m *memo[K, V]) store(key K, v V) {
	if m.fresh == nil || len(m.fresh) >= memoSize {
		m.stale, m.fresh = m.fresh, make(map[K]V)
	}
	m.fresh[key] = v
}

// shelfSize 是全體共用的估值每一代最多幾筆。
const shelfSize = 1 << 18

// shelf 是全體機器人共用的 memo，可以同時讀寫。零值就能用。
type shelf[K, V comparable] struct {
	fresh, stale atomic.Pointer[sync.Map]
	count        atomic.Int64
	size         int64 // 一代幾筆；0 是 shelfSize
}

func (s *shelf[K, V]) current() *sync.Map {
	if m := s.fresh.Load(); m != nil {
		return m
	}
	s.fresh.CompareAndSwap(nil, new(sync.Map))
	return s.fresh.Load()
}

// added 在新的一代多了一筆之後呼叫，滿了就換代。
func (s *shelf[K, V]) added(m *sync.Map) {
	if s.count.Add(1) >= cmp.Or(s.size, shelfSize) && s.fresh.CompareAndSwap(m, new(sync.Map)) {
		s.stale.Store(m)
		s.count.Store(0)
	}
}

// keep 放進新的一代；別人先放了就用別人的。
func (s *shelf[K, V]) keep(key K, v V) V {
	m := s.current()
	got, loaded := m.LoadOrStore(key, v)
	if !loaded {
		s.added(m)
	}
	return got.(V)
}

func (s *shelf[K, V]) load(key K) (V, bool) {
	if v, ok := s.current().Load(key); ok {
		return v.(V), true
	}
	if old := s.stale.Load(); old != nil {
		if v, ok := old.Load(key); ok {
			return s.keep(key, v.(V)), true // 還在用的搬到新的一代
		}
	}
	var zero V
	return zero, false
}

func (s *shelf[K, V]) store(key K, v V) {
	m := s.current()
	if _, loaded := m.Swap(key, v); !loaded {
		s.added(m)
	}
}

// update 用 change 改一筆；沒有的話從零值改起。同時有人改也不會漏掉。
func (s *shelf[K, V]) update(key K, change func(V) V) {
	for {
		old, ok := s.load(key)
		m := s.current()
		if ok {
			if m.CompareAndSwap(key, old, change(old)) {
				return
			}
			continue
		}
		if _, loaded := m.LoadOrStore(key, change(old)); !loaded {
			s.added(m)
			return
		}
	}
}

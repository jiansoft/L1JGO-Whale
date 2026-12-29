package main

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

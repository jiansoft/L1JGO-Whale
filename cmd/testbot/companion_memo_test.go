package main

import (
	"sync"
	"testing"
)

func TestMemoKeepsOnlyTwoGenerations(t *testing.T) {
	var m memo[int, int]
	if _, ok := m.load(0); ok {
		t.Fatal("還沒記就找得到")
	}
	m.store(0, 100)
	m.store(1, 101)
	for i := 2; i < 10*memoSize; i++ {
		m.store(i, i+100)
		if v, ok := m.load(0); !ok || v != 100 {
			t.Fatalf("一直在用的第 %d 筆之後不見了：%d %v", i, v, ok)
		}
	}
	if _, ok := m.load(1); ok {
		t.Error("很久沒用的應該丟掉了")
	}
	if n := len(m.fresh) + len(m.stale); n > 2*memoSize {
		t.Errorf("記了 %d 筆，超過上限", n)
	}
}

func TestShelfKeepsOnlyTwoGenerations(t *testing.T) {
	s := shelf[int, int]{size: 8}
	if _, ok := s.load(0); ok {
		t.Fatal("還沒記就找得到")
	}
	s.store(0, 100)
	s.store(1, 101)
	for i := 2; i < 80; i++ {
		s.store(i, i+100)
		if v, ok := s.load(0); !ok || v != 100 {
			t.Fatalf("一直在用的第 %d 筆之後不見了：%d %v", i, v, ok)
		}
	}
	if _, ok := s.load(1); ok {
		t.Error("很久沒用的應該丟掉了")
	}
	n := 0
	for _, m := range []*sync.Map{s.current(), s.stale.Load()} {
		m.Range(func(any, any) bool { n++; return true })
	}
	if n > 2*8 {
		t.Errorf("記了 %d 筆，超過上限", n)
	}
}

func TestShelfUpdateCountsEveryHit(t *testing.T) {
	s := shelf[int, tally]{size: 64}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for i := range 4000 {
				s.update(i%4, func(t tally) tally { return t.add(1) })
			}
		})
	}
	wg.Wait()
	for key := range 4 {
		if got, _ := s.load(key); got != (tally{8000, 8000}) {
			t.Errorf("第 %d 筆是 %+v", key, got)
		}
	}
}

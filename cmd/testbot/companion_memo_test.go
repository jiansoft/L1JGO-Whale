package main

import "testing"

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

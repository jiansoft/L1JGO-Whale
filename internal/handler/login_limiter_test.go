package handler

import (
	"testing"
	"time"
)

func TestLoginLimiter(t *testing.T) {
	l := &loginLimiter{max: 2, byIP: make(map[string]*loginWindow)}
	now := time.Now()
	for i, want := range []int{1, 2, 3} {
		if got := l.take("a", now.Add(time.Duration(i)*time.Second)); got != want {
			t.Fatalf("第 %d 次累計 %d", want, got)
		}
	}
	if l.take("b", now) != 1 {
		t.Fatal("不同 IP 要分開計算")
	}
	l.refund("a")
	l.refund("unknown")
	if got := l.take("a", now.Add(59*time.Second)); got != 3 {
		t.Fatalf("退回一次後累計 %d", got)
	}
	// 一分鐘後重新計算，久未使用的 IP 要清掉
	if l.take("a", now.Add(time.Minute)) != 1 || len(l.byIP) != 1 {
		t.Fatalf("過期後要重新計算 %v", l.byIP)
	}
}

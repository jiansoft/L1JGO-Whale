package handler

import (
	"testing"
	"time"
)

func TestLoginLimiterWindow(t *testing.T) {
	l := &loginLimiter{max: 2, byIP: make(map[string]*loginWindow)}
	now := time.Now()
	a, b := l.window("a", now), l.window("b", now)
	a.failed, a.warned, b.running, b.failed = 2, true, 1, 1
	if l.window("a", now.Add(59*time.Second)) != a || a.failed != 2 || a == b {
		t.Fatal("同一分鐘內沿用紀錄，不同 IP 分開計算")
	}
	// 一分鐘後重新計算，久未使用的 IP 要清掉；還在驗證的要留著，否則結果回來時對不上
	if l.window("c", now.Add(time.Minute)); len(l.byIP) != 2 || l.byIP["b"] != b {
		t.Fatalf("過期後留下 %v", l.byIP)
	}
	if got := l.window("b", now.Add(time.Minute)); got != b || b.failed != 0 || b.running != 1 {
		t.Fatalf("過期後要重新計算失敗次數 %+v", b)
	}
}

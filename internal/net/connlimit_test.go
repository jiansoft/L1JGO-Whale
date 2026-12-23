package net

import (
	"errors"
	"net"
	"os"
	"testing"
	"time"
)

func TestConnLimits(t *testing.T) {
	tests := []struct {
		name         string
		total, perIP int
	}{
		{"總數上限", 2, 0},
		{"單一 IP 上限", 0, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newTestServer(t, 0, 0, func(s *Server) { s.SetConnLimits(tt.total, tt.perIP) })
			addr := srv.Addr().String()
			dial(t, addr)
			dial(t, addr)
			first := receive(t, srv.NewSessions())
			receive(t, srv.NewSessions())
			if first.RemoteIP() != "127.0.0.1" {
				t.Fatalf("來源 IP %q", first.RemoteIP())
			}

			for range 2 {
				extra, err := net.Dial("tcp", addr)
				if err != nil {
					t.Fatal(err)
				}
				defer extra.Close()
				_ = extra.SetDeadline(time.Now().Add(5 * time.Second))
				if n, err := extra.Read(make([]byte, 1)); n != 0 || err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
					t.Fatalf("超過上限要直接斷線：n=%d err=%v", n, err)
				}
			}

			// 離線後名額要還回來，重複關閉也只還一次
			first.Close()
			first.Close()
			dial(t, addr)
			receive(t, srv.NewSessions())
			srv.limiter.mu.Lock()
			defer srv.limiter.mu.Unlock()
			if srv.limiter.total != 2 || srv.limiter.byIP["127.0.0.1"] != 2 {
				t.Fatalf("名額計數 %d %v", srv.limiter.total, srv.limiter.byIP)
			}
		})
	}
}

func TestConnLimiterForgetsIdleIPs(t *testing.T) {
	l := connLimiter{maxPerIP: 1, byIP: make(map[string]int)}
	if !l.acquire("a") || l.acquire("a") || !l.acquire("b") {
		t.Fatal("各 IP 要分開計算")
	}
	l.release("a")
	l.release("b")
	if len(l.byIP) != 0 || l.total != 0 {
		t.Fatalf("離線後不可留下紀錄 %v %d", l.byIP, l.total)
	}
}

func TestHostOf(t *testing.T) {
	for in, want := range map[string]string{"10.0.0.1:7001": "10.0.0.1", "[::1]:80": "::1", "pipe": "pipe"} {
		if got := hostOf(in); got != want {
			t.Errorf("hostOf(%q)=%q", in, got)
		}
	}
}

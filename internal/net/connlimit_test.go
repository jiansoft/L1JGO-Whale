package net

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/ipban"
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
				wantRefused(t, addr)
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

// wantRefused 確認新連線直接被斷開，收不到任何資料。
func wantRefused(t *testing.T, addr string) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if n, err := conn.Read(make([]byte, 1)); n != 0 || err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("要直接斷線：n=%d err=%v", n, err)
	}
}

// 封鎖的 IP 連不進來，也不佔名額；解除後立刻可以連線。
func TestBannedIPs(t *testing.T) {
	srv := newTestServer(t, 0, 0, func(s *Server) { s.SetBannedIPs(ipban.List{netip.MustParsePrefix("127.0.0.0/24")}) })
	addr := srv.Addr().String()
	wantRefused(t, addr)
	srv.SetBannedIPs(ipban.List{netip.MustParsePrefix("10.0.0.0/24")})
	dial(t, addr)
	receive(t, srv.NewSessions())
	srv.limiter.mu.Lock()
	defer srv.limiter.mu.Unlock()
	if srv.limiter.total != 1 {
		t.Fatalf("被拒絕的連線不可佔名額：%d", srv.limiter.total)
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

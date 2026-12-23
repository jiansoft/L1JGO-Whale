package net

import (
	"bytes"
	"errors"
	"io"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
	"go.uber.org/zap"
)

func newTestServer(t *testing.T, write, login time.Duration, setup ...func(*Server)) *Server {
	t.Helper()
	srv, err := NewServer("127.0.0.1:0", 8, 64, 0, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	srv.SetTimeouts(write, login)
	for _, f := range setup {
		f(srv)
	}
	go srv.AcceptLoop()
	t.Cleanup(srv.Shutdown)
	return srv
}

func (c *client) read() (string, error) {
	frame, err := ReadFrame(c.conn)
	return string(c.dec.Decrypt(frame)), err
}

func TestCloseAfterFlushDeliversPendingPackets(t *testing.T) {
	srv := newTestServer(t, 0, 0)
	for range 50 { // 斷線與寫出由不同 goroutine 執行，多跑幾次涵蓋不同先後
		cli := dial(t, srv.Addr().String())
		sess := receive(t, srv.NewSessions())
		want := []string{string(bytes.Repeat([]byte("a"), maxBatchBytes)), "bye", "reason"}
		for _, p := range want {
			sess.Send([]byte(p))
		}
		sess.CloseAfterFlush()
		if !sess.IsClosed() || sess.State() != packet.StateDisconnecting {
			t.Fatal("呼叫後立即視為已關閉")
		}
		sess.Send([]byte("too late"))
		sess.CloseAfterFlush()
		sess.Close()
		for i, p := range want {
			if got, err := cli.read(); err != nil || got != p {
				t.Fatalf("第 %d 個封包：長度 %d err=%v", i, len(got), err)
			}
		}
		if _, err := cli.read(); !errors.Is(err, io.EOF) {
			t.Fatalf("送完後要斷線：%v", err)
		}
	}
}

func TestLoginTimeout(t *testing.T) {
	srv := newTestServer(t, 3*time.Second, 300*time.Millisecond)
	addr := srv.Addr().String()
	member := dial(t, addr)
	online := receive(t, srv.NewSessions())
	online.SetState(packet.StateAuthenticated)
	idle := dial(t, addr)
	stranger := receive(t, srv.NewSessions())
	if online.writeTimeout != 3*time.Second {
		t.Fatalf("寫入期限 %v", online.writeTimeout)
	}

	if _, err := idle.read(); !errors.Is(err, io.EOF) || !stranger.IsClosed() {
		t.Fatalf("逾時沒有登入要斷線：%v", err)
	}
	member.send("still here") // 比較早連線，期限已過
	if got := receive(t, online.InQueue); string(got) != "still here" || online.IsClosed() {
		t.Fatalf("登入後不受期限限制：%q", got)
	}
}

// brokenListener 的 Accept 一律失敗。
type brokenListener struct {
	net.Listener
	attempts int
}

func (l *brokenListener) Accept() (net.Conn, error) {
	l.attempts++
	return nil, errors.New("too many open files")
}
func (l *brokenListener) Close() error { return nil }

func TestAcceptLoopBacksOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ln := &brokenListener{}
		srv := &Server{listener: ln, closeCh: make(chan struct{}), log: zap.NewNop()}
		done := make(chan struct{})
		go func() { srv.AcceptLoop(); close(done) }()
		time.Sleep(10 * time.Second)
		synctest.Wait()
		// 5、10、20…640 毫秒共 8 次約 1.3 秒，之後每秒一次
		if ln.attempts < 10 || ln.attempts > 20 {
			t.Errorf("10 秒內重試 %d 次", ln.attempts)
		}
		srv.Shutdown()
		<-done
	})
}

func TestOversizedPacketIsDropped(t *testing.T) {
	srv := newTestServer(t, 0, 0)
	cli := dial(t, srv.Addr().String())
	sess := receive(t, srv.NewSessions())
	sess.Send(make([]byte, maxPayloadBytes+1))
	sess.Send(make([]byte, maxPayloadBytes))
	sess.Send([]byte("next"))
	sess.FlushOutput()
	if got, err := cli.read(); err != nil || len(got) != maxPayloadBytes {
		t.Fatalf("長度上限內要照常送出：%d %v", len(got), err)
	}
	if got, err := cli.read(); err != nil || got != "next" {
		t.Fatalf("捨棄過長封包後連線要維持正常：%q %v", got, err)
	}
}

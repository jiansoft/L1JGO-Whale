package net

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// panicListener 讓第一條連線在指定的時機 panic，之後的連線都正常。
type panicListener struct {
	net.Listener
	onRead  bool
	onWrite int32 // 第幾次寫入時 panic；0 代表不會
	used    atomic.Bool
}

func (l *panicListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil || l.used.Swap(true) {
		return conn, err
	}
	return &panicConn{Conn: conn, onRead: l.onRead, onWrite: l.onWrite}, nil
}

type panicConn struct {
	net.Conn
	onRead  bool
	onWrite int32
	writes  atomic.Int32
}

func (c *panicConn) Read(p []byte) (int, error) {
	if c.onRead {
		panic("讀取異常")
	}
	return c.Conn.Read(p)
}

func (c *panicConn) Write(p []byte) (int, error) {
	if c.writes.Add(1) == c.onWrite {
		panic("寫入異常")
	}
	return c.Conn.Write(p)
}

// 一條連線發生異常只會讓它自己斷線並歸還名額，伺服器要繼續服務其他人。
func TestPanicOnlyDropsOneConnection(t *testing.T) {
	for name, tt := range map[string]struct {
		listener  *panicListener
		connected bool // 異常前已交給遊戲主迴圈
	}{
		"建立連線": {&panicListener{onWrite: 1}, false},
		"讀取":   {&panicListener{onRead: true}, true},
		"寫入":   {&panicListener{onWrite: 2}, true},
	} {
		t.Run(name, func(t *testing.T) {
			core, logs := observer.New(zap.ErrorLevel)
			srv := newTestServer(t, 0, 0, func(s *Server) {
				tt.listener.Listener = s.listener
				s.listener, s.log = tt.listener, zap.New(core)
				s.SetConnLimits(1, 1)
			})
			bad, err := net.Dial("tcp", srv.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer bad.Close()
			if tt.connected {
				sess := receive(t, srv.NewSessions())
				sess.Send([]byte("hi"))
				sess.FlushOutput()
			}
			// 伺服器端關閉後讀取會結束（EOF 或連線重設都可以，逾時不行）
			_ = bad.SetReadDeadline(time.Now().Add(5 * time.Second))
			for buf := make([]byte, 256); err == nil; {
				_, err = bad.Read(buf)
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				t.Fatal("發生異常的連線沒有斷線")
			}
			// 連線先關閉，日誌隨後才寫入
			for deadline := time.Now().Add(5 * time.Second); logs.FilterMessage("背景工作發生異常").Len() != 1; time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("異常要寫入日誌：%v", logs.All())
				}
			}

			good := dial(t, srv.Addr().String())
			sess := receive(t, srv.NewSessions())
			sess.Send([]byte("hello"))
			sess.FlushOutput()
			if got, err := good.read(); err != nil || got != "hello" {
				t.Fatalf("其他連線應正常，收到 %q err=%v", got, err)
			}
		})
	}
}

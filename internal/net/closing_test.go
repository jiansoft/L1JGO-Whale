package net

import (
	"io"
	"net"
	"testing"
	"testing/synctest"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

// 斷線時，讀取與寫出的 goroutine 不管停在哪一步都要結束。
func TestLoopsStopWhenConnectionEnds(t *testing.T) {
	broken := func(rest ...[]byte) *Session {
		conn, _ := net.Pipe()
		return &Session{conn: &batchConn{Conn: conn, dst: failWriter{}}, cipher: NewCipher(42), OutQueue: make(chan []byte, 2), closeCh: make(chan struct{}), log: zap.NewNop(), drain: true, rest: rest}
	}
	writing := broken()
	writing.OutQueue <- []byte("寫不出去")
	if writing.writeLoop(); !writing.IsClosed() {
		t.Error("寫不出去就要斷線")
	}

	queued := broken([]byte("後面的"))
	queued.OutQueue <- []byte("寫不出去")
	queued.drainOutput()
	left := broken([]byte("寫不出去"), []byte("後面的"))
	left.drainOutput()
	for _, s := range []*Session{queued, left} {
		if n := s.conn.(*batchConn).writes; n != 1 {
			t.Errorf("送告別封包失敗後又寫了 %d 次", n-1)
		}
	}

	synctest.Test(t, func(t *testing.T) {
		c := &streamConn{}
		c.src.Reset([]byte{3, 0, 1, 4, 0, 1, 2})
		s := streamSession(c, 0)
		done := make(chan struct{})
		go func() { s.readLoop(); close(done) }()
		synctest.Wait() // 主迴圈沒空收，停在這裡
		s.Close()
		<-done
		if left := c.src.Len(); left == 7 {
			t.Error("應該已經讀了第一個封包")
		}
		if s.readLoop(); len(s.InQueue) != 0 {
			t.Error("斷線後不再收封包")
		}
	})
}

func TestFullQueueRefusesNewConnection(t *testing.T) {
	conn, peer := net.Pipe()
	go io.Copy(io.Discard, peer) // 收下歡迎封包
	srv := &Server{newConns: make(chan *Session), deadCh: make(chan uint64), log: zap.NewNop(), inSize: 1, outSize: 1}
	released := make(chan struct{})
	srv.startSession(&limitedConn{Conn: conn, release: func() { close(released) }})
	receive(t, released)
	srv.NotifyDead(1) // 沒有人在收也不會卡住
}

func TestDebugLogShowsPackets(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	s := &Session{cipher: NewCipher(42), log: zap.New(core)}
	s.appendFrame(nil, []byte{10, 1, 2})
	if logs.Len() != 1 || logs.All()[0].ContextMap()["op"] != "0x0A(10)" {
		t.Errorf("應該記下操作碼：%+v", logs.All())
	}
}

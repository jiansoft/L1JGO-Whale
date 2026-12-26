package net

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"slices"
	"testing"
	"time"

	"go.uber.org/zap"
)

type batchConn struct {
	net.Conn
	dst      io.Writer
	writes   int
	maxWrite int
}

func (c *batchConn) SetWriteDeadline(time.Time) error { return nil }
func (c *batchConn) Write(p []byte) (int, error) {
	c.writes++
	c.maxWrite = max(c.maxWrite, len(p))
	return c.dst.Write(p)
}

func TestWriteBatch(t *testing.T) {
	var wire bytes.Buffer
	conn := &batchConn{dst: &wire}
	s := &Session{conn: conn, cipher: NewCipher(42), OutQueue: make(chan []byte, 2), log: zap.NewNop()}
	peer := NewCipher(42)
	shared := []byte("broadcast")
	for i, size := range []int{4, 4096, 1, 32} {
		last := bytes.Repeat([]byte{7}, size)
		s.OutQueue <- []byte("x")
		s.OutQueue <- last
		if !s.writeBatch(shared) || conn.writes != i+1 {
			t.Fatalf("batch %d: writes=%d", i, conn.writes)
		}
		for _, want := range [][]byte{[]byte("broadcast"), []byte("x"), last} {
			got, err := ReadFrame(&wire)
			if err != nil || !bytes.Equal(peer.Decrypt(got), want) {
				t.Fatalf("batch %d: frame length %d, err=%v", i, len(want), err)
			}
		}
		if wire.Len() != 0 || string(shared) != "broadcast" {
			t.Fatal("unexpected trailing bytes or modified source")
		}
	}
}

func TestWriteBatchBoundaries(t *testing.T) {
	var wire bytes.Buffer
	var sizes []int
	conn := &batchConn{dst: writerFunc(func(p []byte) (int, error) {
		sizes = append(sizes, len(p))
		return wire.Write(p)
	})}
	s := &Session{conn: conn, cipher: NewCipher(42), OutQueue: make(chan []byte, 6), log: zap.NewNop()}
	var frames [][]byte
	for i, n := range []int{8190, 8190, 5, 65533, 8191, 8190} {
		p := bytes.Repeat([]byte{byte(i)}, n)
		frames = append(frames, p)
		s.OutQueue <- p
	}
	if !s.writeBatch(<-s.OutQueue) || !slices.Equal(sizes, []int{16384, 7, 65535, 8193, 8192}) {
		t.Fatalf("write sizes %v", sizes)
	}
	peer := NewCipher(42)
	for i, p := range frames {
		got, err := ReadFrame(&wire)
		if err != nil || !bytes.Equal(peer.Decrypt(got), p) {
			t.Fatalf("frame %d: %v", i, err)
		}
	}
	if wire.Len() != 0 || cap(s.writeBuf) > 16384 {
		t.Fatal("trailing bytes or oversized retained buffer")
	}
}

type writerFunc func([]byte) (int, error)

func (w writerFunc) Write(p []byte) (int, error) { return w(p) }

func TestWriteBatchStopsOnError(t *testing.T) {
	conn := &batchConn{dst: failWriter{}}
	s := &Session{conn: conn, cipher: NewCipher(42), OutQueue: make(chan []byte, 2), log: zap.NewNop()}
	s.OutQueue <- []byte("next")
	s.OutQueue <- []byte("last")
	if s.writeBatch(make([]byte, maxBatchBytes-2)) || conn.writes != 1 || len(s.OutQueue) != 1 {
		t.Fatal("expected immediate stop after first failed write")
	}
}

func BenchmarkWriteBatch(b *testing.B) {
	for _, count := range []int{1, 50, 2048} {
		b.Run(fmt.Sprintf("%d_frames", count), func(b *testing.B) {
			conn := &batchConn{dst: io.Discard}
			s := &Session{conn: conn, cipher: NewCipher(42), OutQueue: make(chan []byte, count), log: zap.NewNop()}
			data := bytes.Repeat([]byte{42}, 64)
			b.ReportAllocs()
			for b.Loop() {
				for i := 1; i < count; i++ {
					s.OutQueue <- data
				}
				if !s.writeBatch(data) {
					b.Fatal("write failed")
				}
			}
			b.ReportMetric(float64(conn.maxWrite), "max-write-B")
			b.ReportMetric(float64(conn.writes)/float64(b.N), "writes/op")
		})
	}
}

func TestFlushOutputReleasesPackets(t *testing.T) {
	for _, limit := range []int{3, 1} {
		t.Run(fmt.Sprintf("capacity_%d", limit), func(t *testing.T) {
			conn, peer := net.Pipe()
			defer peer.Close()
			s := NewSession(conn, 1, 1, limit, 0, zap.NewNop())
			defer s.Close()
			for _, value := range []string{"first", "second", "third"} {
				s.Send([]byte(value))
			}
			s.FlushOutput()
			if s.IsClosed() || len(s.OutQueue) != limit || len(s.outBuf) != 3-limit {
				t.Fatal("unexpected queue or connection state")
			}
			for _, want := range []string{"first", "second", "third"} { // 放不下的下一次再送，順序不變
				if len(s.OutQueue) == 0 {
					s.FlushOutput()
				}
				if got := string(<-s.OutQueue); got != want {
					t.Fatalf("got %q, want %q", got, want)
				}
			}
			for i, p := range s.outBuf[:cap(s.outBuf)] {
				if p != nil {
					t.Fatalf("outBuf still references packet %d", i)
				}
			}
		})
	}
}

// 關閉前佇列放不下的封包也要送到，順序不變。
func TestCloseAfterFlushSendsBacklog(t *testing.T) {
	conn, peer := net.Pipe()
	defer peer.Close()
	s := NewSession(conn, 1, 1, 1, 0, zap.NewNop())
	s.cipher = NewCipher(42)
	want := []string{"first", "second", "third"}
	for _, value := range want {
		s.Send([]byte(value))
	}
	s.CloseAfterFlush()
	if !s.IsClosed() {
		t.Fatal("呼叫後就要算已關閉")
	}
	go s.writeLoop()
	cipher := NewCipher(42)
	for _, value := range want {
		got, err := ReadFrame(peer)
		if err != nil || string(cipher.Decrypt(got)) != value {
			t.Fatalf("應該收到 %q，錯誤是 %v", value, err)
		}
	}
	if _, err := ReadFrame(peer); err == nil {
		t.Error("送完就要斷線")
	}
}

func BenchmarkFlushOutput(b *testing.B) {
	const count = 50
	s := &Session{OutQueue: make(chan []byte, count), outBuf: make([][]byte, 0, count)}
	var packets [count][]byte
	for i := range packets {
		packets[i] = make([]byte, 64)
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, p := range packets {
			s.Send(p)
		}
		s.FlushOutput()
		for range count {
			<-s.OutQueue
		}
	}
	var refs int
	for _, p := range s.outBuf[:cap(s.outBuf)] {
		if p != nil {
			refs++
		}
	}
	b.ReportMetric(float64(refs), "retained-refs")
}

package net

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"go.uber.org/zap"
)

type batchConn struct {
	net.Conn
	dst    io.Writer
	writes int
}

func (c *batchConn) SetWriteDeadline(time.Time) error { return nil }
func (c *batchConn) Write(p []byte) (int, error) {
	c.writes++
	return c.dst.Write(p)
}

func TestWriteBatch(t *testing.T) {
	var wire bytes.Buffer
	conn := &batchConn{dst: &wire}
	s := &Session{conn: conn, cipher: NewCipher(42), OutQueue: make(chan []byte, 2), log: zap.NewNop()}
	peer := NewCipher(42)
	shared := []byte("broadcast")
	for i, size := range []int{4, 4096, 1, 65533, 32} {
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

func BenchmarkWriteBatch(b *testing.B) {
	for _, count := range []int{1, 50} {
		b.Run(fmt.Sprintf("%d_frames", count), func(b *testing.B) {
			s := &Session{conn: &batchConn{dst: io.Discard}, cipher: NewCipher(42), OutQueue: make(chan []byte, count), log: zap.NewNop()}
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
			if s.IsClosed() != (limit < 3) || len(s.OutQueue) != limit || len(s.outBuf) != 0 {
				t.Fatal("unexpected queue or connection state")
			}
			for _, want := range []string{"first", "second", "third"}[:limit] {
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

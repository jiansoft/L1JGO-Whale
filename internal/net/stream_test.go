package net

import (
	"bufio"
	"bytes"
	"net"
	"testing"

	"github.com/l1jgo/server/internal/net/packet"
	"go.uber.org/zap"
)

type streamConn struct {
	net.Conn
	src   bytes.Reader
	limit int
	reads int
}

func (c *streamConn) Read(p []byte) (int, error) {
	if c.limit > 0 && len(p) > c.limit {
		p = p[:c.limit]
	}
	n, err := c.src.Read(p)
	if n > 0 {
		c.reads++
	}
	return n, err
}
func (*streamConn) Close() error { return nil }

func streamSession(c *streamConn, capacity int) *Session {
	return &Session{conn: c, cipher: NewCipher(42), InQueue: make(chan []byte, capacity), closeCh: make(chan struct{}), log: zap.NewNop()}
}

func TestReadLoopStream(t *testing.T) {
	var wire bytes.Buffer
	enc := NewCipher(42)
	frames := [][]byte{[]byte("first"), []byte("x"), bytes.Repeat([]byte{4}, 63), bytes.Repeat([]byte{5}, 64), bytes.Repeat([]byte{6}, 65), bytes.Repeat([]byte{7}, 65533), []byte("last")}
	for _, frame := range frames {
		if err := WriteFrame(&wire, enc.Encrypt(bytes.Clone(frame))); err != nil {
			t.Fatal(err)
		}
	}
	wire.Write([]byte{8, 0, 1}) // truncated final frame
	for _, limit := range []int{0, 1, 17} {
		c := &streamConn{limit: limit}
		c.src.Reset(wire.Bytes())
		s := streamSession(c, len(frames)+1)
		s.readLoop()
		if limit == 0 && c.reads >= 2*len(frames) {
			t.Fatalf("expected combined reads, got %d", c.reads)
		}
		if !s.IsClosed() || len(s.InQueue) != len(frames) {
			t.Fatalf("limit %d: closed=%v queued=%d", limit, s.IsClosed(), len(s.InQueue))
		}
		for i, want := range frames {
			if got := <-s.InQueue; !bytes.Equal(got, want) {
				t.Fatalf("limit %d: frame %d mismatch", limit, i)
			}
		}
	}
}

func TestDispatchInputLifetime(t *testing.T) {
	const count = 512
	var wire bytes.Buffer
	enc := NewCipher(42)
	for i := range count {
		frame := []byte{7, byte(i), byte(i >> 8), 42}
		if err := WriteFrame(&wire, enc.Encrypt(frame)); err != nil {
			t.Fatal(err)
		}
	}
	c := &streamConn{}
	c.src.Reset(wire.Bytes())
	s := streamSession(c, 2)
	defer s.Close()
	reg := packet.NewRegistry(zap.NewNop())
	var saved [][]byte
	reg.Register(7, []packet.SessionState{packet.StateHandshake, packet.StateDisconnecting}, func(_ any, r *packet.Reader) {
		saved = append(saved, r.ReadBytes(10))
	})
	go s.readLoop()
	for range count {
		if err := s.DispatchInput(reg, receive(t, s.InQueue)); err != nil {
			t.Fatal(err)
		}
	}
	receive(t, s.closeCh)
	if len(saved) != count {
		t.Fatalf("dispatched %d packets", len(saved))
	}
	for i, got := range saved {
		if !bytes.Equal(got, []byte{byte(i), byte(i >> 8), 42}) {
			t.Fatalf("packet %d changed: %v", i, got)
		}
	}
}

func BenchmarkReadLoop(b *testing.B) {
	const count = 500
	var wire bytes.Buffer
	enc := NewCipher(42)
	for i := range count {
		if err := WriteFrame(&wire, enc.Encrypt(bytes.Repeat([]byte{byte(i)}, 64))); err != nil {
			b.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name  string
		limit int
	}{{"single", 66}, {"burst", 0}} {
		b.Run(tc.name, func(b *testing.B) {
			c := &streamConn{limit: tc.limit}
			b.ReportAllocs()
			for b.Loop() {
				c.src.Reset(wire.Bytes())
				s := streamSession(c, count)
				s.readLoop()
				if len(s.InQueue) != count {
					b.Fatal("missing frames")
				}
				for range count {
					releaseInput(<-s.InQueue)
				}
			}
			b.ReportMetric(float64(c.reads)/float64(b.N), "reads/op")
		})
	}
}

// BenchmarkFrameTCP compares direct and buffered reads over a persistent loopback connection.
func BenchmarkFrameTCP(b *testing.B) {
	var wire bytes.Buffer
	for range 50 {
		if err := WriteFrame(&wire, make([]byte, 64)); err != nil {
			b.Fatal(err)
		}
	}
	for _, mode := range []string{"direct", "buffered"} {
		b.Run(mode, func(b *testing.B) {
			ln, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				b.Fatal(err)
			}
			defer ln.Close()
			sender, err := net.Dial("tcp4", ln.Addr().String())
			if err != nil {
				b.Fatal(err)
			}
			defer sender.Close()
			receiver, err := ln.Accept()
			if err != nil {
				b.Fatal(err)
			}
			defer receiver.Close()
			reader := bufio.NewReader(receiver)
			var header [2]byte
			b.ReportAllocs()
			for b.Loop() {
				if _, err := sender.Write(wire.Bytes()); err != nil {
					b.Fatal(err)
				}
				for range 50 {
					if mode == "direct" {
						_, err = ReadFrame(receiver)
					} else {
						_, err = readFrame(reader, &header, false)
					}
					if err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}

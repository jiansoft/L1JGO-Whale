package net

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
	"go.uber.org/zap"
)

// L1J_TCP_LOAD=1 go test ./internal/net -run '^TestTCPLoad$' -count=3 -v
// Each worker drives one loopback client and immediately dispatches its session's
// input. This measures transport under load without a game tick or database.
func TestTCPLoad(t *testing.T) {
	if os.Getenv("L1J_TCP_LOAD") != "1" {
		t.Skip("set L1J_TCP_LOAD=1 to run loopback load tests")
	}
	for _, tc := range []struct{ clients, batch, rounds int }{{100, 1, 2000}, {500, 1, 800}, {500, 16, 200}} {
		t.Run(fmt.Sprintf("clients%d_batch%d", tc.clients, tc.batch), func(t *testing.T) {
			runTCPLoad(t, tc.clients, tc.batch, tc.rounds)
		})
	}
}

func runTCPLoad(t *testing.T, n, batch, rounds int) {
	log := zap.NewNop()
	srv, err := NewServer("127.0.0.1:0", 128, 2048, 0, log)
	if err != nil {
		t.Fatal(err)
	}
	go srv.AcceptLoop()
	defer srv.Shutdown()
	reg := packet.NewRegistry(log)
	reg.Register(1, []packet.SessionState{packet.StateHandshake}, func(session any, r *packet.Reader) {
		session.(*Session).Send(r.ReadBytes(r.Remaining()))
	})
	latencies := make([]time.Duration, n*rounds)
	start := make(chan struct{})
	var ready, done sync.WaitGroup
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer done.Wait()
	defer cancel()
	for id := range n {
		c := dial(t, srv.Addr().String())
		s := receive(t, srv.NewSessions())
		t.Cleanup(s.Close)
		if err := c.conn.SetDeadline(time.Now().Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		ready.Add(1)
		done.Go(func() {
			request := make([]byte, 66*batch)
			response := make([]byte, 65*batch)
			want := make([]byte, 63)
			binary.LittleEndian.PutUint32(want, uint32(id))
			exchange := func(round int) error {
				for j := range batch {
					frame := request[j*66:][:66]
					binary.LittleEndian.PutUint16(frame, 66)
					frame[2] = 1
					binary.LittleEndian.PutUint32(want[4:], uint32(round*batch+j))
					copy(frame[3:], want)
					c.enc.Encrypt(frame[2:])
				}
				if _, err := c.conn.Write(request); err != nil {
					return err
				}
				for range batch {
					select {
					case p := <-s.InQueue:
						if err := s.DispatchInput(reg, p); err != nil {
							return err
						}
					case <-s.closeCh:
						return io.ErrUnexpectedEOF
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				s.FlushOutput()
				if _, err := io.ReadFull(c.conn, response); err != nil {
					return err
				}
				for j := range batch {
					frame := response[j*65:][:65]
					binary.LittleEndian.PutUint32(want[4:], uint32(round*batch+j))
					if binary.LittleEndian.Uint16(frame) != 65 || !bytes.Equal(c.dec.Decrypt(frame[2:]), want) {
						return fmt.Errorf("invalid reply %d", j)
					}
				}
				return nil
			}
			err := exchange(0)
			ready.Done()
			if err != nil {
				t.Errorf("client %d warmup: %v", id, err)
				return
			}
			select {
			case <-start:
			case <-ctx.Done():
				return
			}
			for round := range rounds {
				before := time.Now()
				if err := exchange(round + 1); err != nil {
					t.Errorf("client %d round %d: %v", id, round, err)
					return
				}
				latencies[id*rounds+round] = time.Since(before)
			}
		})
	}
	ready.Wait()
	runtime.GC()
	var a, z runtime.MemStats
	runtime.ReadMemStats(&a)
	begin := time.Now()
	close(start)
	done.Wait()
	seconds := time.Since(begin).Seconds()
	runtime.ReadMemStats(&z)
	if t.Failed() {
		return
	}
	slices.Sort(latencies)
	count := n * rounds * batch
	t.Logf("clients=%d batch=%d replies=%d replies/s=%.0f p95_us=%d p99_us=%d alloc_B/reply=%.1f allocs/reply=%.2f heap_start_MiB=%.1f gc=%d gc/s=%.2f",
		n, batch, count, float64(count)/seconds,
		latencies[len(latencies)*95/100-1].Microseconds(), latencies[len(latencies)*99/100-1].Microseconds(),
		float64(z.TotalAlloc-a.TotalAlloc)/float64(count), float64(z.Mallocs-a.Mallocs)/float64(count),
		float64(a.HeapAlloc)/(1<<20), z.NumGC-a.NumGC, float64(z.NumGC-a.NumGC)/seconds)
}

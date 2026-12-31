package net

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"runtime"
	"slices"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/l1jgo/server/internal/parallel"
)

func TestCipherRoundTrip(t *testing.T) {
	enc, dec := NewCipher(12345), NewCipher(12345)
	// 金鑰每包滾動，連續多包都要解得回來
	for i := range 20 {
		plain := []byte("payload number 0123456789")
		plain[0] = byte(i)
		data := bytes.Clone(plain)
		enc.Encrypt(data)
		if bytes.Equal(data, plain) {
			t.Fatal("加密後不應與原文相同")
		}
		if dec.Decrypt(data); !bytes.Equal(data, plain) {
			t.Fatalf("第 %d 包解密失敗", i)
		}
	}
	short := []byte{1, 2, 3}
	if !bytes.Equal(enc.Encrypt(short), []byte{1, 2, 3}) || !bytes.Equal(dec.Decrypt(short), []byte{1, 2, 3}) {
		t.Fatal("少於 4 bytes 不處理")
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("boom") }

func TestFrames(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteFrame(&buf, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	got, err := ReadFrame(&buf)
	if err != nil || string(got) != "hello" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	for name, input := range map[string][]byte{"沒有標頭": {1}, "長度太小": {2, 0}, "內容不足": {10, 0, 1}} {
		if _, err := ReadFrame(bytes.NewReader(input)); err == nil {
			t.Errorf("%s 應回報錯誤", name)
		}
	}
	if err := WriteFrame(failWriter{}, []byte("x")); err == nil {
		t.Error("寫入失敗應回報")
	}
	if err := WriteFrame(&buf, make([]byte, maxPayloadBytes+1)); err == nil {
		t.Error("超過上限的封包應回報錯誤")
	}
}

// client 模擬遊戲客戶端：讀初始封包取得金鑰，之後用同一套加密收送。
type client struct {
	t        *testing.T
	conn     net.Conn
	enc, dec *Cipher
}

func dial(t *testing.T, addr string) *client {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	init := make([]byte, 18)
	if _, err := io.ReadFull(conn, init); err != nil {
		t.Fatal(err)
	}
	seed := int32(binary.LittleEndian.Uint32(init[3:7]))
	return &client{t: t, conn: conn, enc: NewCipher(seed), dec: NewCipher(seed)}
}

func (c *client) send(data string) {
	c.t.Helper()
	payload := []byte(data)
	c.enc.Encrypt(payload)
	if err := WriteFrame(c.conn, payload); err != nil {
		c.t.Fatal(err)
	}
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("逾時")
		panic("unreachable")
	}
}

func TestServerSession(t *testing.T) {
	srv, err := NewServer("127.0.0.1:0", 8, 8, 0, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	go srv.AcceptLoop()
	defer srv.Shutdown()

	cli := dial(t, srv.Addr().String())
	sess := receive(t, srv.NewSessions())
	if sess.IP == "" || sess.IsClosed() {
		t.Fatal("連線狀態錯誤")
	}

	cli.send("from client")
	if got := receive(t, sess.InQueue); string(got) != "from client" {
		t.Fatalf("got=%q", got)
	}

	sess.Send([]byte("to client 1"))
	sess.Send([]byte("to client 2"))
	sess.FlushOutput()
	for _, want := range []string{"to client 1", "to client 2"} {
		frame, err := ReadFrame(cli.conn)
		if err != nil {
			t.Fatal(err)
		}
		if got := cli.dec.Decrypt(frame); string(got) != want {
			t.Fatalf("got=%q want %q", got, want)
		}
	}

	store := NewSessionStore()
	store.Add(sess)
	seen := 0
	store.ForEach(func(*Session) { seen++ })
	if store.Get(sess.ID) != sess || seen != 1 || len(store.Raw()) != 1 || store.Len() != 1 {
		t.Fatal("session store 錯誤")
	}
	store.Remove(sess.ID)
	if store.Get(sess.ID) != nil {
		t.Fatal("移除後不應查到")
	}

	srv.NotifyDead(sess.ID)
	if receive(t, srv.DeadSessions()) != sess.ID {
		t.Fatal("死亡通知錯誤")
	}
	for range 100 { // 佇列滿時丟棄，不可阻塞
		srv.NotifyDead(1)
	}

	sess.Close()
	sess.Close()
	sess.Send([]byte("ignored"))
	if !sess.IsClosed() {
		t.Fatal("關閉後狀態錯誤")
	}
}

// 連線很多時分給幾個核心送，每條連線都要送到，也不能送到別人那裡。
func TestFlushAll(t *testing.T) {
	store := NewSessionStore()
	const crowd = 5 * flushShare
	conn, other := net.Pipe() // 只看佇列，不會真的送出去
	defer conn.Close()
	defer other.Close()
	for id := range uint64(crowd) {
		s := NewSession(conn, id, 1, 4, 0, zap.NewNop())
		if id%2 == 0 {
			store.Add(s)
		}
		if id%10 != 0 { // 有些人沒有東西要送
			s.Send([]byte{byte(id), byte(id >> 8)})
		}
		if id%2 != 0 { // 加入之前就有東西要送的也要送到
			store.Add(s)
		}
	}
	store.FlushAll()
	for id, s := range store.Raw() {
		if id%10 == 0 {
			if s.OutQueue.Len() != 0 {
				t.Fatalf("%d 沒有東西要送，卻送了 %d 個", id, s.OutQueue.Len())
			}
			continue
		}
		if s.OutQueue.Len() != 1 || len(s.outBuf) != 0 {
			t.Fatalf("%d 送出 %d 個、剩下 %d 個，應該是 1 與 0", id, s.OutQueue.Len(), len(s.outBuf))
		}
		if p := s.OutQueue.Pop(); p[0] != byte(id) || p[1] != byte(id>>8) {
			t.Fatalf("%d 收到別人的封包 %v", id, p)
		}
	}
	if time.Since(store.FlushedAt) > time.Minute || len(store.due.list) != 0 || store.due.list[:1][0] != nil {
		t.Errorf("要記下送出的時間，也不要留著連線：%v、%d 條", store.FlushedAt, len(store.due.list))
	}

	// 佇列放不下的（容量 4）下一次接著送，順序不變；已經自己送過的不會再送一次
	busy, quick := store.Get(1), store.Get(2)
	for i := range byte(6) {
		busy.Send([]byte{i})
	}
	quick.Send([]byte{9})
	quick.FlushOutput()
	quick.Send([]byte{10})
	for want := range byte(6) {
		if want%4 == 0 {
			store.FlushAll()
		}
		if got := busy.OutQueue.Pop(); got[0] != want {
			t.Fatalf("第 %d 個收到 %v", want, got)
		}
	}
	if quick.OutQueue.Len() != 2 || len(store.due.list) != 0 || busy.queued || quick.queued {
		t.Errorf("各送一次就好：佇列 %d 個，還在名單上的 %d 條", quick.OutQueue.Len(), len(store.due.list))
	}
}

// 更新畫面時好幾個核心同時送封包給不同的人，每個人都要排進待送名單；漏掉的人會一直等到自己送封包才收得到。
func TestSendTogether(t *testing.T) {
	store := NewSessionStore()
	conn, other := net.Pipe() // 只看佇列，不會真的送出去
	defer conn.Close()
	defer other.Close()
	crowd := make([]*Session, 4000)
	for id := range crowd {
		crowd[id] = NewSession(conn, uint64(id), 1, 64, 0, zap.NewNop())
		store.Add(crowd[id])
	}
	for round := range 20 {
		parallel.Do(len(crowd), 1, func(_, _, from, to int) {
			for _, s := range crowd[from:to] {
				s.Send([]byte{byte(round)})
			}
		})
		store.FlushAll()
		for id, s := range crowd {
			if s.OutQueue.Len() != round+1 {
				t.Fatalf("第 %d 次，%d 收到 %d 個封包", round+1, id, s.OutQueue.Len())
			}
		}
	}
}

func TestSessionLimits(t *testing.T) {
	srv, err := NewServer("127.0.0.1:0", 1, 1, 2, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	go srv.AcceptLoop()
	defer srv.Shutdown()

	// 超過每秒封包數即斷線
	cli := dial(t, srv.Addr().String())
	sess := receive(t, srv.NewSessions())
	go func() {
		for {
			select {
			case <-sess.InQueue:
			case <-sess.closeCh:
				return
			}
		}
	}()
	for range 20 {
		payload := []byte("spam")
		cli.enc.Encrypt(payload)
		if WriteFrame(cli.conn, payload) != nil {
			break
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for !sess.IsClosed() {
		if time.Now().After(deadline) {
			t.Fatal("超速未斷線")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 累積太多還沒送出的封包，視為慢速連線
	slow, peer := net.Pipe()
	defer peer.Close()
	stuck := NewSession(slow, 9, 1, 1, 0, zap.NewNop())
	for range 1 + maxBacklog {
		stuck.Send([]byte("1"))
	}
	stuck.FlushOutput()
	if stuck.IsClosed() {
		t.Fatal("佇列放不下時先留著，不該斷線")
	}
	stuck.Send([]byte("2"))
	stuck.FlushOutput()
	if !stuck.IsClosed() || len(stuck.outBuf) != 0 {
		t.Fatal("累積太多應斷線，並放掉留著的封包")
	}

	// 初始封包送不出去時直接關閉
	dead, other := net.Pipe()
	other.Close()
	broken := NewSession(dead, 10, 1, 1, 0, zap.NewNop())
	broken.Start()
	if !broken.IsClosed() {
		t.Fatal("初始封包失敗應關閉")
	}

	if _, err := NewServer("999.999.999.999:1", 1, 1, 0, zap.NewNop()); err == nil {
		t.Fatal("無法監聽應回報錯誤")
	}
}

func TestCipherDeterministicVectorAndLengths(t *testing.T) {
	// 鎖定各種非對齊長度（4..257 bytes）連續滾動金鑰的加解密一致性與確切密文前綴
	enc, dec := NewCipher(0x13579BDF), NewCipher(0x13579BDF)
	lengths := []int{4, 5, 7, 8, 15, 16, 63, 64, 257}
	var firstCipher []byte
	for idx, n := range lengths {
		plain := make([]byte, n)
		for i := range plain {
			plain[i] = byte((idx*37 + i*13 + 5) & 0xff)
		}
		buf := bytes.Clone(plain)
		enc.Encrypt(buf)
		if idx == 0 {
			firstCipher = bytes.Clone(buf)
		}
		if bytes.Equal(buf, plain) {
			t.Fatalf("len=%d 加密後不可與明文相同", n)
		}
		dec.Decrypt(buf)
		if !bytes.Equal(buf, plain) {
			t.Fatalf("len=%d 滾動金鑰還原失敗", n)
		}
	}
	// 用第二次獨立實例確認密文完全決定性（deterministic），並對照 EncryptTo 單趟加密完全一致
	check := NewCipher(0x13579BDF)
	sample := []byte{5, 18, 31, 44}
	check.Encrypt(sample)
	if !bytes.Equal(sample, firstCipher) {
		t.Fatalf("第一包密文改變 got=%x want=%x", sample, firstCipher)
	}

	encInPlace, encOutPlace := NewCipher(9876543), NewCipher(9876543)
	for _, n := range []int{2, 4, 7, 16, 64, 300} {
		orig := bytes.Repeat([]byte{byte(n), 0x3c, 0xa5}, n)[:n]
		inPlace := bytes.Clone(orig)
		outPlace := make([]byte, n)
		encInPlace.Encrypt(inPlace)
		encOutPlace.EncryptTo(outPlace, orig)
		if !bytes.Equal(inPlace, outPlace) {
			t.Fatalf("len=%d EncryptTo 與 Encrypt 結果不一致", n)
		}
	}
}

func TestCipherEncryptMatchesReference(t *testing.T) {
	// 逐位元組對照參考實作（等同 Java Cipher.encrypt）。
	refEncrypt := func(eb *[8]byte, data []byte) {
		if len(data) < 4 {
			return
		}
		ref := binary.LittleEndian.Uint32(data[:4])
		data[0] ^= eb[0]
		for i := 1; i < len(data); i++ {
			data[i] ^= data[i-1] ^ eb[i&7]
		}
		data[3] ^= eb[2]
		data[2] ^= eb[3] ^ data[3]
		data[1] ^= eb[4] ^ data[2]
		data[0] ^= eb[5] ^ data[1]
		updateKey(eb, ref)
	}

	for _, seed := range []int32{1, 42, 0x12345678, 0x7ffffffe} {
		cIn := NewCipher(seed)
		cTo := NewCipher(seed)
		cDec := NewCipher(seed)
		refKey := NewCipher(seed).eb

		for n := 0; n <= 520; n++ {
			orig := make([]byte, n)
			for i := range orig {
				orig[i] = byte(seed>>uint(i&15)) ^ byte(i*37+13)
			}
			want := append([]byte(nil), orig...)
			gotIn := append([]byte(nil), orig...)
			gotTo := make([]byte, n)

			refEncrypt(&refKey, want)
			cIn.Encrypt(gotIn)
			cTo.EncryptTo(gotTo, orig)

			if !bytes.Equal(gotIn, want) {
				t.Fatalf("seed=%d len=%d Encrypt 與參考實作不一致", seed, n)
			}
			if !bytes.Equal(gotTo, want) {
				t.Fatalf("seed=%d len=%d EncryptTo 與參考實作不一致", seed, n)
			}
			cDec.Decrypt(gotTo)
			if !bytes.Equal(gotTo, orig) {
				t.Fatalf("seed=%d len=%d Decrypt(EncryptTo) 未還原明文", seed, n)
			}
		}
	}
}

func TestSessionEmptyAndClosedFlush(t *testing.T) {
	conn, peer := net.Pipe()
	defer peer.Close()
	s := NewSession(conn, 77, 2, 2, 0, zap.NewNop())
	// 空佇列 FlushOutput 應安全無副作用
	s.FlushOutput()
	if s.OutQueue.Len() != 0 || s.IsClosed() {
		t.Fatal("空佇列 FlushOutput 狀態異常")
	}
	s.Close()
	// 關閉後殘留封包再 FlushOutput 不應寫入已停止的 OutQueue
	s.outBuf = append(s.outBuf, []byte("stale"))
	s.FlushOutput()
	if len(s.outBuf) != 0 {
		t.Fatal("關閉後 FlushOutput 應清空 outBuf")
	}
}

func BenchmarkCipher(b *testing.B) {
	for _, size := range []int{16, 64, 512} {
		b.Run("Encrypt_"+string(rune('0'+size/100))+bytesLabel(size), func(b *testing.B) {
			c := NewCipher(42)
			buf := bytes.Repeat([]byte{0x5a}, size)
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for b.Loop() {
				c.Encrypt(buf)
			}
		})
		b.Run("Decrypt_"+string(rune('0'+size/100))+bytesLabel(size), func(b *testing.B) {
			c := NewCipher(42)
			buf := bytes.Repeat([]byte{0x5a}, size)
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for b.Loop() {
				c.Decrypt(buf)
			}
		})
	}
}

func bytesLabel(n int) string {
	switch n {
	case 16:
		return "_16B"
	case 64:
		return "_64B"
	default:
		return "_512B"
	}
}

// 只有收到封包或斷線的連線要處理；同一條連線排一次就好，處理過就不再出現。
func TestReadyListsOnlyBusySessions(t *testing.T) {
	conn, other := net.Pipe()
	defer conn.Close()
	defer other.Close()
	session := func(id uint64) *Session { return NewSession(conn, id, 4, 4, 0, zap.NewNop()) }
	store := NewSessionStore()
	ready := func(want ...uint64) {
		t.Helper()
		var got []uint64
		for _, s := range store.Ready() {
			got = append(got, s.ID)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("要處理的連線是 %v，應該是 %v", got, want)
		}
	}
	early, quiet, busy, gone := session(1), session(2), session(3), session(4)
	early.Receive([]byte("主迴圈還沒接手就收到的封包"))
	for _, s := range []*Session{early, quiet, busy, gone} {
		store.Add(s)
	}
	ready(1, 2, 3, 4) // 剛加入的都要看一次
	ready()
	busy.Receive([]byte("a"))
	busy.Receive([]byte("b"))
	gone.Close()
	ready(3, 4)
	ready()
	store.Again(busy)
	ready(3)
	busy.Receive([]byte("c")) // 處理過以後收到新的，要再出現
	ready(3)

	full := session(5)
	for range cap(full.InQueue) {
		full.Receive([]byte("x"))
	}
	full.Close()
	if full.Receive([]byte("x")) {
		t.Error("佇列滿了又斷線時，不可以一直等")
	}
}

// 封包在好幾個 goroutine 收進來時，一個都不能漏掉。
func TestReadyNeverLosesPackets(t *testing.T) {
	conn, other := net.Pipe()
	defer conn.Close()
	defer other.Close()
	const sessions, packets = 8, 2000
	store := NewSessionStore()
	for id := range uint64(sessions) {
		s := NewSession(conn, id, 16, 4, 0, zap.NewNop())
		store.Add(s)
		go func() {
			for range packets {
				s.Receive([]byte{1})
			}
		}()
	}
	deadline := time.After(20 * time.Second)
	for got := 0; got < sessions*packets; {
		select {
		case <-deadline:
			t.Fatalf("只處理到 %d 個封包，應該有 %d 個", got, sessions*packets)
		default:
			runtime.Gosched()
		}
		for _, s := range store.Ready() {
			for len(s.InQueue) > 0 {
				<-s.InQueue
				got++
			}
		}
	}
}

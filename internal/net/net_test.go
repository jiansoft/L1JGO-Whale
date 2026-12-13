package net

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"go.uber.org/zap"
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
	if store.Get(sess.ID) != sess || seen != 1 || len(store.Raw()) != 1 {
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

	// 輸出佇列滿視為慢速連線
	slow, peer := net.Pipe()
	defer peer.Close()
	stuck := NewSession(slow, 9, 1, 1, 0, zap.NewNop())
	stuck.Send([]byte("1"))
	stuck.Send([]byte("2"))
	stuck.FlushOutput()
	if !stuck.IsClosed() {
		t.Fatal("佇列滿應斷線")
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

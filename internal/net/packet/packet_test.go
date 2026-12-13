package packet

import (
	"bytes"
	"strings"
	"sync"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestReadBytesOwnsResult(t *testing.T) {
	for _, n := range []int{3, 10} {
		frame := []byte{1, 2, 3, 4}
		got := NewReader(frame).ReadBytes(n)
		clear(frame)
		if !bytes.Equal(got, []byte{2, 3, 4}) {
			t.Fatalf("ReadBytes(%d) retained input: %v", n, got)
		}
	}
}

func TestWriterReaderRoundTrip(t *testing.T) {
	w := NewWriterWithOpcode(9)
	w.WriteC(1)
	w.WriteH(2)
	w.WriteD(-3)
	w.WriteDU(4)
	w.WriteS("abc")
	w.WriteS("天堂")
	w.WriteS("")
	w.WriteBytes([]byte{5, 6})
	if w.Len() != len(w.RawBytes()) {
		t.Fatal("長度不一致")
	}
	data := w.Bytes()
	if len(data)%8 != 0 {
		t.Fatalf("封包應補齊為 8 的倍數，len=%d", len(data))
	}

	r := NewReader(data)
	if r.Opcode() != 9 || r.ReadC() != 1 || r.ReadH() != 2 || r.ReadD() != -3 || r.ReadD() != 4 {
		t.Fatal("數值讀寫不一致")
	}
	if a, b, c := r.ReadS(), r.ReadS(), r.ReadS(); a != "abc" || b != "天堂" || c != "" {
		t.Fatalf("字串 %q %q %q", a, b, c)
	}
	if !bytes.Equal(r.ReadBytes(2), []byte{5, 6}) {
		t.Fatal("位元組不一致")
	}
	if rest := r.ReadBytes(100); r.Remaining() != 0 || len(rest) >= 8 {
		t.Fatalf("超量讀取應回傳剩餘資料 len=%d", len(rest))
	}
	// 讀到底之後一律回傳零值
	if r.ReadC() != 0 || r.ReadH() != 0 || r.ReadD() != 0 || r.ReadS() != "" {
		t.Fatal("超出範圍應回傳零值")
	}
	if NewReader(nil).Opcode() != 0 {
		t.Fatal("空封包 opcode 應為 0")
	}
	// 沒有結尾 0 的字串讀到底
	if got := NewReader([]byte{1, 'h', 'i'}).ReadS(); got != "hi" {
		t.Fatalf("got=%q", got)
	}
	empty := NewWriter()
	empty.WriteC(1)
	if empty.Len() != 1 {
		t.Fatal("新 Writer 應為空")
	}
}

func TestPooledWriter(t *testing.T) {
	first := AcquireWriter(7)
	first.WriteD(1)
	out := first.BytesAndRelease()
	second := AcquireWriter(8)
	second.WriteD(2)
	second.BytesAndRelease()
	if out[0] != 7 || out[1] != 1 {
		t.Fatalf("回收 Writer 不可改到已取出的資料 %v", out)
	}
}

func TestEncoding(t *testing.T) {
	t.Cleanup(func() { InitEncoding("MS950") })
	big5 := EncodeString("中文")
	InitEncoding("gbk")
	gbk := EncodeString("中文")
	if bytes.Equal(big5, gbk) {
		t.Fatal("不同字集編碼結果應不同")
	}
	// 無法編碼的字元原樣送出
	InitEncoding("MS950")
	if got := EncodeString("😀"); string(got) != "😀" {
		t.Fatalf("got=%x", got)
	}
	w := NewWriter()
	w.WriteS("😀")
	if w.Len() != len("😀")+1 {
		t.Fatalf("len=%d", w.Len())
	}
}

func TestRegistryDispatch(t *testing.T) {
	reg := NewRegistry(zap.NewNop())
	called := 0
	reg.Register(1, []SessionState{StateInWorld}, func(_ any, r *Reader) { called += int(r.ReadC()) })
	reg.Register(2, []SessionState{StateInWorld}, func(any, *Reader) { panic("boom") })

	long := append([]byte{1, 5}, make([]byte, 40)...)
	if err := reg.Dispatch(nil, StateInWorld, long); err != nil || called != 5 {
		t.Fatalf("err=%v called=%d", err, called)
	}
	if err := reg.Dispatch(nil, StateInWorld, []byte{99}); err != nil {
		t.Fatalf("未知操作碼應忽略 err=%v", err)
	}
	for name, err := range map[string]error{
		"空封包":   reg.Dispatch(nil, StateInWorld, nil),
		"狀態不符":  reg.Dispatch(nil, StateHandshake, []byte{1}),
		"panic": reg.Dispatch(nil, StateInWorld, []byte{2}),
	} {
		if err == nil {
			t.Errorf("%s 應回傳錯誤", name)
		}
	}
	for state := StateHandshake; state <= StateDisconnecting+1; state++ {
		if state.String() == "" {
			t.Errorf("狀態 %d 沒有名稱", state)
		}
	}
}

func TestWriterPaddingAllAlignments(t *testing.T) {
	for n := 1; n <= 17; n++ {
		w := NewWriter()
		w.WriteBytes(bytes.Repeat([]byte{0xab}, n))
		out := w.Bytes()
		if len(out)%8 != 0 || len(out) < n {
			t.Fatalf("n=%d 補齊錯誤 len=%d", n, len(out))
		}
		for i := n; i < len(out); i++ {
			if out[i] != 0 {
				t.Fatalf("n=%d padding byte[%d]=%d want 0", n, i, out[i])
			}
		}
	}
	// 超大 Writer 不放回池、空字串 EncodeString、ReadBytes(<=0)、長中文字串解碼與 Debug 日誌路徑
	big := AcquireWriter(1)
	big.WriteBytes(make([]byte, 2048))
	if out := big.BytesAndRelease(); len(out)%8 != 0 {
		t.Fatal("超大封包補齊失敗")
	}
	if EncodeString("") != nil || EncodeString("ascii")[0] != 'a' {
		t.Fatal("EncodeString 空字串或 ASCII 錯誤")
	}
	if NewReader([]byte{1, 2, 3}).ReadBytes(0) != nil || NewReader([]byte{1}).ReadBytes(5) != nil {
		t.Fatal("ReadBytes 邊界錯誤")
	}
	longCJK := strings.Repeat("銀騎士村莊古代商人", 12)
	lw := NewWriterWithOpcode(1)
	lw.WriteS(longCJK)
	if got := NewReader(lw.Bytes()).ReadS(); got != longCJK {
		t.Fatalf("長中文字串往返不一致 len=%d", len(got))
	}
	dbgLog := zap.New(zapcore.NewCore(zapcore.NewConsoleEncoder(zap.NewDevelopmentEncoderConfig()), zapcore.AddSync(&bytes.Buffer{}), zap.DebugLevel))
	dbgReg := NewRegistry(dbgLog)
	dbgReg.Register(1, []SessionState{StateInWorld}, func(any, *Reader) {})
	_ = dbgReg.Dispatch(nil, StateInWorld, []byte{1, 2, 3})
	_ = dbgReg.Dispatch(nil, StateInWorld, []byte{99, 2})
}

func TestEncodingConcurrentSafety(t *testing.T) {
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for range 100 {
				w := AcquireWriter(byte(id))
				w.WriteS("ascii_token_$117")
				w.WriteS("安塔瑞斯的力量與傳送控制戒指")
				raw := w.BytesAndRelease()
				r := NewReader(raw)
				if r.ReadS() != "ascii_token_$117" || r.ReadS() != "安塔瑞斯的力量與傳送控制戒指" {
					t.Error("併發編解碼結果錯誤")
					return
				}
				_ = EncodeString("巴拉卡斯之心")
			}
		}(g)
	}
	wg.Wait()
}

func BenchmarkRegistryDispatch(b *testing.B) {
	reg := NewRegistry(zap.NewNop())
	var sink uint16
	reg.Register(29, []SessionState{StateInWorld}, func(_ any, r *Reader) {
		sink = r.ReadH() + r.ReadH() + uint16(r.ReadC())
	})
	pkt := []byte{29, 0x10, 0x80, 0x20, 0x80, 0x04, 0x00, 0x00}
	b.ReportAllocs()
	for b.Loop() {
		if err := reg.Dispatch(nil, StateInWorld, pkt); err != nil {
			b.Fatal(err)
		}
	}
	_ = sink
}

func BenchmarkWriterASCII(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		w := AcquireWriter(S_OPCODE_CHANGE_ITEM_DESC)
		w.WriteD(10001)
		w.WriteS("+9 $117")
		_ = w.BytesAndRelease()
	}
}

func BenchmarkWriterCJK(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		w := AcquireWriter(S_OPCODE_CHANGE_ITEM_DESC)
		w.WriteD(10001)
		w.WriteS("+9 安塔瑞斯的力量 ($117)")
		_ = w.BytesAndRelease()
	}
}

func BenchmarkReaderStrings(b *testing.B) {
	w := NewWriterWithOpcode(40)
	w.WriteC(0)
	w.WriteS("hello_world_ascii")
	w.WriteS("銀騎士村莊的古代商人")
	data := bytes.Clone(w.Bytes())

	b.ReportAllocs()
	for b.Loop() {
		r := NewReader(data)
		_ = r.ReadC()
		_ = r.ReadS()
		_ = r.ReadS()
	}
}

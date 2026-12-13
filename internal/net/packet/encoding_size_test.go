package packet

import (
	"bytes"
	"testing"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// 編碼緩衝區只按 UTF-8 長度預留，任何字元都不可因空間不足而退回原始位元組。
func TestEncodedSizeMatchesReferenceEncoder(t *testing.T) {
	t.Cleanup(func() { InitEncoding("MS950") })
	for name, enc := range map[string]encoding.Encoding{"MS950": traditionalchinese.Big5, "GBK": simplifiedchinese.GBK} {
		InitEncoding(name)
		ref := enc.NewEncoder()
		for r := rune(0x80); r < 0x30000; r++ {
			for _, s := range []string{string(r), "a" + string(r) + string(r)} {
				want, err := ref.Bytes([]byte(s))
				if err != nil {
					want = []byte(s) // 字集沒有的字元：原樣寫出
				}
				if got := EncodeString(s); !bytes.Equal(got, want) {
					t.Fatalf("%s EncodeString(%U) = %x，應為 %x", name, r, got, want)
				}
				if got := appendEncodedString([]byte{1}, s); !bytes.Equal(got[1:len(got)-1], want) || got[len(got)-1] != 0 {
					t.Fatalf("%s appendEncodedString(%U) = %x，應為 %x", name, r, got[1:], want)
				}
			}
		}
	}
}

// 常見的短中文封包要留在初始的 64 bytes 內，重新配置會比原版還慢。
func TestShortCJKPacketDoesNotGrowBuffer(t *testing.T) {
	w := NewWriterWithOpcode(1)
	w.WriteD(10001)
	w.WriteS("+9 安塔瑞斯的力量 ($117)")
	if got := cap(w.Bytes()); got != 64 {
		t.Fatalf("緩衝區容量 = %d，應維持 64", got)
	}
}

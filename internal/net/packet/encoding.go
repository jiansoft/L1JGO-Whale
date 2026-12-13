package packet

import (
	"slices"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// charsetCodec 管理客戶端文字編解碼器的物件池。
// golang.org/x/text 的 Encoder / Decoder 內部帶有狀態（stateful Transformer），不可跨 goroutine 共用；
// 透過 sync.Pool 搭配 atomic.Pointer 可同時確保多執行緒安全與零重複建立開銷。
type charsetCodec struct {
	encPool sync.Pool
	decPool sync.Pool
}

// pooledDecoder 將 Decoder 與 192B 暫存緩衝區綁在同一池化物件中，
// 避免呼叫介面方法 Transform 時因逃逸分析（escape analysis）在 heap 配置暫存切片。
type pooledDecoder struct {
	dec *encoding.Decoder
	buf [192]byte
}

var activeCodec atomic.Pointer[charsetCodec]

func init() {
	// 預設使用繁體中文客戶端編碼（MS950 / Big5）
	InitEncoding("MS950")
}

func newCharsetCodec(enc encoding.Encoding) *charsetCodec {
	return &charsetCodec{
		encPool: sync.Pool{New: func() any { return enc.NewEncoder() }},
		decPool: sync.Pool{New: func() any { return &pooledDecoder{dec: enc.NewDecoder()} }},
	}
}

// InitEncoding 根據設定切換客戶端文字編碼。
// 支援 "MS950"（繁體中文 Big5）與 "GBK"（簡體中文）。
func InitEncoding(charset string) {
	switch charset {
	case "GBK", "gbk":
		activeCodec.Store(newCharsetCodec(simplifiedchinese.GBK))
	default: // "MS950" 或其他預設為 Big5
		activeCodec.Store(newCharsetCodec(traditionalchinese.Big5))
	}
}

// isASCIIString 判斷字串是否全為 7-bit ASCII（< 0x80）。
func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// isASCIIBytes 判斷位元組切片是否全為 7-bit ASCII（< 0x80）。
func isASCIIBytes(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return false
		}
	}
	return true
}

// EncodeString 將 UTF-8 字串轉為客戶端編碼的位元組切片（不含結尾 null）。
// 若遇到無法映射至目標字集的字元（如 Emoji），則退回原 UTF-8 位元組以保持向後相容。
func EncodeString(s string) []byte {
	if len(s) == 0 {
		return nil
	}
	if isASCIIString(s) {
		return []byte(s)
	}
	codec := activeCodec.Load()
	enc := codec.encPool.Get().(*encoding.Encoder)
	enc.Reset()
	// Big5 / GBK 編碼後不會比原本的 UTF-8 長
	out := make([]byte, len(s))
	src := unsafe.Slice(unsafe.StringData(s), len(s))
	nDst, _, err := enc.Transform(out, src, true)
	codec.encPool.Put(enc)
	if err != nil {
		return []byte(s)
	}
	return out[:nDst]
}

// appendEncodedString 將 UTF-8 字串轉為客戶端編碼後直接寫入 dst 尾端，並補上結尾 0x00。
//   - 純 ASCII 快速路徑：直接 append 字串與 0，完全不經過 x/text 轉換器（0 配置）。
//   - 中文路徑：直接 Transform 進 dst 預留的容量中，省去 []byte(s) 與中繼緩衝區配置（0 額外配置）。
func appendEncodedString(dst []byte, s string) []byte {
	if len(s) == 0 {
		return append(dst, 0)
	}
	if isASCIIString(s) {
		dst = append(dst, s...)
		return append(dst, 0)
	}
	origLen := len(dst)
	// Big5 / GBK 編碼後不會比原本的 UTF-8 長，只需多留結尾的 0。
	// 多留空間會讓常見的短中文封包超出初始容量而重新配置。
	maxNeed := len(s) + 1
	dst = slices.Grow(dst, maxNeed)

	codec := activeCodec.Load()
	enc := codec.encPool.Get().(*encoding.Encoder)
	enc.Reset()
	// src 僅供 Transform 唯讀輸入，不修改底層字串記憶體
	src := unsafe.Slice(unsafe.StringData(s), len(s))
	nDst, _, err := enc.Transform(dst[origLen:origLen+maxNeed-1], src, true)
	codec.encPool.Put(enc)
	if err != nil {
		// 遇到目標字集不支援的字元時，退回寫入原始位元組
		dst = append(dst[:origLen], s...)
		return append(dst, 0)
	}
	dst = dst[:origLen+nDst]
	return append(dst, 0)
}

// decodeClientString 將客戶端編碼（Big5 / GBK）位元組轉為 UTF-8 字串。
// 純 ASCII 直接轉為 string；一般長度中文字串透過池內 192B 緩衝區解碼，僅配置最終回傳的 string 本體。
func decodeClientString(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	if isASCIIBytes(raw) {
		return string(raw)
	}
	codec := activeCodec.Load()
	p := codec.decPool.Get().(*pooledDecoder)
	p.dec.Reset()

	// Big5/GBK 雙位元組轉 UTF-8 最多膨脹為 1.5~2 倍，預留 3 倍容量足以涵蓋約 64 個中文字
	if maxOut := len(raw) * 3; maxOut <= len(p.buf) {
		nDst, _, err := p.dec.Transform(p.buf[:maxOut], raw, true)
		if err != nil {
			codec.decPool.Put(p)
			return string(raw)
		}
		out := string(p.buf[:nDst])
		codec.decPool.Put(p)
		return out
	}

	// 超長對話或公告文字走動態緩衝區路徑
	decoded, err := p.dec.Bytes(raw)
	codec.decPool.Put(p)
	if err != nil {
		return string(raw)
	}
	return string(decoded)
}

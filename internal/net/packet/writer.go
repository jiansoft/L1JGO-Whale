package packet

import (
	"encoding/binary"
	"sync"
)

// maxPooledWriterCap 限制歸還 writerPool 的最大緩衝區容量（1KB），
// 避免偶發的大型封包（如商店清單、倉庫清單）長期駐留於物件池佔用記憶體。
const maxPooledWriterCap = 1024

// Writer 用於組裝伺服器送往客戶端的 L1J 封包（所有多位元組數值均為 little-endian）。
// 呼叫 Bytes() 時會自動以 0x00 補齊至 8 bytes 倍數（對齊 Java 版 ServerBasePacket.getBytes() 規格）。
type Writer struct {
	buf []byte
}

// NewWriter 建立空的封包寫入器（預設預留 64 bytes 容量）。
func NewWriter() *Writer {
	return &Writer{buf: make([]byte, 0, 64)}
}

// NewWriterWithOpcode 建立封包寫入器並先寫入第 0 位元組的 opcode。
func NewWriterWithOpcode(opcode byte) *Writer {
	buf := make([]byte, 1, 64)
	buf[0] = opcode
	return &Writer{buf: buf}
}

// WriteC 寫入 1 個位元組（C = byte）。
func (w *Writer) WriteC(v byte) {
	w.buf = append(w.buf, v)
}

// WriteH 以 little-endian 寫入 2 bytes 無號整數（H = uint16）。
func (w *Writer) WriteH(v uint16) {
	w.buf = binary.LittleEndian.AppendUint16(w.buf, v)
}

// WriteD 以 little-endian 寫入 4 bytes 有號整數（D = int32）。
func (w *Writer) WriteD(v int32) {
	w.buf = binary.LittleEndian.AppendUint32(w.buf, uint32(v))
}

// WriteDU 以 little-endian 寫入 4 bytes 無號整數（DU = uint32）。
func (w *Writer) WriteDU(v uint32) {
	w.buf = binary.LittleEndian.AppendUint32(w.buf, v)
}

// WriteS 將 UTF-8 字串轉為客戶端編碼（MS950/Big5 或 GBK）後寫入，並補上結尾 0x00。
func (w *Writer) WriteS(s string) {
	w.buf = appendEncodedString(w.buf, s)
}

// WriteBytes 直接寫入原始位元組切片。
func (w *Writer) WriteBytes(b []byte) {
	w.buf = append(w.buf, b...)
}

// Bytes 將封包內容以 0x00 補齊至 8 bytes 倍數後回傳。
// 對齊 Java 版 ServerBasePacket.getBytes()：「不足 8 組補滿 8 組 BYTE」。
func (w *Writer) Bytes() []byte {
	if rem := len(w.buf) & 7; rem != 0 {
		var pad [8]byte
		w.buf = append(w.buf, pad[:8-rem]...)
	}
	return w.buf
}

// RawBytes 回傳未補齊 8-byte 邊界的原始緩衝區切片（例如特殊握手或測試用途）。
func (w *Writer) RawBytes() []byte {
	return w.buf
}

// Len 回傳目前尚未補齊前的實際已寫入長度。
func (w *Writer) Len() int {
	return len(w.buf)
}

// --- Writer 物件池 ---

var writerPool = sync.Pool{
	New: func() any { return &Writer{buf: make([]byte, 0, 64)} },
}

// AcquireWriter 從物件池借出 Writer 並寫入 opcode。
// 使用完畢後應呼叫 BytesAndRelease() 取得獨立封包副本並將 Writer 歸還物件池。
func AcquireWriter(opcode byte) *Writer {
	w := writerPool.Get().(*Writer)
	w.buf = append(w.buf[:0], opcode)
	return w
}

// BytesAndRelease 回傳補齊至 8-byte 邊界的獨立封包切片副本，並將容量適中的 Writer 歸還物件池。
// 回傳的 []byte 由呼叫方獨立持有，不會受後續池化 Writer 重用影響。
func (w *Writer) BytesAndRelease() []byte {
	padded := w.Bytes()
	out := make([]byte, len(padded))
	copy(out, padded)
	if cap(w.buf) <= maxPooledWriterCap {
		w.buf = w.buf[:0]
		writerPool.Put(w)
	}
	return out
}

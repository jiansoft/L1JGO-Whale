package packet

import (
	"encoding/binary"
	"sync"
)

// Reader 用於從已解密的客戶端封包 payload 依序讀取各型別欄位。
// 第 0 個位元組固定為 opcode，欄位資料由索引 1 開始。
type Reader struct {
	data []byte
	off  int
}

// readerPool 供 Registry.Dispatch 重用 Reader 實例，消除每次封包分派的 heap 配置。
var readerPool = sync.Pool{
	New: func() any { return &Reader{} },
}

// NewReader 建立一個指向 data 的封包讀取器（自動跳過第 0 位元組的 opcode）。
func NewReader(data []byte) *Reader {
	return &Reader{data: data, off: 1}
}

// acquireReader 從物件池取出 Reader 並綁定封包資料（僅供 Registry.Dispatch 內部使用）。
func acquireReader(data []byte) *Reader {
	r := readerPool.Get().(*Reader)
	r.data = data
	r.off = 1
	return r
}

// releaseReader 清空封包切片參照後將 Reader 歸還物件池，避免池內物件持續引用封包記憶體。
func releaseReader(r *Reader) {
	r.data = nil
	r.off = 0
	readerPool.Put(r)
}

// Opcode 回傳封包的第 0 位元組操作碼（空封包時回傳 0）。
func (r *Reader) Opcode() byte {
	if len(r.data) == 0 {
		return 0
	}
	return r.data[0]
}

// ReadC 讀取 1 個無號位元組（C = unsigned byte）；若剩餘長度不足則回傳 0。
func (r *Reader) ReadC() byte {
	if r.off >= len(r.data) {
		return 0
	}
	v := r.data[r.off]
	r.off++
	return v
}

// ReadH 以 little-endian 讀取 2 bytes 無號整數（H = uint16）；若剩餘長度不足則回傳 0。
func (r *Reader) ReadH() uint16 {
	if r.off+2 > len(r.data) {
		return 0
	}
	v := binary.LittleEndian.Uint16(r.data[r.off:])
	r.off += 2
	return v
}

// ReadD 以 little-endian 讀取 4 bytes 有號整數（D = int32）；若剩餘長度不足則回傳 0。
func (r *Reader) ReadD() int32 {
	if r.off+4 > len(r.data) {
		return 0
	}
	v := int32(binary.LittleEndian.Uint32(r.data[r.off:]))
	r.off += 4
	return v
}

// ReadS 讀取以 0x00 結尾的客戶端字串（MS950/Big5 或 GBK）並轉為 UTF-8 回傳。
// 若直到封包尾端皆無 0x00，則將剩餘位元組視為同一字串解碼。
func (r *Reader) ReadS() string {
	start := r.off
	for r.off < len(r.data) {
		if r.data[r.off] == 0 {
			raw := r.data[start:r.off]
			r.off++ // 跳過結尾 0x00
			return decodeClientString(raw)
		}
		r.off++
	}
	return decodeClientString(r.data[start:r.off])
}

// ReadBytes 讀取並複製最多 n 個位元組。
// 回傳獨立配置的切片副本，因此在 handler 返回、底層輸入緩衝區回收後仍可安全持有。
func (r *Reader) ReadBytes(n int) []byte {
	if n <= 0 {
		return nil
	}
	n = min(n, r.Remaining())
	if n <= 0 {
		return nil
	}
	b := make([]byte, n)
	copy(b, r.data[r.off:r.off+n])
	r.off += n
	return b
}

// Remaining 回傳尚未讀取的剩餘位元組數。
func (r *Reader) Remaining() int {
	if r.off >= len(r.data) {
		return 0
	}
	return len(r.data) - r.off
}

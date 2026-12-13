package net

import (
	"encoding/binary"
	"fmt"
	"io"
	"sync"
)

const (
	// inputBufferSize 為接收封包物件池的固定大小。
	// 天堂客戶端上傳封包（移動、攻擊、對話、點擊）絕大多數在 64 bytes 以內；
	// 只池化短封包可避免偶發大封包長期佔用池內記憶體。
	inputBufferSize = 64

	// maxPayloadBytes 為單一 L1J 訊框可承載的最大 payload 長度（uint16 最大值 65535 扣除 2-byte 長度標頭）。
	maxPayloadBytes = 65533
)

var inputBuffers = sync.Pool{
	New: func() any { return new([inputBufferSize]byte) },
}

// releaseInput 將由物件池借出的短封包緩衝區歸還；後續讀取會由 io.ReadFull 完整覆寫對應長度。
func releaseInput(data []byte) {
	if cap(data) == inputBufferSize {
		buf := (*[inputBufferSize]byte)(data[:inputBufferSize])
		inputBuffers.Put(buf)
	}
}

// ReadFrame 從 r 讀取一個完整的 L1J 封包訊框。
// 傳輸格式：[2 bytes little-endian 總長度（含標頭）][payload]。
// 回傳不含 2-byte 長度標頭的 payload 切片。
func ReadFrame(r io.Reader) ([]byte, error) {
	var header [2]byte
	return readFrame(r, &header, false)
}

// readFrame 支援由呼叫端重用 2-byte 標頭陣列，並可選擇是否從 inputBuffers 物件池配置短封包。
func readFrame(r io.Reader, header *[2]byte, pooled bool) ([]byte, error) {
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, fmt.Errorf("read frame header: %w", err)
	}

	totalLen := int(binary.LittleEndian.Uint16(header[:]))
	payloadLen := totalLen - 2
	if payloadLen <= 0 || payloadLen > maxPayloadBytes {
		return nil, fmt.Errorf("invalid frame length: %d", totalLen)
	}

	var payload []byte
	if pooled && payloadLen <= inputBufferSize {
		payload = inputBuffers.Get().(*[inputBufferSize]byte)[:payloadLen]
	} else {
		payload = make([]byte, payloadLen)
	}
	if _, err := io.ReadFull(r, payload); err != nil {
		if pooled {
			releaseInput(payload)
		}
		return nil, fmt.Errorf("read frame payload (%d bytes): %w", payloadLen, err)
	}
	return payload, nil
}

// WriteFrame 將單一 L1J 封包訊框寫入 w。
// 傳輸格式：[2 bytes little-endian 總長度（len(data)+2）][data]。
// 標頭與內容合併於單次 Write 呼叫送出，避免拆成兩次小寫入觸發額外系統呼叫或 TCP 延遲；
// 128 bytes 以內的常見短訊框使用堆疊緩衝區避免 heap 配置。
func WriteFrame(w io.Writer, data []byte) error {
	if len(data) > maxPayloadBytes {
		return fmt.Errorf("frame payload too large: %d", len(data))
	}
	totalLen := len(data) + 2
	var stack [128]byte
	var frame []byte
	if totalLen <= len(stack) {
		frame = stack[:totalLen]
	} else {
		frame = make([]byte, totalLen)
	}
	binary.LittleEndian.PutUint16(frame[0:2], uint16(totalLen))
	copy(frame[2:], data)

	if _, err := w.Write(frame); err != nil {
		return fmt.Errorf("write frame: %w", err)
	}
	return nil
}

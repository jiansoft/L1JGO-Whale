package net

import (
	"encoding/binary"
	"math/bits"
)

// Cipher 是 L1J 3.80C 滾動 XOR 加解密器的完整移植（對應 Java 版 Cipher.java）。
// 每條連線各自維護獨立的 8 位元組加密金鑰（eb）與解密金鑰（db），
// 每處理完一個封包即以該封包的前 4 bytes 明文滾動更新金鑰。
type Cipher struct {
	eb [8]byte // 加密金鑰（encode bytes）
	db [8]byte // 解密金鑰（decode bytes）
}

const (
	cipherMask1 = 0x9c30d539
	cipherMask2 = 0x930fd7e2
	cipherMask3 = 0x7c72e993
	cipherMask4 = 0x287effc3
)

// NewCipher 以握手封包產生的隨機 seed 初始化加解密金鑰，演算法與 Java 版 Cipher 完全一致。
func NewCipher(seed int32) *Cipher {
	c := &Cipher{}
	k0 := bits.RotateLeft32(uint32(seed)^cipherMask1, 0x13) // 左旋 19 bits
	k1 := cipherMask2 ^ k0 ^ cipherMask3
	binary.LittleEndian.PutUint32(c.eb[0:4], k0)
	binary.LittleEndian.PutUint32(c.eb[4:8], k1)
	c.db = c.eb
	return c
}

// Encrypt 原地加密 data 並回傳（長度小於 4 bytes 時依協定規則不加密）。
// 透過區域陣列 eb 與暫存變數 prev 消除指標別名（aliasing）重載與記憶體讀寫停頓。
func (c *Cipher) Encrypt(data []byte) []byte {
	if len(data) < 4 {
		return data
	}
	// 先取前 4 bytes 明文供後續滾動金鑰使用
	ref := binary.LittleEndian.Uint32(data[:4])
	eb := c.eb

	// 正向滾動 XOR 鏈
	p0 := data[0] ^ eb[0]
	data[0] = p0
	prev := p0
	for i := 1; i < len(data); i++ {
		prev ^= data[i] ^ eb[i&7]
		data[i] = prev
	}

	// 前 4 bytes 反向混淆
	d3 := data[3] ^ eb[2]
	d2 := data[2] ^ eb[3] ^ d3
	d1 := data[1] ^ eb[4] ^ d2
	d0 := p0 ^ eb[5] ^ d1
	data[3], data[2], data[1], data[0] = d3, d2, d1, d0

	updateKey(&c.eb, ref)
	return data
}

// EncryptTo 將 src 單趟加密寫入 dst（呼叫端須確保 len(dst) >= len(src)），且完全不修改 src。
// 用於 Session.appendFrame：廣播封包會被多條連線共用，單趟寫入可省去「先 copy 再原地加密」的額外記憶體讀寫。
func (c *Cipher) EncryptTo(dst, src []byte) {
	n := len(src)
	if n < 4 {
		copy(dst, src)
		return
	}
	_ = dst[n-1] // 協助編譯器消除迴圈內的邊界檢查（BCE）
	ref := binary.LittleEndian.Uint32(src[:4])
	eb := c.eb

	// 正向滾動 XOR 鏈（直接由 src 讀入、寫往 dst）
	p0 := src[0] ^ eb[0]
	dst[0] = p0
	prev := p0
	for i := 1; i < n; i++ {
		prev ^= src[i] ^ eb[i&7]
		dst[i] = prev
	}

	// 前 4 bytes 反向混淆
	d3 := dst[3] ^ eb[2]
	d2 := dst[2] ^ eb[3] ^ d3
	d1 := dst[1] ^ eb[4] ^ d2
	d0 := p0 ^ eb[5] ^ d1
	dst[3], dst[2], dst[1], dst[0] = d3, d2, d1, d0

	updateKey(&c.eb, ref)
}

// Decrypt 原地解密 data 並回傳（長度小於 4 bytes 時依協定規則不處理）。
// 由於反向解鏈對每個 8-byte 對齊區段彼此無資料相依，長度 >= 8 時直接以 uint64 每次解密 8 bytes。
func (c *Cipher) Decrypt(data []byte) []byte {
	n := len(data)
	if n < 4 {
		return data
	}

	// 還原前 4 bytes 混淆
	data[0] ^= c.db[5] ^ data[1]
	data[1] ^= c.db[4] ^ data[2]
	data[2] ^= c.db[3] ^ data[3]
	data[3] ^= c.db[2]

	if n >= 8 {
		// 先逐位元組處理尾端不足 8 bytes 的殘餘部分（不影響前方區段）
		aligned := n &^ 7
		for i := n - 1; i >= aligned; i-- {
			data[i] ^= data[i-1] ^ c.db[i&7]
		}
		// 由高往低以 64-bit 一次解密 8 bytes：data[i:i+8] ^= data[i-1:i+7] ^ db[0:8]
		key := binary.LittleEndian.Uint64(c.db[:])
		for i := aligned - 8; i >= 8; i -= 8 {
			cur := binary.LittleEndian.Uint64(data[i:])
			prev := binary.LittleEndian.Uint64(data[i-1:])
			binary.LittleEndian.PutUint64(data[i:], cur^prev^key)
		}
		// 頭部 8 bytes：byte 0 與 0 XOR、byte 1..7 與前一 byte XOR，等價於 cur ^ (cur<<8) ^ key
		head := binary.LittleEndian.Uint64(data[0:8])
		binary.LittleEndian.PutUint64(data[0:8], head^(head<<8)^key)
	} else {
		for i := n - 1; i >= 1; i-- {
			data[i] ^= data[i-1] ^ c.db[i&7]
		}
		data[0] ^= c.db[0]
	}

	// 解密完成後的 data[:4] 即為明文前 4 bytes，用於滾動解密金鑰
	updateKey(&c.db, binary.LittleEndian.Uint32(data[:4]))
	return data
}

// updateKey 以封包前 4 bytes 明文（little-endian uint32）滾動更新 8-byte 金鑰：
// 前 4 bytes 與明文做 XOR，後 4 bytes 以 uint32 加上 cipherMask4。
func updateKey(keyBytes *[8]byte, ref uint32) {
	binary.LittleEndian.PutUint32(keyBytes[0:4], binary.LittleEndian.Uint32(keyBytes[0:4])^ref)
	binary.LittleEndian.PutUint32(keyBytes[4:8], binary.LittleEndian.Uint32(keyBytes[4:8])+cipherMask4)
}

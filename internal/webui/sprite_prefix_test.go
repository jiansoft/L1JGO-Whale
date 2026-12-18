package webui

import "testing"

// 合法 .spr 的每個前綴都不可 panic；多數前綴要回格式錯誤，逐一走過各個長度檢查。
func TestDecodeSprEveryPrefix(t *testing.T) {
	good := buildSpr([]byte{0, 2, 0, 4, 0, 1}, []byte{1, 0, 0, 0, 1, 1})
	bad := 0
	for n := range len(good) {
		if _, err := decodeSpr(good[:n]); err != nil {
			bad++
		}
	}
	if bad < len(good)/2 {
		t.Fatalf("前綴 %d 個只有 %d 個被拒絕", len(good), bad)
	}
	if _, err := decodeSpr(good); err != nil {
		t.Fatal(err)
	}

	// 逐位元組破壞：每個位置改成 0xFF 都不可 panic
	for i := range good {
		mut := append([]byte{}, good...)
		mut[i] = 0xff
		_, _ = decodeSpr(mut)
		_, _ = renderSpr(mut)
		mut[i] = 0
		_, _ = decodeSpr(mut)
		_, _ = renderSpr(mut)
	}
	// 無調色盤版本：第一個 byte 直接是影格數，像素存 RGB555
	if _, err := decodeSpr([]byte{1, 0, 0}); err == nil {
		t.Fatal("無調色盤的截斷資料要回錯誤")
	}
	for n := range 8 {
		_, _ = decodeSprBlock(make([]byte, n), nil)
	}
	_, _ = decodeSprBlock([]byte{0, 0, 0, 2, 1, 0, 3, 1, 2}, nil) // 無調色盤、像素資料不足
	_, _ = decodeSprBlock([]byte{0, 0, 0, 1, 2, 0, 1, 7}, nil)
}

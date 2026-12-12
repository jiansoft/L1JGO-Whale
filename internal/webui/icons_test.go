package webui

import "testing"

func TestDecodeTBT(t *testing.T) {
	// x=1 y=2 寬3 高2；第一列略過 1 像素後畫 1 個紅點，第二列全透明
	img, err := decodeTBT([]byte{1, 2, 3, 2, 1, 2, 1, 0x00, 0x7c, 0})
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _, a := img.At(2, 2).RGBA(); r != 0xffff || a != 0xffff {
		t.Fatalf("pixel r=%x a=%x", r, a)
	}
	if _, _, _, a := img.At(1, 2).RGBA(); a != 0 {
		t.Fatal("略過的像素應透明")
	}
	if _, err := decodeTBT([]byte{0, 0, 2, 1, 1, 0, 9}); err == nil {
		t.Fatal("截斷資料應回傳錯誤")
	}
}

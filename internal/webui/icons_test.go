package webui

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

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

func TestExportThenServeFromDir(t *testing.T) {
	client := t.TempDir()
	tbt := []byte{0, 0, 1, 1, 1, 0, 1, 0x00, 0x7c}
	idx := binary.LittleEndian.AppendUint32(nil, 1)
	idx = binary.LittleEndian.AppendUint32(idx, 0)
	name := [20]byte{}
	copy(name[:], "7.tbt")
	idx = append(idx, name[:]...)
	idx = binary.LittleEndian.AppendUint32(idx, uint32(len(tbt)))
	for file, data := range map[string][]byte{"Sprite.idx": idx, "Sprite.pak": tbt} {
		if err := os.WriteFile(filepath.Join(client, file), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	src, err := openIconStore(client)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "icons")
	if written, failed, err := exportIcons(src, out); err != nil || written != 1 || failed != 0 {
		t.Fatalf("written=%d failed=%d err=%v", written, failed, err)
	}
	d, err := openDirIcons(out)
	if err != nil || d == nil || !d.has(7) || d.has(8) {
		t.Fatalf("d=%+v err=%v", d, err)
	}
	if data, err := d.png(7); err != nil || len(data) == 0 {
		t.Fatalf("png err=%v", err)
	}
}

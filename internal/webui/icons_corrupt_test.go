package webui

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// idxFor 組一個索引：每筆 {檔名, offset, size}。
func idxFor(entries ...struct {
	name         string
	offset, size uint32
}) []byte {
	idx := binary.LittleEndian.AppendUint32(nil, uint32(len(entries)))
	for _, e := range entries {
		idx = binary.LittleEndian.AppendUint32(idx, e.offset)
		name := [20]byte{}
		copy(name[:], e.name)
		idx = append(idx, name[:]...)
		idx = binary.LittleEndian.AppendUint32(idx, e.size)
	}
	return idx
}

// 客戶端圖示損毀、被截斷或大小異常時，回錯誤而不是 panic 或回傳空圖。
func TestIconStoreCorruptEntries(t *testing.T) {
	type ent = struct {
		name         string
		offset, size uint32
	}
	dir := t.TempDir()
	pak := []byte{0, 0, 1, 1, 1, 0, 1, 0x00, 0x7c, 9, 9}
	idx := idxFor(
		ent{"1.tbt", 0, 9},                // 正常
		ent{"2.tbt", 0, maxIconBytes + 1}, // 大小異常
		ent{"3.tbt", 100, 9},              // 超出檔案
		ent{"4.tbt", 9, 2},                // 內容太短，無法解碼
		ent{"abc.tbt", 0, 9},              // 檔名不是數字
		ent{"01.tbt", 0, 9},               // 數字不是標準寫法
		ent{"readme.txt", 0, 9},           // 不是 tbt
		ent{spellIconFile, 0, 9},          // 法術圖示對照表
		ent{"1.tbt", 9, 2},                // 重複編號不覆蓋
	)
	write := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("Sprite.idx", idx)
	write("Sprite.pak", pak)
	write("Sprite01.idx", []byte{1, 2}) // 格式不符的索引直接略過
	s, err := openIconStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := s.png(1); err != nil || len(b) == 0 {
		t.Fatalf("正常圖示 err=%v", err)
	}
	if b, err := s.png(1); err != nil || len(b) == 0 { // 第二次走快取
		t.Fatal("快取讀取失敗")
	}
	for _, id := range []int32{2, 3, 4, 99} {
		if _, err := s.png(id); err == nil {
			t.Errorf("圖示 %d 要回錯誤", id)
		}
	}
	if s.has(0) || (*iconStore)(nil).has(1) {
		t.Fatal("不存在的圖示不可回有")
	}
	if tbl, err := s.spellTable(); err != nil || tbl == nil {
		t.Fatalf("法術對照表 err=%v", err)
	}
	_ = s.spells()

	// 匯出：壞圖示算失敗，其餘寫出；對照表也寫出
	out := filepath.Join(t.TempDir(), "icons")
	written, failed, err := exportIcons(s, out)
	if err != nil || written != 1 || failed != 3 {
		t.Fatalf("匯出 written=%d failed=%d err=%v", written, failed, err)
	}

	// 對照表讀不到：匯出與法術圖示都回錯誤
	os.Remove(filepath.Join(dir, "Sprite.pak"))
	if _, _, err := exportIcons(s, t.TempDir()); err == nil {
		t.Fatal("pak 不見了匯出要回錯誤")
	}
	if s.spells() != nil {
		t.Fatal("對照表讀不到時回 nil")
	}

	// 索引檔無法讀（是目錄）
	bad := t.TempDir()
	if err := os.Mkdir(filepath.Join(bad, "Sprite.idx"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := openIconStore(bad); err == nil {
		t.Fatal("索引是目錄要回錯誤")
	}
}

package webui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRespawnText(t *testing.T) {
	for sec, want := range map[[2]int]string{
		{0, 0}: "馬上", {0, -5}: "馬上", {0, 7200}: "2 小時", {0, 120}: "2 分鐘", {0, 45}: "45 秒", {0, 3661}: "3661 秒",
		{60, 120}: "1～2 分鐘", {20, 30}: "20～30 秒", {60, 60}: "1 分鐘",
	} {
		if got := respawnText(sec[0], sec[1]); got != want {
			t.Errorf("%v 秒：%q，要 %q", sec, got, want)
		}
	}
}

func TestDirIconsReadAndMissing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "7.png"), []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := openDirIcons(dir)
	if err != nil || d == nil {
		t.Fatalf("err=%v d=%v", err, d)
	}
	if b, err := d.png(7); err != nil || string(b) != "png" {
		t.Fatalf("png=%q err=%v", b, err)
	}
	if _, err := d.png(8); err == nil {
		t.Fatal("不存在的圖示要回 errNotFound")
	}
	// 圖示檔被刪掉：讀檔失敗
	if err := os.Remove(filepath.Join(dir, "7.png")); err != nil {
		t.Fatal(err)
	}
	if _, err := d.png(7); err == nil {
		t.Fatal("檔案消失要回錯誤")
	}
	// 目錄裡的 spell 對照表是目錄而不是檔案
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, "1.png"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(bad, spellIconFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := openDirIcons(bad); err == nil {
		t.Fatal("對照表無法讀取要回錯誤")
	}
	if _, err := (noIcons{}).png(1); err == nil {
		t.Fatal("noIcons 沒有圖示")
	}
}

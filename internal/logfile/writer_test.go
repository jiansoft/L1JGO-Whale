package logfile

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func write(t *testing.T, w *Writer, s string) {
	t.Helper()
	if n, err := w.Write([]byte(s)); err != nil || n != len(s) {
		t.Fatalf("Write(%q) = %d, %v", s, n, err)
	}
}

func content(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWriterRotatesDailyAndPrunes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "logs")
	now := time.Date(2026, 12, 30, 23, 59, 0, 0, time.Local)
	w, err := open(dir, 2, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	// 不是本套件產生的檔案不能刪
	others := []string{"l1jgo-2020-01-01.txt", "l1jgo-notes.log", "other-2020-01-01.log"}
	for _, name := range others {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "l1jgo-2020-01-02.log"), 0o755); err != nil {
		t.Fatal(err)
	}

	write(t, w, "第一天\n")
	for range 3 {
		now = now.AddDate(0, 0, 1)
		write(t, w, now.Format(time.DateOnly)+"\n")
	}
	if err := w.Sync(); err != nil {
		t.Fatal(err)
	}

	want := append([]string{"l1jgo-2020-01-02.log", "l1jgo-2026-12-31.log", "l1jgo-2027-01-01.log", "l1jgo-2027-01-02.log"}, others...)
	slices.Sort(want)
	if got := names(t, dir); !slices.Equal(got, want) {
		t.Fatalf("檔案 %v，應為 %v", got, want)
	}
	if got := content(t, filepath.Join(dir, "l1jgo-2027-01-02.log")); got != "2027-01-02\n" {
		t.Fatalf("內容 %q", got)
	}
}

func TestWriterAppendsAfterRestart(t *testing.T) {
	dir := t.TempDir()
	for _, line := range []string{"一\n", "二\n"} {
		w, err := Open(dir, 0)
		if err != nil {
			t.Fatal(err)
		}
		write(t, w, line)
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		// 關閉後再關閉、再同步都沒有作用
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := w.Sync(); err != nil {
			t.Fatal(err)
		}
	}
	files := names(t, dir)
	if len(files) == 0 || content(t, filepath.Join(dir, files[0])) == "" {
		t.Fatalf("重新開啟應接續原檔：%v", files)
	}
}

func TestWriterKeepsOldFileWhenNewDayFails(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	w, err := open(dir, 30, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	// 用同名目錄讓隔天的檔案開不起來
	if err := os.Mkdir(filepath.Join(dir, "l1jgo-2026-12-24.log"), 0o755); err != nil {
		t.Fatal(err)
	}
	now = now.AddDate(0, 0, 1)
	write(t, w, "仍要留下\n")
	if got := content(t, filepath.Join(dir, "l1jgo-2026-12-23.log")); got != "仍要留下\n" {
		t.Fatalf("開不了新檔應寫回舊檔，得到 %q", got)
	}
	// 沒有舊檔可寫時才回報錯誤
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("x")); err == nil {
		t.Fatal("沒有任何檔案可寫時應回報錯誤")
	}
}

func TestOpenErrors(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(file, 1); err == nil {
		t.Fatal("路徑是檔案時應回報錯誤")
	}
	now := time.Now()
	if err := os.Mkdir(filepath.Join(dir, prefix+now.Format(time.DateOnly)+suffix), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := open(dir, 1, func() time.Time { return now }); err == nil {
		t.Fatal("日誌檔開不起來時應回報錯誤")
	}
	if err := (&Writer{dir: filepath.Join(dir, "none"), keep: 1}).prune(now); err == nil {
		t.Fatal("目錄不存在時應回報錯誤")
	}
}

func TestWriterConcurrent(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	w, err := open(dir, 1, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				_, _ = w.Write([]byte("行\n"))
			}
		})
	}
	wg.Wait()
	if got := len(content(t, filepath.Join(dir, "l1jgo-2026-12-23.log"))); got != 800*len("行\n") {
		t.Fatalf("寫入長度 %d", got)
	}
}

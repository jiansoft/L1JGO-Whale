// Package logfile 提供每天換一個檔案、並自動刪除舊檔的日誌輸出。
package logfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	prefix = "l1jgo-"
	suffix = ".log"
)

// Writer 把日誌寫到 dir/l1jgo-YYYY-MM-DD.log，日期改變時換新檔。可同時從多個 goroutine 使用。
type Writer struct {
	dir  string
	keep int // 保留天數，0 = 永久保留
	now  func() time.Time

	mu   sync.Mutex
	day  string
	file *os.File
}

// Open 建立目錄並開啟今天的日誌檔。同一天重新啟動會接在原檔後面。
func Open(dir string, keepDays int) (*Writer, error) {
	return open(dir, keepDays, time.Now)
}

func open(dir string, keepDays int, now func() time.Time) (*Writer, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("建立日誌目錄: %w", err)
	}
	w := &Writer{dir: dir, keep: keepDays, now: now}
	if err := w.rotate(now()); err != nil {
		return nil, err
	}
	return w, nil
}

// Write 寫入一筆日誌，必要時先換到新一天的檔案。
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if now := w.now(); w.file == nil || now.Format(time.DateOnly) != w.day {
		if err := w.rotate(now); err != nil {
			return 0, err
		}
	}
	return w.file.Write(p)
}

// Sync 把已寫入的內容送到磁碟。
func (w *Writer) Sync() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	return w.file.Sync()
}

// Close 關閉目前的日誌檔。
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

// rotate 先開好新檔再關舊檔；開檔失敗時繼續寫舊檔，不會因此遺失日誌。
func (w *Writer) rotate(now time.Time) error {
	day := now.Format(time.DateOnly)
	// 日誌含玩家 IP 與帳號，只讓執行伺服器的使用者讀取。
	f, err := os.OpenFile(filepath.Join(w.dir, prefix+day+suffix), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		if w.file != nil {
			return nil
		}
		return fmt.Errorf("開啟日誌檔: %w", err)
	}
	if w.file != nil {
		_ = w.file.Close()
	}
	w.file, w.day = f, day
	_ = w.prune(now)
	return nil
}

// prune 刪除超過保留天數的日誌檔，只碰檔名符合本套件格式的檔案。
func (w *Writer) prune(now time.Time) error {
	if w.keep <= 0 {
		return nil
	}
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return err
	}
	oldest := now.AddDate(0, 0, -w.keep).Format(time.DateOnly)
	var errs []error
	for _, e := range entries {
		name, ok := strings.CutPrefix(e.Name(), prefix)
		if !ok || e.IsDir() {
			continue
		}
		day, ok := strings.CutSuffix(name, suffix)
		if !ok {
			continue
		}
		if _, err := time.Parse(time.DateOnly, day); err != nil || day >= oldest {
			continue
		}
		errs = append(errs, os.Remove(filepath.Join(w.dir, e.Name())))
	}
	return errors.Join(errs...)
}

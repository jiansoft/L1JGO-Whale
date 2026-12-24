package chatlog

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/l1jgo/server/internal/persist"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// fakeStore 記下寫入的內容；fails 是接下來要失敗的次數，block 不是 nil 時會卡住寫入。
type fakeStore struct {
	mu     sync.Mutex
	texts  []string
	calls  int
	fails  int
	block  chan struct{}
	purged []time.Time
}

func (s *fakeStore) Insert(_ context.Context, rows []persist.ChatLogRow) error {
	if s.block != nil {
		<-s.block
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.fails > 0 {
		s.fails--
		return errors.New("寫入失敗")
	}
	for _, r := range rows {
		s.texts = append(s.texts, r.Text)
	}
	return nil
}

func (s *fakeStore) Purge(_ context.Context, before time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purged = append(s.purged, before)
	if len(s.purged) == 2 {
		return 0, errors.New("清除失敗")
	}
	return 3, nil
}

func (s *fakeStore) state() (written, calls int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.texts), s.calls
}

func line(text string) persist.ChatLogRow { return persist.ChatLogRow{Channel: 3, Text: text} }

func TestRecorderWritesInBatches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := &fakeStore{}
		r := New(st, zap.NewNop(), false, 0)
		r.Record(line("一"))
		r.Record(line("二"))
		r.Record(persist.ChatLogRow{Channel: whisperChannel, Text: "密語"})
		synctest.Wait()
		if n, _ := st.state(); n != 0 {
			t.Fatal("應累積一段時間再寫入")
		}
		time.Sleep(flushInterval + time.Second)
		synctest.Wait()
		if n, calls := st.state(); n != 2 || calls != 1 {
			t.Fatalf("寫入 %d 筆、%d 次，應為 2 筆 1 次（沒有開啟密語）", n, calls)
		}
		for range maxBatch {
			r.Record(line("滿"))
		}
		synctest.Wait()
		if n, _ := st.state(); n != 2+maxBatch {
			t.Fatalf("累積滿一批要立刻寫入，得到 %d 筆", n)
		}
		r.Record(line("最後"))
		r.Close()
		if n, _ := st.state(); n != 3+maxBatch || st.texts[n-1] != "最後" {
			t.Fatalf("關閉時要寫完剩下的，得到 %d 筆", n)
		}
		if len(st.purged) != 0 {
			t.Error("永久保留時不可清除")
		}
	})
}

func TestRecorderRetriesAndPurges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		core, logs := observer.New(zap.InfoLevel)
		st := &fakeStore{fails: writeAttempts + 1}
		start := time.Now()
		r := New(st, zap.New(core), true, 30)
		r.Record(line("寫不進去"))
		time.Sleep(time.Minute)
		r.Record(persist.ChatLogRow{Channel: whisperChannel, Text: "密語"})
		time.Sleep(time.Minute)
		if n, calls := st.state(); n != 1 || calls != writeAttempts+2 || st.texts[0] != "密語" {
			t.Fatalf("寫入 %v，共 %d 次", st.texts, calls)
		}
		time.Sleep(purgeInterval)
		r.Close()
		if len(st.purged) != 2 || !st.purged[0].Equal(start.AddDate(0, 0, -30)) {
			t.Fatalf("清除時間 %v", st.purged)
		}
		for _, msg := range []string{"聊天紀錄寫入失敗", "已清除過期的聊天紀錄", "清除過期的聊天紀錄失敗"} {
			if logs.FilterMessage(msg).Len() != 1 {
				t.Errorf("應有一則日誌「%s」：%v", msg, logs.All())
			}
		}
	})
}

// 資料庫卡住時主迴圈不可等待：暫存滿了就捨棄並留下日誌，關閉最多等 closeTimeout。
func TestRecorderNeverBlocks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		core, logs := observer.New(zap.ErrorLevel)
		st := &fakeStore{block: make(chan struct{})}
		r := New(st, zap.New(core), false, 0)
		start := time.Now()
		for range maxBatch {
			r.Record(line("卡住的一批"))
		}
		synctest.Wait()
		for range maxPending + 7 {
			r.Record(line("x"))
		}
		if time.Since(start) != 0 {
			t.Fatal("主迴圈不可等待資料庫")
		}
		r.Close()
		if time.Since(start) != closeTimeout {
			t.Errorf("關閉等了 %v", time.Since(start))
		}
		dropped := logs.FilterMessage("聊天紀錄寫入太慢，已捨棄部分紀錄").All()
		if len(dropped) != 1 || dropped[0].ContextMap()["筆數"] != int64(7) || logs.FilterMessage("關閉時聊天紀錄來不及寫完").Len() != 1 {
			t.Errorf("日誌 %v", logs.All())
		}
		close(st.block)
		<-r.done
	})
}

func TestNilRecorderIsUsable(t *testing.T) {
	var r *Recorder
	r.Record(line("x"))
	r.Close()
}

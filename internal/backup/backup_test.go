package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestVerifyRejectsDamagedFiles(t *testing.T) {
	tab := table{Name: "t", Columns: []string{"a"}, Rows: 2}
	m := manifest{Format: formatVersion, Tables: []table{tab}}
	good := writeZip(t, m, map[string]string{tab.file(): "1\n2\n"})
	if _, err := verify(good); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(good)
	must(t, err)
	cut := filepath.Join(t.TempDir(), "cut.zip")
	must(t, os.WriteFile(cut, raw[:len(raw)/2], 0o600))
	// 改掉壓縮內容的一個位元組（檔頭 30 bytes ＋ 檔名之後），檢查碼就不符
	flipped := slices.Clone(raw)
	flipped[30+len(tab.file())+1] ^= 0xff
	broken := filepath.Join(t.TempDir(), "broken.zip")
	must(t, os.WriteFile(broken, flipped, 0o600))

	for name, path := range map[string]string{
		"檔案不存在":  good + ".none",
		"被截斷":    cut,
		"內容損壞":   broken,
		"筆數不符":   writeZip(t, m, map[string]string{tab.file(): "1\n"}),
		"缺少資料表":  writeZip(t, m, nil),
		"沒有說明檔":  writeZip(t, nil, nil),
		"說明檔看不懂": writeZip(t, "x", nil),
		"格式不支援":  writeZip(t, manifest{Format: 99}, nil),
	} {
		if _, err := verify(path); err == nil {
			t.Errorf("%s 應回報錯誤", name)
		}
	}
}

func touch(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		must(t, os.WriteFile(filepath.Join(dir, name), nil, 0o600))
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	must(t, err)
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	if err := prune(filepath.Join(dir, "none"), time.Now()); err != nil {
		t.Fatal(err)
	}
	touch(t, dir, "l1jgo-20261201-000000.zip", "l1jgo-20261210-000000.zip", "l1jgo-20261220-000000.zip", "l1jgo-20200101-000000.txt", "my-20200101-000000.zip", "20200101-000000")
	must(t, prune(dir, time.Date(2026, 12, 5, 0, 0, 0, 0, time.Local)))
	want := []string{"20200101-000000", "l1jgo-20200101-000000.txt", "l1jgo-20261210-000000.zip", "l1jgo-20261220-000000.zip", "my-20200101-000000.zip"}
	if got := names(t, dir); !slices.Equal(got, want) {
		t.Fatalf("剩下 %v", got)
	}
	// 全部過期時仍留下最新的一份
	must(t, prune(dir, time.Date(2030, 1, 1, 0, 0, 0, 0, time.Local)))
	if got := names(t, dir); !slices.Contains(got, "l1jgo-20261220-000000.zip") || slices.Contains(got, "l1jgo-20261210-000000.zip") {
		t.Fatalf("剩下 %v", got)
	}
	if err := prune("bad\x00dir", time.Now()); err == nil {
		t.Fatal("目錄讀不到時應回報錯誤")
	}
}

func TestScheduleTiming(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		core, logs := observer.New(zapcore.InfoLevel)
		start := time.Now()
		var at []time.Duration
		fail := true
		s := Schedule{Dir: dir, Interval: 24 * time.Hour, KeepDays: 2, Log: zap.New(core)}
		s.create = func(_ context.Context, now time.Time) (string, error) {
			at = append(at, now.Sub(start))
			if fail {
				fail = false
				return "", errors.New("磁碟滿了")
			}
			path := filepath.Join(dir, filePrefix+now.Format(fileTime)+fileSuffix)
			return path, os.WriteFile(path, []byte("x"), 0o600)
		}
		// 上次備份是 20 小時前，所以 4 小時後才輪到下一次
		touch(t, dir, filePrefix+start.Add(-20*time.Hour).Format(fileTime)+fileSuffix)

		ctx, cancel := context.WithCancel(t.Context())
		go s.run(ctx)
		time.Sleep(80 * time.Hour)
		cancel()
		synctest.Wait()

		first := 4 * time.Hour
		want := []time.Duration{first, first + retryAfter, first + retryAfter + 24*time.Hour, first + retryAfter + 48*time.Hour, first + retryAfter + 72*time.Hour}
		if !slices.Equal(at, want) {
			t.Fatalf("備份時間 %v，應為 %v", at, want)
		}
		if got := names(t, dir); len(got) != 3 {
			t.Fatalf("保留 2 天，應剩 3 份：%v", got)
		}
		if logs.FilterLevelExact(zapcore.ErrorLevel).Len() != 1 || logs.FilterMessage("資料庫備份完成").Len() != 4 {
			t.Fatalf("日誌 %v", logs.All())
		}
	})
}

// 備份程式發生異常時不可拖垮伺服器，稍後要再試。
func TestScheduleSurvivesPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		core, logs := observer.New(zapcore.ErrorLevel)
		calls := 0
		s := Schedule{Dir: t.TempDir(), Interval: 24 * time.Hour, Log: zap.New(core)}
		s.create = func(context.Context, time.Time) (string, error) {
			if calls++; calls == 1 {
				panic("備份異常")
			}
			return "", nil
		}
		ctx, cancel := context.WithCancel(t.Context())
		go s.run(ctx)
		time.Sleep(retryAfter + time.Second)
		cancel()
		synctest.Wait()
		if calls != 2 || logs.Len() != 1 {
			t.Fatalf("應在 %v 後再試：備份 %d 次，日誌 %v", retryAfter, calls, logs.All())
		}
	})
}

func TestScheduleUntilNext(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	for _, tt := range []struct {
		name string
		last time.Time
		want time.Duration
	}{
		{"剛備份過", now.Add(-time.Hour), 5 * time.Hour},
		{"早就該備份", now.Add(-100 * time.Hour), 0},
		{"電腦時間往回調", now.Add(1000 * time.Hour), 6 * time.Hour},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := Schedule{Dir: t.TempDir(), Interval: 6 * time.Hour}
			touch(t, s.Dir, filePrefix+tt.last.Format(fileTime)+fileSuffix)
			if got := s.untilNext(now); got != tt.want {
				t.Fatalf("得到 %v，應為 %v", got, tt.want)
			}
		})
	}
	if got := (Schedule{Dir: filepath.Join(t.TempDir(), "none")}).untilNext(now); got != 0 {
		t.Fatalf("從沒備份過應立刻備份，得到 %v", got)
	}
}

func TestScheduleStopsQuietly(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s := Schedule{Log: zap.New(core)}
	s.create = func(ctx context.Context, _ time.Time) (string, error) { return "", ctx.Err() }
	if s.backup(ctx); logs.Len() != 0 {
		t.Fatalf("關閉伺服器時中止備份不是失敗：%v", logs.All())
	}
}

func TestSchedulePruneFailureIsOnlyWarned(t *testing.T) {
	core, logs := observer.New(zapcore.WarnLevel)
	s := Schedule{Dir: "bad\x00dir", Interval: time.Hour, KeepDays: 1, Log: zap.New(core)}
	s.create = func(context.Context, time.Time) (string, error) { return "", nil }
	if got := s.backup(t.Context()); got != time.Hour || logs.Len() != 1 {
		t.Fatalf("間隔 %v，日誌 %v", got, logs.All())
	}
}

package itemflow

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// fakeStore 記下寫入的內容；fails 是接下來要失敗的次數，block 不是 nil 時會卡住寫入。
type fakeStore struct {
	mu     sync.Mutex
	rows   []persist.ItemFlowRow
	calls  int
	fails  int
	block  chan struct{}
	purged []time.Time
}

func (s *fakeStore) Insert(_ context.Context, rows []persist.ItemFlowRow) error {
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
	s.rows = append(s.rows, rows...)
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

func (s *fakeStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rows)
}

func hero(items ...*world.InvItem) *world.PlayerInfo {
	return &world.PlayerInfo{CharID: 7, Name: "勇者", X: 10, Y: 20, MapID: 4, Inv: &world.Inventory{Items: items}}
}

func TestRecordDiffsInventory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := &fakeStore{}
		r := New(st, zap.NewNop(), 0)
		sword := &world.InvItem{ObjectID: 1, ItemID: 35, Name: "劍", Count: 1, EnchantLvl: 6}
		ring := &world.InvItem{ObjectID: 2, ItemID: 20304, Name: "戒指", Count: 1}
		scroll := &world.InvItem{ObjectID: 3, ItemID: 50, Name: "卷軸", Count: 1}
		p := hero(sword, ring, scroll)
		r.Record(p, "第一次只當起點", "")
		r.Record(p, "沒有變動", "")
		sword.Identified = true
		r.Record(p, "其他欄位不算變動", "")

		sword.EnchantLvl = 7
		r.Record(p, "強化", "")
		p.Inv.Items = []*world.InvItem{sword, scroll}
		r.Record(p, "消失", "怪物")
		scroll.ItemID, scroll.Name = 51, "新卷軸"
		p.Inv.Items = append(p.Inv.Items, &world.InvItem{ObjectID: 4, ItemID: 60, Name: "盾", Count: 1, EnchantLvl: 2})
		r.Record(p, "換種類與取得", "")

		r.Forget(p)
		p.Inv.Items = nil
		r.Record(p, "重新當起點", "")
		r.Close()

		type row struct {
			name, reason, other string
			delta               int64
			after               int32
			from, to            int16
		}
		var got []row
		for _, e := range st.rows {
			if e.CharID != 7 || e.CharName != "勇者" || e.MapID != 4 || e.X != 10 || e.Y != 20 || e.At.IsZero() {
				t.Errorf("角色與地點 %+v", e)
			}
			got = append(got, row{e.ItemName, e.Reason, e.Other, e.Delta, e.CountAfter, e.EnchantFrom, e.Enchant})
		}
		want := []row{
			{"劍", "強化", "", 0, 1, 6, 7},
			{"戒指", "消失", "怪物", -1, 0, 0, 0},
			{"新卷軸", "換種類與取得", "", 1, 1, 0, 0},
			{"盾", "換種類與取得", "", 1, 1, 2, 2},
			{"卷軸", "換種類與取得", "", -1, 0, 0, 0},
		}
		if !slices.Equal(got, want) {
			t.Errorf("紀錄\n%v\n預期\n%v", got, want)
		}
	})
}

func TestStacksAreMergedPerMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := &fakeStore{}
		r := New(st, zap.NewNop(), 0)
		arrows := &world.InvItem{ObjectID: 1, ItemID: 40743, Name: "箭", Count: 1000, Stackable: true}
		p := hero(arrows)
		r.Baseline(p)
		tick := func(d time.Duration) {
			for range int(d / (200 * time.Millisecond)) {
				time.Sleep(200 * time.Millisecond)
				r.Update()
			}
			synctest.Wait()
		}
		for range 85 {
			arrows.Count--
			r.Record(p, "射擊", "")
		}
		arrows.Count += 10
		r.Record(p, "掉落", "妖魔")
		p.Inv.Items = append(p.Inv.Items, &world.InvItem{ObjectID: 2, ItemID: 35, Name: "劍", Count: 1})
		r.Record(p, "掉落", "妖魔")

		tick(6 * time.Second)
		if st.count() != 1 || st.rows[0].ItemName != "劍" {
			t.Fatalf("不可堆疊的道具要先寫入 %+v", st.rows)
		}
		tick(time.Minute)
		if st.count() != 3 {
			t.Fatalf("相同原因的箭要合併 %+v", st.rows)
		}
		for _, e := range st.rows[1:] {
			if e.Reason == "射擊" && (e.Delta != -85 || e.CountAfter != 915) || e.Reason == "掉落" && (e.Delta != 10 || e.CountAfter != 925) {
				t.Errorf("合併結果 %+v", e)
			}
		}
		calls := st.calls
		tick(2 * time.Minute)
		if st.calls != calls {
			t.Error("沒有變動時不應寫入")
		}
		r.Close()
	})
}

func TestWriteRetriesAndPurges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		core, logs := observer.New(zap.InfoLevel)
		st := &fakeStore{fails: 2}
		r := New(st, zap.New(core), 30)
		ring := &world.InvItem{ObjectID: 1, ItemID: 1, Count: 1}
		p := hero()
		r.Baseline(p)
		change := func() {
			if len(p.Inv.Items) == 0 {
				p.Inv.Items = []*world.InvItem{ring}
			} else {
				p.Inv.Items = nil
			}
			r.Record(p, "x", "")
			time.Sleep(rowInterval)
			r.Update()
			time.Sleep(10 * time.Second)
		}
		change()
		if st.count() != 1 {
			t.Fatal("失敗兩次後第三次要寫入成功")
		}
		st.fails = writeAttempts
		change()
		if st.count() != 1 || logs.FilterMessage("道具流向紀錄寫入失敗").Len() != 1 {
			t.Fatal("一直失敗時要記錄錯誤並放棄這批")
		}

		time.Sleep(2 * purgeInterval)
		r.Close()
		if len(st.purged) != 3 || time.Since(st.purged[2]) < 30*24*time.Hour {
			t.Fatalf("啟動時與每隔一段時間要清除過期紀錄 %v", st.purged)
		}
		if logs.FilterMessage("清除過期的道具流向紀錄失敗").Len() != 1 || logs.FilterMessage("已清除過期的道具流向紀錄").Len() != 2 {
			t.Error("清除結果要寫入日誌")
		}
	})
}

// 資料庫卡住時不可拖住主迴圈；暫存太多才捨棄。
// panicStore 第一次清除與第一次寫入都會 panic。
type panicStore struct {
	fakeStore
	purges, inserts int
}

func (s *panicStore) Purge(ctx context.Context, before time.Time) (int64, error) {
	if s.purges++; s.purges == 1 {
		panic("清除異常")
	}
	return s.fakeStore.Purge(ctx, before)
}

func (s *panicStore) Insert(ctx context.Context, rows []persist.ItemFlowRow) error {
	if s.inserts++; s.inserts == 1 {
		panic("寫入異常")
	}
	return s.fakeStore.Insert(ctx, rows)
}

// 寫入發生異常只損失那一批，之後的紀錄照常寫入，關閉時也不會卡住。
func TestWriterSurvivesPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		core, logs := observer.New(zap.ErrorLevel)
		st := &panicStore{}
		r := New(st, zap.New(core), 30)
		sword := &world.InvItem{ObjectID: 1, ItemID: 35, Name: "劍", Count: 1}
		p := hero(sword)
		r.Baseline(p)
		for range 2 {
			sword.EnchantLvl++
			r.Record(p, "強化", "")
			time.Sleep(rowInterval + time.Second)
			r.Update()
			synctest.Wait()
		}
		r.Close()
		if st.count() != 1 || logs.FilterMessage("背景工作發生異常").Len() != 2 {
			t.Fatalf("應寫入第二批，得到 %d 筆；日誌 %v", st.count(), logs.All())
		}
	})
}

func TestSlowStoreDoesNotBlock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		core, logs := observer.New(zap.ErrorLevel)
		st := &fakeStore{block: make(chan struct{})}
		r := New(st, zap.New(core), 0)
		p := hero()
		row := persist.ItemFlowRow{CharID: p.CharID}
		start := time.Now()
		push := func(n int) {
			r.rows = append(r.rows, slices.Repeat([]persist.ItemFlowRow{row}, n)...)
			r.nextRows = time.Now()
			r.Update()
			synctest.Wait()
		}
		for range cap(r.batches) + 1 { // 1 批寫入中，其餘排滿佇列
			push(1)
		}
		push(1)
		if len(r.rows) != 1 {
			t.Fatalf("排不進去的要留著 %d", len(r.rows))
		}
		push(maxPending)
		if len(r.rows) != 0 || logs.Len() != 1 {
			t.Fatal("超過上限要捨棄並記錄錯誤")
		}
		if time.Since(start) != 0 {
			t.Fatal("主迴圈不可等待資料庫")
		}

		// 關閉時最多等 closeTimeout
		r.rows = []persist.ItemFlowRow{row}
		r.Close()
		if time.Since(start) != closeTimeout || !strings.Contains(logs.All()[1].Message, "來不及寫入") {
			t.Fatalf("等待 %v", time.Since(start))
		}
		close(st.block)
		close(r.batches)
		<-r.done
	})
}

func TestCloseGivesUpOnStuckWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		core, logs := observer.New(zap.ErrorLevel)
		st := &fakeStore{block: make(chan struct{})}
		r := New(st, zap.New(core), 0)
		r.rows = []persist.ItemFlowRow{{}}
		r.Close()
		if logs.FilterMessage("關閉時道具流向紀錄來不及寫完").Len() != 1 {
			t.Error("寫不完要記錄錯誤")
		}
		close(st.block)
		<-r.done
	})
}

func TestNilRecorderIsUsable(t *testing.T) {
	var r *Recorder
	r.Baseline(hero())
	r.Record(hero(), "x", "")
	r.Forget(hero())
	r.Update()
	r.Close()

	r = New(&fakeStore{}, zap.NewNop(), 0)
	defer r.Close()
	r.Record(nil, "x", "") // 角色已離線
	r.Baseline(&world.PlayerInfo{})
	r.Record(&world.PlayerInfo{}, "x", "")
	if len(r.snaps) != 0 {
		t.Error("沒有背包的角色不記錄")
	}
}

func BenchmarkRecordUnchanged(b *testing.B) {
	r := New(&fakeStore{}, zap.NewNop(), 0)
	defer r.Close()
	p := hero()
	for i := range int32(100) {
		p.Inv.Items = append(p.Inv.Items, &world.InvItem{ObjectID: i, ItemID: i, Count: 1})
	}
	r.Baseline(p)
	for b.Loop() {
		r.Record(p, "x", "")
	}
}

// 比對背包有沒有變；沒有開流水帳時一律沒變。
func TestChangedTellsWhetherToRecord(t *testing.T) {
	sword := &world.InvItem{ObjectID: 1, ItemID: 1, Name: "劍", Count: 1}
	p := hero(sword)
	r := New(&fakeStore{}, zap.NewNop(), 0)
	defer r.Close()
	if !r.Changed(p) {
		t.Error("還沒記過起點，要記錄")
	}
	r.Baseline(p)
	if r.Changed(p) {
		t.Error("背包沒有變")
	}
	if sword.Count = 2; !r.Changed(p) {
		t.Error("數量變了要記錄")
	}
	var off *Recorder
	if off.Changed(p) || r.Changed(nil) || r.Changed(&world.PlayerInfo{}) {
		t.Error("沒有開或沒有背包時不用記錄")
	}
}

// 不用記的變動要略過，但之後的紀錄還是要從略過之後的數量算起。
func TestSkippedChangesAreNotStored(t *testing.T) {
	st := &fakeStore{}
	r := New(st, zap.NewNop(), 0)
	r.Skip = func(reason string, itemID int32, delta int64) bool {
		return reason == "喝水" && itemID == 40010 && delta < 0
	}
	water := &world.InvItem{ObjectID: 1, ItemID: 40010, Name: "藥水", Count: 10, Stackable: true}
	sword := &world.InvItem{ObjectID: 2, ItemID: 35, Name: "劍", Count: 1}
	p := hero(water, sword)
	r.Baseline(p)
	water.Count = 7
	sword.EnchantLvl = 1
	r.Record(p, "喝水", "")
	water.Count = 5
	r.Record(p, "丟棄", "")
	r.Close()
	if len(st.rows) != 2 || st.rows[0].ItemName != "劍" || st.rows[1].Delta != -2 || st.rows[1].CountAfter != 5 {
		t.Errorf("紀錄 %+v", st.rows)
	}
}

// 撿到不值錢的裝備又馬上刪掉的，兩筆都不記；留著的、強化過的、換了人的都要記。
func TestJunkThrownAwayAtOnceIsNotStored(t *testing.T) {
	const axe = 143
	start := func() (*fakeStore, *Recorder) {
		st := &fakeStore{}
		r := New(st, zap.NewNop(), 0)
		r.Junk = func(reason string, itemID int32) bool {
			return itemID == axe && (reason == "掉落" || reason == "刪除")
		}
		return st, r
	}
	take := func(r *Recorder, p *world.PlayerInfo, id, item int32) *world.InvItem {
		it := &world.InvItem{ObjectID: id, ItemID: item, Name: "斧", Count: 1}
		p.Inv.Items = append(p.Inv.Items, it)
		r.Record(p, "掉落", "")
		return it
	}
	lose := func(r *Recorder, p *world.PlayerInfo, reason string) {
		p.Inv.Items = nil
		r.Record(p, reason, "")
	}
	for _, tt := range []struct {
		name string
		play func(r *Recorder, p *world.PlayerInfo)
		want []string
	}{
		{"馬上刪掉", func(r *Recorder, p *world.PlayerInfo) { take(r, p, 1, axe); lose(r, p, "刪除") }, nil},
		{"留著", func(r *Recorder, p *world.PlayerInfo) { take(r, p, 1, axe) }, []string{"掉落"}},
		{"值錢的", func(r *Recorder, p *world.PlayerInfo) { take(r, p, 1, 35); lose(r, p, "刪除") }, []string{"掉落", "刪除"}},
		{"丟在地上", func(r *Recorder, p *world.PlayerInfo) { take(r, p, 1, axe); lose(r, p, "丟棄") }, []string{"掉落", "丟棄"}},
		{"強化過", func(r *Recorder, p *world.PlayerInfo) {
			take(r, p, 1, axe).EnchantLvl = 1
			r.Record(p, "強化", "")
			lose(r, p, "刪除")
		}, []string{"掉落", "強化", "刪除"}},
		{"原本就有的", func(r *Recorder, p *world.PlayerInfo) {
			p.Inv.Items = []*world.InvItem{{ObjectID: 9, ItemID: axe, Count: 1}}
			r.Baseline(p)
			lose(r, p, "刪除")
		}, []string{"刪除"}},
		{"放了很久才刪", func(r *Recorder, p *world.PlayerInfo) {
			take(r, p, 1, axe)
			r.collectJunk(time.Now().Add(-junkHold)) // 還沒到時間
			if len(r.junk) != 1 {
				t.Error("還沒到時間就寫入了")
			}
			r.collectJunk(time.Now())
			lose(r, p, "刪除")
		}, []string{"掉落", "刪除"}},
	} {
		st, r := start()
		p := hero()
		r.Baseline(p)
		tt.play(r, p)
		r.Close()
		var got []string
		for _, row := range st.rows {
			got = append(got, row.Reason)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s：記了 %v，應該是 %v", tt.name, got, tt.want)
		}
	}
}

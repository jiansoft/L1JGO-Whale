package persist

import "testing"

// 分散自動存檔只標記到指定 id，之後寫入的 WAL 保持未處理。
func TestWALMarkProcessedThrough(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	repo := NewWALRepo(db)
	if _, err := db.Pool.Exec(ctx, `DELETE FROM economic_wal`); err != nil {
		t.Fatal(err)
	}
	if id, err := repo.LatestUnprocessedID(ctx); err != nil || id != 0 {
		t.Fatalf("沒有 WAL 時=%d %v", id, err)
	}
	write := func() int64 {
		t.Helper()
		if err := repo.WriteWAL(ctx, []WALEntry{{TxType: "trade", FromChar: 1, ToChar: 2, GoldAmount: 1}}); err != nil {
			t.Fatal(err)
		}
		id, err := repo.LatestUnprocessedID(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := write()
	second := write()
	if second <= first {
		t.Fatalf("id 應遞增 %d %d", first, second)
	}
	if err := repo.MarkProcessedThrough(ctx, first); err != nil {
		t.Fatal(err)
	}
	if id, _ := repo.LatestUnprocessedID(ctx); id != second {
		t.Fatalf("只應標記到 %d，剩下 %d", first, id)
	}
	if err := repo.MarkProcessedThrough(ctx, second); err != nil {
		t.Fatal(err)
	}
	if id, _ := repo.LatestUnprocessedID(ctx); id != 0 {
		t.Fatalf("全部標記後仍剩 %d", id)
	}
}

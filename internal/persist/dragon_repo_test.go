package persist

import (
	"context"
	"testing"
	"time"
)

func TestDragonRepo(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	repo := NewDragonRepo(db)
	list := func() []DragonPortal {
		got := must[[]DragonPortal](t)(repo.LoadAll(ctx))
		for i := range got {
			got[i].ExpiresAt = got[i].ExpiresAt.UTC()
		}
		return got
	}
	if got := list(); len(got) != 0 {
		t.Fatalf("一開始不應有資料：%v", got)
	}

	expires := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	valley := DragonPortal{Slot: 12, X: 33726, Y: 32506, MapID: 4, ExpiresAt: expires}
	lair := DragonPortal{Slot: 3, Stage: 1, X: 33000, Y: 32000, MapID: 4, Heading: 6, ExpiresAt: expires}
	ok(t, repo.Save(ctx, valley), repo.Save(ctx, lair))
	lair.Stage, lair.X, lair.ExpiresAt = 2, 33001, expires.Add(time.Hour)
	ok(t, repo.Save(ctx, lair))
	if got := list(); len(got) != 2 || got[0] != lair || got[1] != valley {
		t.Fatalf("應依編號排序，重複儲存要覆寫：%+v", got)
	}

	ok(t, repo.Delete(ctx, 3), repo.Delete(ctx, 3))
	if got := list(); len(got) != 1 || got[0] != valley {
		t.Fatalf("只應刪掉副本：%+v", got)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := repo.LoadAll(canceled); err == nil {
		t.Fatal("查詢失敗應回傳錯誤")
	}
}

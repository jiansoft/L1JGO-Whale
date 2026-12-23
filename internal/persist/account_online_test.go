package persist

import (
	"context"
	"errors"
	"testing"
)

// 啟動時清除上次當機殘留的在線旗標；同一 schema 第二個伺服器拿不到租約。
func TestBeginOnlineState(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	repo := NewAccountRepo(db)
	for _, name := range []string{"stale1", "stale2", "offline"} {
		must[*AccountRow](t)(repo.Create(ctx, name, "pw", "127.0.0.1", "h"))
	}
	ok(t, repo.SetOnline(ctx, "stale1", true), repo.SetOnline(ctx, "stale2", true))

	lease, n, err := repo.BeginOnlineState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("清除帳號數=%d，預期 2", n)
	}
	var online int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE online`).Scan(&online); err != nil || online != 0 {
		t.Fatalf("仍有 %d 個帳號在線 err=%v", online, err)
	}

	if _, _, err := repo.BeginOnlineState(ctx); !errors.Is(err, ErrOnlineStateOwned) {
		t.Fatalf("第二個伺服器要拿到 ErrOnlineStateOwned，got %v", err)
	}

	// 正常關閉時清除在線旗標，不必等下次啟動；沒拿到租約的伺服器不可清除。
	countOnline := func() (n int) {
		t.Helper()
		ok(t, db.Pool.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE online`).Scan(&n))
		return n
	}
	ok(t, repo.SetOnline(ctx, "stale1", true))
	if _, _, err := repo.BeginOnlineState(ctx); !errors.Is(err, ErrOnlineStateOwned) || countOnline() != 1 {
		t.Fatalf("第二個伺服器不可動到在線狀態，剩 %d err=%v", countOnline(), err)
	}
	ok(t, lease.Close(ctx), lease.Close(ctx))
	if n := countOnline(); n != 0 {
		t.Fatalf("關閉後仍有 %d 個帳號在線", n)
	}
	var nilLease *OnlineLease
	ok(t, nilLease.Close(ctx))

	again, n, err := repo.BeginOnlineState(ctx)
	if err != nil || n != 0 {
		t.Fatalf("釋放後要能再取得租約 n=%d err=%v", n, err)
	}
	ok(t, again.Close(ctx))
}

// 連不上資料庫、資料表壞掉時回報錯誤且不留下租約。
func TestBeginOnlineStateErrors(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	repo := NewAccountRepo(db)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := repo.BeginOnlineState(canceled); err == nil {
		t.Fatal("連線失敗要回錯誤")
	}

	ok(t, func() error {
		_, err := db.Pool.Exec(ctx, `ALTER TABLE characters RENAME COLUMN online_status TO online_status_x`)
		return err
	}())
	if _, _, err := repo.BeginOnlineState(ctx); err == nil {
		t.Fatal("清除角色在線狀態失敗要回錯誤")
	}
	ok(t, func() error {
		_, err := db.Pool.Exec(ctx, `ALTER TABLE accounts RENAME COLUMN online TO online_x`)
		return err
	}())
	if _, _, err := repo.BeginOnlineState(ctx); err == nil {
		t.Fatal("清除帳號在線狀態失敗要回錯誤")
	}

	// 失敗後鎖必須已釋放：修好資料表就能取得。
	ok(t, func() error {
		_, err := db.Pool.Exec(ctx, `ALTER TABLE accounts RENAME COLUMN online_x TO online;
			ALTER TABLE characters RENAME COLUMN online_status_x TO online_status`)
		return err
	}())
	lease, _, err := repo.BeginOnlineState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ok(t, lease.Close(ctx))
}

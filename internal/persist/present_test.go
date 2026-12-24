package persist

import (
	"context"
	"slices"
	"testing"
)

func TestPresent(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	repo := NewWarehouseRepo(db)
	potion := WarehouseItem{WhType: 3, ItemID: 40010, Count: 5, Bless: 1, Identified: true}
	stacks := func(account string, whType int16) (counts []int32) {
		t.Helper()
		for _, it := range must[[]WarehouseItem](t)(repo.Load(ctx, account, whType)) {
			counts = append(counts, it.Count)
		}
		slices.Sort(counts)
		return counts
	}
	deposit := func(account string, whType, bless int16, count int32) {
		t.Helper()
		must[int32](t)(repo.Deposit(ctx, WarehouseItem{AccountName: account, WhType: whType, ItemID: 40010, Count: count, Bless: bless, Identified: true}))
	}
	deposit("有藥水", 3, 1, 10)
	deposit("有藥水", 3, 1, 20) // 同一種有兩疊時只加在一疊上
	deposit("快滿了", 3, 1, maxWarehouseStack-4)
	deposit("別的倉庫", 4, 1, 7)
	deposit("詛咒藥水", 3, 2, 7)

	ok(t, repo.Present(ctx, []string{"有藥水", "快滿了", "別的倉庫", "詛咒藥水", "空的"}, potion, true))
	for account, want := range map[string][]int32{
		"有藥水": {15, 20}, "快滿了": {5, maxWarehouseStack - 4}, "別的倉庫": {5}, "詛咒藥水": {5, 7}, "空的": {5}, "沒份": nil,
	} {
		if got := stacks(account, 3); !slices.Equal(got, want) {
			t.Errorf("%s 的個人倉庫 %v，應為 %v", account, got, want)
		}
	}
	if got := stacks("別的倉庫", 4); !slices.Equal(got, []int32{7}) {
		t.Errorf("精靈倉庫不該變動：%v", got)
	}

	sword := WarehouseItem{WhType: 3, ItemID: 58, Count: 3, EnchantLvl: 10, Bless: 1, Identified: true, ChargeCount: 2}
	ok(t, repo.Present(ctx, []string{"武器甲", "武器乙"}, sword, false))
	for _, account := range []string{"武器甲", "武器乙"} {
		got := must[[]WarehouseItem](t)(repo.Load(ctx, account, 3))
		if len(got) != 3 {
			t.Fatalf("%s 收到 %d 件，應為 3", account, len(got))
		}
		if it := got[0]; it.ItemID != 58 || it.Count != 1 || it.EnchantLvl != 10 || it.Bless != 1 || !it.Identified || it.ChargeCount != 2 {
			t.Fatalf("道具內容 %+v", it)
		}
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if repo.Present(canceled, []string{"空的"}, potion, true) == nil || repo.Present(canceled, []string{"空的"}, sword, false) == nil {
		t.Error("資料庫錯誤應回傳")
	}
	if got := stacks("空的", 3); !slices.Equal(got, []int32{5}) {
		t.Errorf("失敗時不可寫入：%v", got)
	}
}

func TestAccountNames(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	accounts, chars := NewAccountRepo(db), NewCharacterRepo(db)
	for _, name := range []string{"b", "a", "c"} {
		must[*AccountRow](t)(accounts.Create(ctx, name, "pw-123456", "", ""))
	}
	for name, c := range map[string]CharacterRow{
		"十級": {AccountName: "a", Level: 10}, "二十級": {AccountName: "a", Level: 20},
		"五十級": {AccountName: "b", Level: 50}, "要刪的": {AccountName: "c", Level: 15},
	} {
		c.Name = name
		ok(t, chars.Create(ctx, &c))
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE characters SET deleted_at = NOW() WHERE name = '要刪的'`); err != nil {
		t.Fatal(err)
	}
	if got := must[[]string](t)(accounts.Names(ctx)); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("所有帳號 %v", got)
	}
	for _, tt := range []struct {
		low, high int16
		want      []string
	}{{10, 20, []string{"a"}}, {1, 99, []string{"a", "b"}}, {15, 15, []string{}}} {
		if got := must[[]string](t)(accounts.NamesByCharLevel(ctx, tt.low, tt.high)); !slices.Equal(got, tt.want) {
			t.Errorf("%d～%d 級的帳號 %v，應為 %v", tt.low, tt.high, got, tt.want)
		}
	}
}

package persist

import (
	"testing"
	"time"
)

func TestItemFlowRepo(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	repo := NewItemFlowRepo(db)
	now := time.Now()
	ok(t, repo.Insert(ctx, nil), repo.Insert(ctx, []ItemFlowRow{
		{At: now.AddDate(0, 0, -10), CharID: 1, CharName: "甲", ObjID: 5, ItemID: 40308, ItemName: "金幣", Delta: -2_000_000_000, Reason: "丟棄"},
		{At: now, CharID: 1, CharName: "甲", ObjID: 6, ItemID: 35, ItemName: "劍", CountAfter: 1, EnchantFrom: 6, Enchant: 7, Reason: "使用道具", Other: "x", MapID: 4, X: 1, Y: 2},
	}))
	if n := must[int64](t)(repo.Purge(ctx, now.AddDate(0, 0, -9))); n != 1 {
		t.Fatalf("清除 %d 筆", n)
	}
	var got ItemFlowRow
	if err := db.Pool.QueryRow(ctx, `SELECT char_id, char_name, obj_id, item_id, item_name, delta, count_after, enchant_from,
		enchant_lvl, reason, other, map_id, x, y FROM item_flow`).Scan(&got.CharID, &got.CharName, &got.ObjID, &got.ItemID, &got.ItemName,
		&got.Delta, &got.CountAfter, &got.EnchantFrom, &got.Enchant, &got.Reason, &got.Other, &got.MapID, &got.X, &got.Y); err != nil {
		t.Fatal(err)
	}
	want := ItemFlowRow{CharID: 1, CharName: "甲", ObjID: 6, ItemID: 35, ItemName: "劍", CountAfter: 1, EnchantFrom: 6, Enchant: 7,
		Reason: "使用道具", Other: "x", MapID: 4, X: 1, Y: 2}
	if got != want {
		t.Fatalf("讀回 %+v", got)
	}
	if _, err := db.Pool.Exec(ctx, `DROP TABLE item_flow`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Purge(ctx, now); err == nil {
		t.Fatal("清除失敗要回報")
	}
}

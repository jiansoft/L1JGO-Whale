package persist

import (
	"testing"
	"time"
)

func TestChatLogRepo(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	repo := NewChatLogRepo(db)
	now := time.Now()
	want := ChatLogRow{Account: "acc", CharID: 1, CharName: "甲", ClanName: "盟", Channel: 1, Target: "乙", MapID: 4, X: 1, Y: 2, Text: "你好"}
	recent := want
	recent.At = now
	ok(t, repo.Insert(ctx, nil), repo.Insert(ctx, []ChatLogRow{{At: now.AddDate(0, 0, -31), CharName: "甲", Text: "舊的"}, recent}))
	if n := must[int64](t)(repo.Purge(ctx, now.AddDate(0, 0, -30))); n != 1 {
		t.Fatalf("清除 %d 筆", n)
	}
	var got ChatLogRow
	if err := db.Pool.QueryRow(ctx, `SELECT account_name, char_id, char_name, clan_name, channel, target_name, map_id, x, y, text FROM chat_log`).
		Scan(&got.Account, &got.CharID, &got.CharName, &got.ClanName, &got.Channel, &got.Target, &got.MapID, &got.X, &got.Y, &got.Text); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("讀回 %+v", got)
	}
	if _, err := db.Pool.Exec(ctx, `DROP TABLE chat_log`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Purge(ctx, now); err == nil || repo.Insert(ctx, []ChatLogRow{recent}) == nil {
		t.Fatal("資料庫錯誤要回報")
	}
}

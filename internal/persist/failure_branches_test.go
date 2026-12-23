package persist

import "testing"

// 啟動清除在線旗標：任何一步失敗都回錯誤，不留租約。
func TestBeginOnlineStateFailures(t *testing.T) {
	db := testDB(t)
	repo := NewAccountRepo(db)
	for _, table := range []string{"accounts", "characters"} {
		restore := failOn(t, db, table, "UPDATE", "")
		if _, _, err := repo.BeginOnlineState(t.Context()); err == nil {
			t.Errorf("%s 更新失敗要回錯誤", table)
		}
		restore()
	}
	// 關閉時清除失敗要回錯誤，但租約仍要釋放
	lease, _, err := repo.BeginOnlineState(t.Context())
	ok(t, err)
	must[*AccountRow](t)(repo.Create(t.Context(), "acc", "pw-123456", "", ""))
	ok(t, repo.SetOnline(t.Context(), "acc", true))
	restore := failOn(t, db, "accounts", "UPDATE", "")
	if err := lease.Close(t.Context()); err == nil {
		t.Error("清除失敗要回錯誤")
	}
	restore()
	lease, stale, err := repo.BeginOnlineState(t.Context())
	if ok(t, err, lease.Close(t.Context())); stale != 1 {
		t.Errorf("下次啟動時清除 %d 個帳號，應為 1", stale)
	}
}

// 聯合血盟後段步驟（邀請者階級、角色階級）失敗也要整批回滾。
func TestMergeClansLateStepFailures(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	clans, chars := NewClanRepo(db), NewCharacterRepo(db)
	must[*AccountRow](t)(NewAccountRepo(db).Create(ctx, "acc", "pw-123456", "", ""))
	mk := func(name string) *CharacterRow {
		r := &CharacterRow{AccountName: "acc", Name: name, Level: 50, HP: 1, MaxHP: 1, MapID: 4}
		ok(t, chars.Create(ctx, r))
		return r
	}
	a, b := mk("甲"), mk("乙")
	oldID := must[int32](t)(clans.CreateClan(ctx, a.ID, a.Name, "舊盟", 1))
	newID := must[int32](t)(clans.CreateClan(ctx, b.ID, b.Name, "新盟", 2))

	// 第一個 UPDATE characters 設成階級 8，第二個設成 10：只讓設成 10 的失敗
	restore := failOn(t, db, "characters", "UPDATE", "NEW.clan_rank = 10")
	err := clans.MergeClans(ctx, oldID, newID, "新盟", 8, b.ID, 10)
	restore()
	if err == nil {
		t.Fatal("邀請者階級寫入失敗要回錯誤")
	}
	rows, _, _ := clans.LoadAll(ctx)
	if len(rows) != 2 {
		t.Fatal("失敗後舊血盟要還在")
	}

	// 只讓成員階級寫入（clan_members.rank = 10）失敗
	restore = failOn(t, db, "clan_members", "UPDATE", "NEW.rank = 10")
	err = clans.MergeClans(ctx, oldID, newID, "新盟", 8, b.ID, 10)
	restore()
	if err == nil {
		t.Fatal("邀請者成員階級寫入失敗要回錯誤")
	}
}

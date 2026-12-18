package persist

import "testing"

// 聯合血盟：舊血盟成員併進新血盟，任一步失敗整批回滾；成功時舊血盟被刪除。
func TestMergeClansAtomicAndSuccess(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	clans, chars := NewClanRepo(db), NewCharacterRepo(db)
	must[*AccountRow](t)(NewAccountRepo(db).Create(ctx, "acc", "pw-123456", "", ""))
	mk := func(name string) *CharacterRow {
		r := &CharacterRow{AccountName: "acc", Name: name, Level: 50, HP: 1, MaxHP: 1, MapID: 4}
		ok(t, chars.Create(ctx, r))
		return r
	}
	oldLeader, newLeader, member := mk("舊盟主"), mk("新盟主"), mk("舊盟員")
	oldID := must[int32](t)(clans.CreateClan(ctx, oldLeader.ID, oldLeader.Name, "舊盟", 1))
	newID := must[int32](t)(clans.CreateClan(ctx, newLeader.ID, newLeader.Name, "新盟", 2))
	ok(t, clans.AddMember(ctx, oldID, "舊盟", member.ID, member.Name, 7))

	snapshot := func() (s string) {
		t.Helper()
		err := db.Pool.QueryRow(ctx, `SELECT concat_ws('/', (SELECT count(*) FROM clans), (SELECT count(*) FROM clan_members),
			(SELECT string_agg(concat_ws(':', clan_id, clan_name, clan_rank), ',' ORDER BY id) FROM characters))`).Scan(&s)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	merge := func() error { return clans.MergeClans(ctx, oldID, newID, "新盟", 8, newLeader.ID, 10) }
	for _, c := range []struct{ table, event string }{
		{"characters", "UPDATE"}, {"clan_members", "UPDATE"}, {"warehouse_items", "DELETE"}, {"clans", "DELETE"},
	} {
		before := snapshot()
		restore := failOn(t, db, c.table, c.event, "")
		err := merge()
		restore()
		if err == nil || snapshot() != before {
			t.Errorf("%s %s：err=%v 狀態改變", c.event, c.table, err)
		}
	}
	ok(t, merge())
	members := must[[]ClanMemberRow](t)(func() ([]ClanMemberRow, error) { _, m, err := clans.LoadAll(ctx); return m, err }())
	rows, _, _ := clans.LoadAll(ctx)
	if len(rows) != 1 || rows[0].ClanName != "新盟" {
		t.Fatalf("舊血盟應被刪除：%+v", rows)
	}
	rank := map[int32]int16{}
	for _, m := range members {
		rank[m.CharID] = m.Rank
	}
	if rank[member.ID] != 8 || rank[newLeader.ID] != 10 || rank[oldLeader.ID] != 8 {
		t.Fatalf("階級 %v", rank)
	}

	// 解除婚姻：只在對方仍與 partnerID 結婚時更動
	ok(t, chars.ClearPartner(ctx, member.ID, 999))
	_, err := db.Pool.Exec(ctx, `UPDATE characters SET partner_id = $2 WHERE id = $1`, member.ID, newLeader.ID)
	ok(t, err, chars.ClearPartner(ctx, member.ID, newLeader.ID))
	var partner int32
	ok(t, db.Pool.QueryRow(ctx, `SELECT partner_id FROM characters WHERE id = $1`, member.ID).Scan(&partner))
	if partner != 0 {
		t.Fatalf("婚姻應解除，partner=%d", partner)
	}
}

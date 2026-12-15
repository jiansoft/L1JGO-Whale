package persist

import "testing"

// 血盟的每個多步驟操作，任一步失敗都要整批回滾。
func TestClanOperationsRollBackOnAnyFailure(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	clans, chars := NewClanRepo(db), NewCharacterRepo(db)
	accounts := NewAccountRepo(db)
	must[*AccountRow](t)(accounts.Create(ctx, "acc", "pw-123456", "", ""))
	leader := &CharacterRow{AccountName: "acc", Name: "盟主", Level: 50, HP: 1, MaxHP: 1, MapID: 4}
	member := &CharacterRow{AccountName: "acc", Name: "盟員", Level: 50, HP: 1, MaxHP: 1, MapID: 4}
	ok(t, chars.Create(ctx, leader), chars.Create(ctx, member))

	snapshot := func() (s string) {
		t.Helper()
		err := db.Pool.QueryRow(ctx, `SELECT concat_ws('/', (SELECT count(*) FROM clans), (SELECT count(*) FROM clan_members),
			(SELECT string_agg(concat_ws(':', clan_id, clan_name, clan_rank), ',' ORDER BY id) FROM characters))`).Scan(&s)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	atomic := func(name, table, event string, op func() error) {
		t.Helper()
		before := snapshot()
		restore := failOn(t, db, table, event, "")
		err := op()
		restore()
		if err == nil || snapshot() != before {
			t.Errorf("%s（%s %s）：err=%v，狀態 %s → %s", name, event, table, err, before, snapshot())
		}
	}

	create := func() error { _, err := clans.CreateClan(ctx, leader.ID, leader.Name, "鯨盟", 1); return err }
	atomic("建立血盟", "clans", "INSERT", create)
	atomic("建立血盟", "warehouse_items", "DELETE", create)
	atomic("建立血盟", "clan_members", "INSERT", create)
	atomic("建立血盟", "characters", "UPDATE", create)
	id := must[int32](t)(clans.CreateClan(ctx, leader.ID, leader.Name, "鯨盟", 1))

	add := func() error { return clans.AddMember(ctx, id, "鯨盟", member.ID, member.Name, 7) }
	atomic("加入", "clan_members", "INSERT", add)
	atomic("加入", "characters", "UPDATE", add)
	ok(t, add())

	rank := func() error { return clans.UpdateMemberRank(ctx, id, member.ID, 9) }
	atomic("改階級", "clan_members", "UPDATE", rank)
	atomic("改階級", "characters", "UPDATE", rank)

	remove := func() error { return clans.RemoveMember(ctx, id, member.ID) }
	atomic("退盟", "clan_members", "DELETE", remove)
	atomic("退盟", "characters", "UPDATE", remove)

	dissolve := func() error { return clans.DissolveClan(ctx, id) }
	atomic("解散", "characters", "UPDATE", dissolve)
	atomic("解散", "clan_members", "DELETE", dissolve)
	atomic("解散", "warehouse_items", "DELETE", dissolve)
	atomic("解散", "clans", "DELETE", dissolve)
	atomic("小屋", "clans", "UPDATE", func() error { return clans.UpdateHasHouse(ctx, id, 1) })
	ok(t, clans.UpdateHasHouse(ctx, id, 262145), dissolve())
}

package persist

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// seedClan 建立一個血盟與它的盟主。
func seedClan(t *testing.T, db *DB, clanID int32, name string) {
	t.Helper()
	ctx := t.Context()
	must[*AccountRow](t)(NewAccountRepo(db).Create(ctx, name, "pw-123456", "", ""))
	leader := &CharacterRow{AccountName: name, Name: name + "主", Level: 1}
	ok(t, NewCharacterRepo(db).Create(ctx, leader))
	if _, err := db.Pool.Exec(ctx, `INSERT INTO clans (clan_id, clan_name, leader_id, leader_name) VALUES ($1, $2, $3, $4)`,
		clanID, name, leader.ID, leader.Name); err != nil {
		t.Fatal(err)
	}
}

func TestHouseForeclosure(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	houses, auctions := NewHouseRepo(db), NewAuctionRepo(db)
	const id = 262145
	now := time.Now()
	if due := must[[]HouseState](t)(houses.LoadTaxDue(ctx, now.AddDate(1, 0, 0))); len(due) != 0 {
		t.Fatalf("拍賣中的小屋不收稅：%d 間", len(due))
	}
	ok(t, auctions.DeleteAuction(ctx, id), houses.UpdateBasement(ctx, id, true), houses.UpdateTaxDeadline(ctx, id, now.Add(-time.Hour)))
	seedClan(t, db, 1, "甲盟")
	ok(t, NewClanRepo(db).UpdateHasHouse(ctx, 1, id))
	due := must[[]HouseState](t)(houses.LoadTaxDue(ctx, now))
	if len(due) != 1 || due[0].HouseID != id {
		t.Fatalf("到期小屋：%+v", due)
	}

	entry := &AuctionEntry{HouseID: id, HouseName: due[0].HouseName, Location: due[0].Location, Price: 100_000, Deadline: now.Add(time.Hour)}
	next := now.Add(240 * time.Hour)
	owner := func() (house int32) {
		if err := db.Pool.QueryRow(ctx, `SELECT has_house FROM clans WHERE clan_id = 1`).Scan(&house); err != nil {
			t.Fatal(err)
		}
		return house
	}
	for table, event := range map[string]string{"auction_board": "INSERT", "houses": "UPDATE", "clans": "UPDATE"} {
		restore := failOn(t, db, table, event, "true")
		if houses.Foreclose(ctx, entry, next) == nil {
			t.Errorf("%s 寫入失敗要回錯誤", table)
		}
		restore()
		if owner() != id || len(must[[]HouseState](t)(houses.LoadTaxDue(ctx, now))) != 1 {
			t.Fatalf("%s 寫入失敗時整筆要回滾", table)
		}
	}
	ok(t, houses.Foreclose(ctx, entry, next))
	if owner() != 0 || len(must[[]HouseState](t)(houses.LoadTaxDue(ctx, now))) != 0 {
		t.Fatal("收回後不再有屋主，也不再欠稅")
	}
	for _, h := range must[[]HouseState](t)(houses.LoadAll(ctx)) {
		if h.HouseID == id && (h.IsPurchaseBasement || h.TaxDeadline.Before(now)) {
			t.Fatalf("地下室與稅期要重設：%+v", h)
		}
	}
}

func TestClanMatchingRepo(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	repo := NewClanMatchingRepo(db)
	seedClan(t, db, 1, "甲盟")
	seedClan(t, db, 2, "乙盟")
	apply := func(clanID, charID int32) *ClanApply {
		return &ClanApply{PCName: "申請者", PCObjID: charID, ClanName: "甲盟", ClanID: clanID}
	}
	ok(t, repo.SaveListing(ctx, &ClanListing{ClanName: "甲盟", Text: "舊", Type: 1}),
		repo.SaveListing(ctx, &ClanListing{ClanName: "甲盟", Text: "新", Type: 2}),
		repo.SaveListing(ctx, &ClanListing{ClanName: "已解散"}),
		repo.SaveApply(ctx, apply(1, 10)), repo.SaveApply(ctx, apply(1, 10)), repo.SaveApply(ctx, apply(1, 11)),
		repo.SaveApply(ctx, apply(2, 10)), repo.SaveApply(ctx, apply(9, 10)))
	count := func() (listings, applies int) {
		l, a, err := repo.LoadAll(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(l), len(a)
	}
	if l, a := count(); l != 1 || a != 3 {
		t.Fatalf("重複與已解散血盟的資料不載入：登錄 %d 申請 %d", l, a)
	}
	for _, tt := range []struct {
		name           string
		clanID, charID int32
		left           int
	}{{"沒有條件時不可全刪", 0, 0, 3}, {"單筆", 1, 11, 2}, {"角色的全部申請", 0, 10, 0}} {
		ok(t, repo.DeleteApplies(ctx, tt.clanID, tt.charID))
		if _, a := count(); a != tt.left {
			t.Errorf("%s：剩 %d 筆，預期 %d", tt.name, a, tt.left)
		}
	}
	ok(t, repo.SaveApply(ctx, apply(1, 10)), repo.SaveApply(ctx, apply(2, 10)), repo.DeleteApplies(ctx, 1, 0), repo.DeleteListing(ctx, "甲盟"))
	if l, a := count(); l != 0 || a != 1 {
		t.Fatalf("刪除後：登錄 %d 申請 %d", l, a)
	}
	if _, err := db.Pool.Exec(ctx, `ALTER TABLE clan_matching_apclist RENAME TO moved`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.LoadAll(ctx); err == nil {
		t.Fatal("申請表讀取失敗要回錯誤")
	}
}

// 升級前累積的過期稅期要延後，重複申請只留一筆，否則一升級屋主就失去小屋。
func TestMigrationExtendsOverdueHouseTax(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	conn := stdlib.OpenDBFromPool(db.Pool)
	defer conn.Close()
	ok(t, goose.DownToContext(ctx, conn, "migrations", 34))
	if _, err := db.Pool.Exec(ctx, `UPDATE houses SET tax_deadline = NOW() - INTERVAL '90 days' WHERE house_id = 262145`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO clan_matching_apclist (pc_name, pc_objid, clan_name, clan_id) VALUES ('甲', 1, '乙', 2), ('甲', 1, '乙', 2)`); err != nil {
		t.Fatal(err)
	}
	ok(t, RunMigrations(ctx, db.Pool))
	states := must[[]HouseState](t)(NewHouseRepo(db).LoadAll(ctx))
	if left := time.Until(states[0].TaxDeadline); left < 9*24*time.Hour {
		t.Fatalf("過期的小屋升級後要有 10 天，剩 %v", left)
	}
	if left := time.Until(states[1].TaxDeadline); left < 29*24*time.Hour {
		t.Fatalf("還沒到期的小屋期限不變，剩 %v", left)
	}
	var applies int
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM clan_matching_apclist`).Scan(&applies); err != nil || applies != 1 {
		t.Fatalf("重複申請要合併，剩 %d err=%v", applies, err)
	}
}

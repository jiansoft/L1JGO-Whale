package persist

import (
	"testing"
	"time"
)

func TestTownRepo(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	towns, chars := NewTownRepo(db), NewCharacterRepo(db)
	must[*AccountRow](t)(NewAccountRepo(db).Create(ctx, "town", "pw-123456", "", ""))
	ids := map[string]int32{}
	killedAt := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	for _, c := range []CharacterRow{
		{Name: "甲", HomeTownID: 6, Contribution: 100, HellTime: 30, LastPK: &killedAt},
		{Name: "乙", HomeTownID: 6, Contribution: 300, TownPay: 5},
		{Name: "丙", HomeTownID: -1, Contribution: 9},
		{Name: "丁", HomeTownID: 7},
	} {
		c.AccountName, c.Level = "town", 10
		ok(t, chars.Create(ctx, &c), chars.SaveCharacter(ctx, &c))
		ids[c.Name] = c.ID
	}
	load := func(name string) *CharacterRow { return must[*CharacterRow](t)(chars.LoadByName(ctx, name)) }
	if c := load("甲"); c.HomeTownID != 6 || c.Contribution != 100 || c.HellTime != 30 {
		t.Fatalf("居民資料要存檔：%+v", c)
	} else if c.LastPK == nil || !c.LastPK.Equal(killedAt) || c.LastElfPK != nil {
		t.Fatalf("通緝要存檔：%v %v", c.LastPK, c.LastElfPK)
	}
	if list := must[[]CharacterRow](t)(chars.LoadByAccount(ctx, "town")); len(list) != 4 || list[1].TownPay != 5 || list[0].LastPK == nil || list[1].LastPK != nil {
		t.Fatalf("角色列表：%+v", list)
	}

	ok(t, towns.AddSales(ctx, 6, 10_000, 500, 200), towns.StartDay(ctx), towns.AddSales(ctx, 6, 70, 0, 4))
	var today, yesterday, tax, fix int64
	ledger := func() {
		if err := db.Pool.QueryRow(ctx, `SELECT sales_money, sales_money_yesterday, town_tax, town_fix_tax FROM towns WHERE town_id = 6`).
			Scan(&today, &yesterday, &tax, &fix); err != nil {
			t.Fatal(err)
		}
	}
	if ledger(); today != 70 || yesterday != 10_000 || tax != 500 || fix != 500 { // 初始固定稅 296
		t.Fatalf("帳目 %d %d %d %d", today, yesterday, tax, fix)
	}

	// 甲在線上，貢獻度比資料庫新：甲 700 + 乙 300，每點 0.5
	online := []TownResident{{CharID: ids["甲"], HomeTownID: 6, Contribution: 700}, {CharID: ids["丁"], HomeTownID: 7}}
	for table, event := range map[string]string{"characters": "UPDATE", "towns": "UPDATE"} {
		restore := failOn(t, db, table, event, "true")
		if _, err := towns.SettleMonth(ctx, online); err == nil {
			t.Errorf("%s 寫入失敗要回錯誤", table)
		}
		restore()
	}
	if c := load("甲"); c.Contribution != 100 {
		t.Fatal("失敗時整筆要回滾")
	}
	pays := must[map[int32]int32](t)(towns.SettleMonth(ctx, online))
	if len(pays) != 2 || pays[ids["甲"]] != 350 || pays[ids["丁"]] != 0 {
		t.Fatalf("福利金 %v", pays)
	}
	if c := load("乙"); c.TownPay != 150 || c.Contribution != 0 || c.HomeTownID != 6 {
		t.Fatalf("離線居民也要分到：%+v", c)
	}
	if c := load("丙"); c.HomeTownID != 0 || c.Contribution != 0 {
		t.Fatalf("退出的居民下個月恢復自由：%+v", c)
	}
	rows := must[[]TownRow](t)(towns.LoadAll(ctx))
	if len(rows) != 10 || rows[5].LeaderName != "甲" || rows[5].LeaderID != ids["甲"] || rows[6].LeaderName != "丁" || rows[0].LeaderID != 0 {
		t.Fatalf("村長：%+v", rows)
	}
	if ledger(); today != 0 || yesterday != 70 || tax != 0 || fix != 0 {
		t.Fatalf("結算後帳目 %d %d %d %d", today, yesterday, tax, fix)
	}
}

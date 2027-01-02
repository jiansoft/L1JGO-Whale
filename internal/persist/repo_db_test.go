package persist

// 需要資料庫：設定 L1JGO_TEST_DSN 才執行。
// 每次在獨立 schema 跑正式 migrations，不碰既有資料。

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const testSchema = "persist_test"

func withSearchPath(dsn, schema string) string {
	switch {
	case !strings.Contains(dsn, "://"):
		return dsn + " search_path=" + schema
	case strings.Contains(dsn, "?"):
		return dsn + "&search_path=" + schema
	default:
		return dsn + "?search_path=" + schema
	}
}

func testDB(t *testing.T) *DB {
	t.Helper()
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("未設定 L1JGO_TEST_DSN")
	}
	ctx := t.Context()
	db, err := NewDB(ctx, config.DatabaseConfig{DSN: withSearchPath(dsn, testSchema), MaxOpenConns: 4}, zap.NewNop())
	if err != nil {
		t.Fatal("連線失敗") // 不印出 err，避免帶出 DSN
	}
	exec := func(sql string) {
		if _, err := db.Pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DROP SCHEMA IF EXISTS ` + testSchema + ` CASCADE`)
	exec(`CREATE SCHEMA ` + testSchema)
	t.Cleanup(func() {
		exec(`DROP SCHEMA IF EXISTS ` + testSchema + ` CASCADE`)
		db.Close()
	})
	if err := RunMigrations(ctx, db.Pool); err != nil {
		t.Fatal(err)
	}
	return db
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func ok(t *testing.T, errs ...error) {
	t.Helper()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("第 %d 個操作: %v", i+1, err)
		}
	}
}

func TestNewDBErrors(t *testing.T) {
	for _, dsn := range []string{"://bad", "postgres://nobody:x@127.0.0.1:1/none?connect_timeout=1"} {
		if _, err := NewDB(t.Context(), config.DatabaseConfig{DSN: dsn, MaxOpenConns: 1}, zap.NewNop()); err == nil {
			t.Error("應連線失敗")
		}
	}
}

func TestRepositories(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()

	accounts := NewAccountRepo(db)
	acc := must[*AccountRow](t)(accounts.Create(ctx, "tester", "pw-123456", "127.0.0.1", "local"))
	if !accounts.ValidatePassword(acc.PasswordHash, "pw-123456") || accounts.ValidatePassword(acc.PasswordHash, "wrong") {
		t.Fatal("密碼驗證錯誤")
	}
	if !must[bool](t)(accounts.MarkOnline(ctx, "tester", "10.0.0.1")) || must[bool](t)(accounts.MarkOnline(ctx, "tester", "10.0.0.2")) {
		t.Fatal("只有第一次可以標記上線")
	}
	ok(t, accounts.UpdateWarehousePassword(ctx, "tester", 1234))
	loaded := must[*AccountRow](t)(accounts.Load(ctx, "tester"))
	if !loaded.Online || loaded.WarehousePassword != 1234 || loaded.IP != "10.0.0.1" {
		t.Fatalf("帳號=%+v", loaded)
	}
	for _, want := range []bool{true, true, false} {
		if got := must[bool](t)(accounts.AddCharacterSlot(ctx, "tester", 2)); got != want {
			t.Fatalf("增加角色欄位=%v，預期 %v", got, want)
		}
	}
	if missing, err := accounts.Load(ctx, "nobody"); missing != nil || err != nil {
		t.Fatalf("不存在的帳號應回傳 nil err=%v", err)
	}
	if _, err := accounts.Create(ctx, "tester", "x", "", ""); err == nil {
		t.Fatal("重複帳號應失敗")
	}
	if _, err := accounts.Create(ctx, "long", strings.Repeat("x", 100), "", ""); err == nil {
		t.Fatal("超過 bcrypt 上限的密碼應失敗")
	}

	chars := NewCharacterRepo(db)
	hero := &CharacterRow{AccountName: "tester", Name: "勇者", Level: 10, HP: 100, MaxHP: 100, X: 1, Y: 2, MapID: 4, InitialStats: []int16{18, 12, 14, 9, 12, 10}}
	other := &CharacterRow{AccountName: "tester", Name: "路人", Level: 1}
	ok(t, chars.Create(ctx, hero), chars.Create(ctx, other))
	if !must[bool](t)(chars.NameExists(ctx, "勇者")) || must[int](t)(chars.CountByAccount(ctx, "tester")) != 2 {
		t.Fatal("角色查詢錯誤")
	}
	if got := must[*CharacterRow](t)(chars.LoadByName(ctx, "勇者")); !slices.Equal(got.InitialStats, hero.InitialStats) {
		t.Fatalf("創角能力=%v", got.InitialStats)
	}
	hero.Level, hero.Exp, hero.Title, hero.ExpRes = 11, 5000, "稱號", 1
	hero.InitialStats = []int16{16, 12, 16, 9, 12, 10}
	ok(t, chars.SaveCharacter(ctx, hero), chars.SavePosition(ctx, "勇者", 30, 40, 4, 2))
	got := must[*CharacterRow](t)(chars.LoadByName(ctx, "勇者"))
	if got.Level != 11 || got.Exp != 5000 || got.Title != "稱號" || got.X != 30 || got.ExpRes != 1 || !slices.Equal(got.InitialStats, hero.InitialStats) {
		t.Fatalf("角色=%+v", got)
	}
	for _, want := range []bool{true, false} { // 只動指定的角色
		ok(t, chars.SetOnline(ctx, hero.ID, want))
		var me, others bool
		ok(t, db.Pool.QueryRow(ctx, `SELECT bool_or(online_status AND id = $1), bool_or(online_status AND id <> $1) FROM characters`, hero.ID).Scan(&me, &others))
		if me != want || others {
			t.Fatalf("角色上線=%v 別人=%v，預期 %v", me, others, want)
		}
	}
	if list := must[[]CharacterRow](t)(chars.LoadByAccount(ctx, "tester")); len(list) != 2 || list[0].ID != hero.ID || !slices.Equal(list[0].InitialStats, hero.InitialStats) || len(list[1].InitialStats) != 0 {
		t.Fatalf("帳號角色=%d", len(list))
	}

	marks := []BookmarkRow{{ID: 1, Name: "家", X: 2, Y: 3, MapID: 4}}
	ok(t, chars.SaveBookmarks(ctx, "勇者", marks), chars.SaveKnownSpells(ctx, "勇者", []int32{1, 4}),
		chars.SaveCharConfig(ctx, hero.ID, []byte{9, 8}), chars.SaveMapTimes(ctx, "勇者", map[int]int{2: 60}))
	if !slices.Equal(must[[]BookmarkRow](t)(chars.LoadBookmarks(ctx, "勇者")), marks) ||
		!slices.Equal(must[[]int32](t)(chars.LoadKnownSpells(ctx, "勇者")), []int32{1, 4}) ||
		!slices.Equal(must[[]byte](t)(chars.LoadCharConfig(ctx, hero.ID)), []byte{9, 8}) ||
		must[map[int]int](t)(chars.LoadMapTimes(ctx, "勇者"))[2] != 60 {
		t.Fatal("角色附屬資料讀寫不一致")
	}
	ok(t, chars.ResetAllMapTimes(ctx), chars.SaveKnownSpells(ctx, "勇者", nil))
	if len(must[map[int]int](t)(chars.LoadMapTimes(ctx, "勇者"))) != 0 || len(must[[]int32](t)(chars.LoadKnownSpells(ctx, "勇者"))) != 0 {
		t.Fatal("重置後應為空")
	}
	// 不存在的角色一律回傳空值
	if c, err := chars.LoadByName(ctx, "無"); c != nil || err != nil {
		t.Fatal("LoadByName")
	}
	if v, err := chars.LoadBookmarks(ctx, "無"); v != nil || err != nil {
		t.Fatal("LoadBookmarks")
	}
	if v, err := chars.LoadKnownSpells(ctx, "無"); v != nil || err != nil {
		t.Fatal("LoadKnownSpells")
	}
	if v, err := chars.LoadCharConfig(ctx, -1); v != nil || err != nil {
		t.Fatal("LoadCharConfig")
	}
	if v, err := chars.LoadMapTimes(ctx, "無"); v != nil || err != nil {
		t.Fatal("LoadMapTimes")
	}

	items := NewItemRepo(db)
	ok(t, items.AddNewItems(ctx, hero.ID, []NewItem{{ItemID: 40308, Count: 100}, {ItemID: 1, Count: 1, EnchantLvl: 3, ChargeCount: 2}}))
	inv := world.NewInventory()
	equip := &world.Equipment{}
	sword := inv.AddItemWithID(600_000_001, 1, 1, "劍", 0, 0, false, 1)
	sword.Equipped, sword.EnchantLvl, sword.InnDueTime, sword.LastUsedAt = true, 7, 1_700_000_000, 1_700_000_100
	equip.Set(world.SlotWeapon, sword)
	inv.AddItemWithID(600_000_002, 40308, 500, "金幣", 0, 0, true, 1)
	ok(t, items.SaveInventory(ctx, hero.ID, inv, equip))
	rows := must[[]ItemRow](t)(items.LoadByCharID(ctx, hero.ID))
	if len(rows) != 2 || must[int32](t)(items.MaxObjID(ctx)) != 600_000_002 {
		t.Fatalf("道具=%+v", rows)
	}
	for _, r := range rows {
		if r.ItemID == 1 && (r.EquipSlot != int16(world.SlotWeapon) || r.EnchantLvl != 7 || r.InnDueTime != 1_700_000_000 || r.LastUsedAt != 1_700_000_100) {
			t.Fatalf("武器=%+v", r)
		}
	}

	pets := NewPetRepo(db)
	pet := &PetRow{ItemObjID: 600_000_001, ObjID: 1, NpcID: 45034, Name: "狼", Level: 5, HP: 10, MaxHP: 20}
	ok(t, pets.Save(ctx, pet))
	pet.Level = 6
	ok(t, pets.Save(ctx, pet))
	if must[*PetRow](t)(pets.LoadByItemObjID(ctx, pet.ItemObjID)).Level != 6 {
		t.Fatal("寵物應更新而非新增")
	}
	ok(t, pets.Delete(ctx, pet.ItemObjID))
	if _, err := pets.LoadByItemObjID(ctx, pet.ItemObjID); err == nil {
		t.Fatal("刪除後應查不到")
	}

	quests := NewQuestRepo(db)
	ok(t, quests.SetStep(ctx, hero.ID, 1, 2), quests.SetStep(ctx, hero.ID, 1, 3), quests.SetCompleted(ctx, hero.ID, 2), quests.SetCompleted(ctx, hero.ID, 2))
	if q := must[map[int32]int32](t)(quests.LoadAll(ctx, hero.ID)); q[1] != 3 || q[2] != 255 {
		t.Fatalf("任務=%v", q)
	}
	ok(t, quests.DeleteQuest(ctx, hero.ID, 1))
	if len(must[map[int32]int32](t)(quests.LoadAll(ctx, hero.ID))) != 1 {
		t.Fatal("任務未刪除")
	}

	buffs := NewBuffRepo(db)
	ok(t, buffs.SaveBuffs(ctx, hero.ID, []BuffRow{{SkillID: 43, RemainingTime: 100, DeltaStr: 2, SetMoveSpeed: 1}, {SkillID: 67, PolyID: 5}}))
	if b := must[[]BuffRow](t)(buffs.LoadByCharID(ctx, hero.ID)); len(b) != 2 {
		t.Fatalf("buff=%+v", b)
	}
	if _, err := db.Pool.Exec(ctx, `ALTER TABLE character_buffs ADD CONSTRAINT refuse CHECK (skill_id <> 9)`); err != nil {
		t.Fatal(err)
	}
	if err := buffs.SaveBuffs(ctx, hero.ID, []BuffRow{{SkillID: 1}, {SkillID: 9}}); err == nil {
		t.Fatal("有一項寫不進去時應整批失敗")
	}
	if len(must[[]BuffRow](t)(buffs.LoadByCharID(ctx, hero.ID))) != 2 {
		t.Fatal("失敗時不可刪掉原本的 buff")
	}

	buddies := NewBuddyRepo(db)
	ok(t, buddies.Add(ctx, hero.ID, other.ID, "Friend"), buddies.Add(ctx, hero.ID, other.ID, "Friend"))
	if b := must[[]BuddyRow](t)(buddies.LoadByCharID(ctx, hero.ID)); len(b) != 1 || b[0].BuddyName != "Friend" {
		t.Fatalf("好友=%+v", b)
	}
	ok(t, buddies.Remove(ctx, hero.ID, "friend"))

	excludes := NewExcludeRepo(db)
	ok(t, excludes.Add(ctx, hero.ID, "Spam"), excludes.Add(ctx, hero.ID, "Spam"))
	if e := must[[]string](t)(excludes.LoadByCharID(ctx, hero.ID)); len(e) != 1 {
		t.Fatalf("拒絕名單=%v", e)
	}
	ok(t, excludes.Remove(ctx, hero.ID, "spam"))
	if len(must[[]string](t)(excludes.LoadByCharID(ctx, hero.ID))) != 0 || len(must[[]BuddyRow](t)(buddies.LoadByCharID(ctx, hero.ID))) != 0 {
		t.Fatal("移除應不分大小寫")
	}

	testClans(t, ctx, db, hero, other)
	testSocial(t, ctx, db)
	testHousing(t, ctx, db, hero)
	testWarehouse(t, ctx, db)
	testWAL(t, ctx, db, hero, other)

	// 刪除角色：等待的 7 天內仍佔欄位、可以取消；期滿連同血盟名單一起刪
	clans := NewClanRepo(db)
	clanID := must[int32](t)(clans.CreateClan(ctx, hero.ID, "勇者", "刪角血盟", 0))
	ok(t, clans.AddMember(ctx, clanID, "刪角血盟", other.ID, "路人", 1))
	expire := func(name string) {
		t.Helper()
		if _, err := db.Pool.Exec(ctx, `UPDATE characters SET deleted_at = NOW() - INTERVAL '1 day' WHERE name = $1`, name); err != nil {
			t.Fatal(err)
		}
	}
	pending := func() (n int) {
		t.Helper()
		for _, c := range must[[]CharacterRow](t)(chars.LoadByAccount(ctx, "tester")) {
			if c.DeletedAt != nil {
				n++
			}
		}
		return n
	}
	ok(t, chars.ScheduleDeletion(ctx, other.ID, true))
	if pending() != 1 || must[int](t)(chars.CountByAccount(ctx, "tester")) != 2 {
		t.Fatal("等待刪除的角色仍在清單上、仍佔欄位")
	}
	if gone := must[[]int32](t)(chars.CleanExpiredDeletions(ctx, "tester")); len(gone) != 0 {
		t.Fatal("七天內不可清除")
	}
	ok(t, chars.ScheduleDeletion(ctx, other.ID, false))
	if pending() != 0 {
		t.Fatal("取消後應恢復成一般角色")
	}
	expire("路人")
	expire("勇者") // 盟主刪不掉，不可拖累同帳號的其他角色
	if gone := must[[]int32](t)(chars.CleanExpiredDeletions(ctx, "tester")); len(gone) != 1 || gone[0] != other.ID {
		t.Fatalf("到期應清除盟員，盟主保留 %v", gone)
	}
	if _, members, err := clans.LoadAll(ctx); err != nil || len(members) != 1 || members[0].CharID != hero.ID {
		t.Fatalf("血盟名單應只剩盟主 %+v %v", members, err)
	}
	ok(t, clans.DissolveClan(ctx, clanID))
	if gone := must[[]int32](t)(chars.Delete(ctx, hero.ID)); len(gone) != 1 {
		t.Fatal("解散血盟後應能刪除")
	}
	if must[bool](t)(chars.NameExists(ctx, "勇者")) {
		t.Fatal("硬刪除後不應存在")
	}
}

func testClans(t *testing.T, ctx context.Context, db *DB, leader, member *CharacterRow) {
	t.Helper()
	clans := NewClanRepo(db)
	id := must[int32](t)(clans.CreateClan(ctx, leader.ID, leader.Name, "鯨盟", 1))
	if _, err := clans.CreateClan(ctx, leader.ID, leader.Name, "鯨盟", 1); err == nil {
		t.Fatal("重複血盟名稱應失敗")
	}
	ok(t, clans.AddMember(ctx, id, "鯨盟", member.ID, member.Name, 7),
		clans.UpdateAnnouncement(ctx, id, []byte("公告")), clans.UpdateMemberNotes(ctx, id, member.ID, []byte("備註")),
		clans.UpdateMemberRank(ctx, id, member.ID, 9), clans.UpdateEmblemID(ctx, id, 55), clans.UpdateEmblemStatus(ctx, id, 0), clans.UpdateHasCastle(ctx, id, 4))
	if err := clans.AddMember(ctx, id, "鯨盟", member.ID, member.Name, 7); err == nil {
		t.Fatal("重複成員應失敗")
	}
	list, members, err := clans.LoadAll(ctx)
	ok(t, err)
	if len(list) != 1 || list[0].EmblemID != 55 || list[0].EmblemStatus != 0 || list[0].HasCastle != 4 || string(list[0].Announcement) != "公告" || len(members) != 2 {
		t.Fatalf("血盟=%+v 成員=%+v", list, members)
	}
	charID, clanID, name, rank, err := clans.LoadOfflineCharClan(ctx, member.Name)
	ok(t, err)
	if charID != member.ID || clanID != id || name != "鯨盟" || rank != 9 {
		t.Fatalf("離線成員 %d %d %s %d", charID, clanID, name, rank)
	}
	if _, _, _, _, err := clans.LoadOfflineCharClan(ctx, "無"); err == nil {
		t.Fatal("不存在的角色應回報錯誤")
	}
	if must[int32](t)(clans.MaxEmblemID(ctx)) != 55 {
		t.Fatal("盟徽編號錯誤")
	}
	ok(t, clans.RemoveMember(ctx, id, member.ID), clans.DissolveClan(ctx, id))
	list, members, err = clans.LoadAll(ctx)
	ok(t, err)
	if len(list) != 0 || len(members) != 0 {
		t.Fatal("解散後應清空")
	}
}

func testSocial(t *testing.T, ctx context.Context, db *DB) {
	t.Helper()
	board := NewBoardRepo(db)
	first := must[int32](t)(board.Write(ctx, "甲", "2026/01/01", "一", "內容"))
	second := must[int32](t)(board.Write(ctx, "乙", "2026/01/02", "二", "內容"))
	if page := must[[]BoardPost](t)(board.ListPage(ctx, 0, 10)); len(page) != 2 || page[0].ID != second {
		t.Fatalf("公告欄=%+v", page)
	}
	if page := must[[]BoardPost](t)(board.ListPage(ctx, first, 10)); len(page) != 1 {
		t.Fatalf("分頁=%+v", page)
	}
	if must[*BoardPost](t)(board.GetByID(ctx, first)).Content != "內容" {
		t.Fatal("內容錯誤")
	}
	ok(t, board.Delete(ctx, first))
	if p, err := board.GetByID(ctx, first); p != nil || err != nil {
		t.Fatal("刪除後應回傳 nil")
	}

	mail := NewMailRepo(db)
	id := must[int32](t)(mail.Write(ctx, &MailRow{Type: 1, Sender: "甲", Receiver: "乙", Date: time.Now(), InboxID: 7, Subject: []byte("s"), Content: []byte("c")}))
	ok(t, mail.SetReadStatus(ctx, id), mail.SetType(ctx, id, 2))
	if m := must[*MailRow](t)(mail.GetByID(ctx, id)); m.ReadStatus != 1 || m.Type != 2 {
		t.Fatalf("信件=%+v", m)
	}
	if len(must[[]MailRow](t)(mail.LoadByInbox(ctx, 7, 2))) != 1 || must[int](t)(mail.CountByInbox(ctx, 7, 2)) != 1 {
		t.Fatal("信箱查詢錯誤")
	}
	ok(t, mail.Delete(ctx, id))
	if m, err := mail.GetByID(ctx, id); m != nil || err != nil {
		t.Fatal("刪除後應回傳 nil")
	}

	race := NewRaceRepo(db)
	ok(t, race.Start(ctx, 1), race.Start(ctx, 1), race.Finish(ctx, 1, 3, 250))
	if r := must[[]RaceRound](t)(race.LoadAll(ctx)); len(r) != 1 || !r[0].Finished || r[0].Winner != 3 || r[0].Payout != 250 {
		t.Fatalf("賽事=%+v", r)
	}
}

func testHousing(t *testing.T, ctx context.Context, db *DB, hero *CharacterRow) {
	t.Helper()
	houses := NewHouseRepo(db)
	all := must[[]HouseState](t)(houses.LoadAll(ctx))
	if len(all) > 0 {
		h := all[0].HouseID
		ok(t, houses.UpdateBasement(ctx, h, true), houses.UpdateName(ctx, h, "新家"),
			houses.UpdateTaxDeadline(ctx, h, time.Now()), houses.SyncKeeperID(ctx, h, 99))
		if after := must[[]HouseState](t)(houses.LoadAll(ctx)); after[0].HouseName != "新家" || !after[0].IsPurchaseBasement || after[0].KeeperID != 99 {
			t.Fatalf("小屋=%+v", after[0])
		}
	}

	castles := NewCastleRepo(db)
	list := must[[]CastleState](t)(castles.LoadAll(ctx))
	if len(list) == 0 {
		t.Fatal("migration 應建立城堡")
	}
	c := list[0].CastleID
	ok(t, castles.UpdateTaxRate(ctx, c, 30), castles.UpdatePublicMoney(ctx, c, 500), castles.UpdateWarTime(ctx, c, time.Now()))
	if after := must[[]CastleState](t)(castles.LoadAll(ctx)); after[0].TaxRate != 30 || after[0].PublicMoney != 500 {
		t.Fatalf("城堡=%+v", after[0])
	}
	ok(t, castles.ResetForWar(ctx, c))

	auctions := NewAuctionRepo(db)
	ok(t, auctions.DeleteAuction(ctx, 262145)) // migration 已放了這筆，先移除才能測新增
	entry := &AuctionEntry{HouseID: 262145, HouseName: "屋", Deadline: time.Now(), Price: 100}
	ok(t, auctions.InsertAuction(ctx, entry), auctions.InsertAuction(ctx, entry),
		auctions.UpdateBid(ctx, entry.HouseID, 200, hero.Name, hero.ID), auctions.UpdateDeadline(ctx, entry.HouseID, time.Now()))
	mine := func() *AuctionEntry {
		for _, a := range must[[]AuctionEntry](t)(auctions.LoadAll(ctx)) {
			if a.HouseID == entry.HouseID {
				return &a
			}
		}
		return nil
	}
	if a := mine(); a == nil || a.Price != 200 || a.BidderID != hero.ID {
		t.Fatalf("拍賣=%+v", a)
	}
	t.Run("離線退款", func(t *testing.T) {
		if err := auctions.RefundOfflineGold(ctx, hero.ID, 1); err != nil {
			t.Fatal(err)
		}
	})
	ok(t, auctions.DeleteAuction(ctx, entry.HouseID))
	if mine() != nil {
		t.Fatal("拍賣未刪除")
	}

	inn := NewInnRepo(db)
	ok(t, inn.EnsureRooms(ctx, 70012), inn.EnsureRooms(ctx, 70012))
	rooms := must[[]*InnRoom](t)(inn.LoadAll(ctx))
	if len(rooms) != 16 {
		t.Fatalf("房間數=%d", len(rooms))
	}
	rooms[0].LodgerID, rooms[0].Hall, rooms[0].DueTime = hero.ID, true, time.Now()
	ok(t, inn.UpdateRoom(ctx, rooms[0]))
}

func testWarehouse(t *testing.T, ctx context.Context, db *DB) {
	t.Helper()
	wh := NewWarehouseRepo(db)
	id := store(t, wh, WarehouseItem{AccountName: "tester", CharName: "勇者", WhType: 3, ItemID: 40308, Count: 10, Bless: 1})
	add := func(n int32) error {
		return wh.Move(ctx, &WarehouseVisit{Moves: []WarehouseMove{{RowID: id, Delta: n}}, Snap: nobody})
	}
	ok(t, add(5))
	if list := must[[]WarehouseItem](t)(wh.Load(ctx, "tester", 3)); len(list) != 1 || list[0].Count != 15 {
		t.Fatalf("倉庫=%+v", list)
	}
	if len(must[[]WarehouseItem](t)(wh.LoadByCharName(ctx, "勇者", 3))) != 1 {
		t.Fatal("依角色查詢錯誤")
	}
	ok(t, add(-5))
	if list := must[[]WarehouseItem](t)(wh.Load(ctx, "tester", 3)); len(list) != 1 || list[0].Count != 10 {
		t.Fatalf("領走一部分後倉庫=%+v", list)
	}
	ok(t, add(-10))
	if list := must[[]WarehouseItem](t)(wh.Load(ctx, "tester", 3)); len(list) != 0 {
		t.Fatalf("領完要刪除：%+v", list)
	}
	if err := add(-1); err == nil {
		t.Fatal("已刪除的道具不可再領")
	}
}

func testWAL(t *testing.T, ctx context.Context, db *DB, from, to *CharacterRow) {
	t.Helper()
	wal := NewWALRepo(db)
	items := NewItemRepo(db)
	if _, err := db.Pool.Exec(ctx, `DELETE FROM character_items`); err != nil {
		t.Fatal(err)
	}
	inv := world.NewInventory()
	inv.AddItemWithID(600_000_010, 40308, 100, "金幣", 0, 0, true, 1)
	inv.AddItemWithID(600_000_011, 40010, 3, "藥水", 0, 0, true, 1)
	inv.AddItemWithID(600_000_012, 1, 1, "劍", 0, 0, false, 1)
	ok(t, items.SaveInventory(ctx, from.ID, inv, &world.Equipment{}))

	ok(t, wal.WriteWAL(ctx, []WALEntry{
		{TxType: "trade", FromChar: from.ID, ToChar: to.ID, GoldAmount: 100},         // 金幣全部轉出
		{TxType: "trade", FromChar: from.ID, ToChar: to.ID, ItemID: 40010, Count: 1}, // 堆疊部分轉出（對方沒有）
		{TxType: "trade", FromChar: from.ID, ToChar: to.ID, ItemID: 40010, Count: 1}, // 併入既有堆疊
		{TxType: "trade", FromChar: from.ID, ToChar: to.ID, ItemID: 600_000_012},     // 單件依 obj_id 轉移
	}))
	if n := must[int](t)(wal.RecoverWAL(ctx)); n != 4 {
		t.Fatalf("重播=%d", n)
	}
	total := map[int32]int32{}
	for _, r := range must[[]ItemRow](t)(items.LoadByCharID(ctx, to.ID)) {
		total[r.ItemID] += r.Count
	}
	if total[40308] != 100 || total[40010] != 2 || total[1] != 1 {
		t.Fatalf("收方=%v", total)
	}
	left := must[[]ItemRow](t)(items.LoadByCharID(ctx, from.ID))
	if len(left) != 1 || left[0].ItemID != 40010 || left[0].Count != 1 {
		t.Fatalf("付方剩餘=%+v", left)
	}
	if n := must[int](t)(wal.RecoverWAL(ctx)); n != 0 {
		t.Fatal("已處理的紀錄不可重播")
	}
	ok(t, wal.WriteWAL(ctx, []WALEntry{{TxType: "shop"}}), wal.MarkProcessed(ctx))
	if n := must[int](t)(wal.RecoverWAL(ctx)); n != 0 {
		t.Fatal("MarkProcessed 後不應重播")
	}
}

// 封鎖的帳號不能標記上線；已在線上的會出現在待斷線名單。
func TestBannedAccounts(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	accounts := NewAccountRepo(db)
	must[*AccountRow](t)(accounts.Create(ctx, "bad", "pw-123456", "", ""))
	ok(t, accounts.SetBanned(ctx, "bad", true))
	if must[bool](t)(accounts.MarkOnline(ctx, "bad", "")) {
		t.Fatal("封鎖的帳號不可上線")
	}
	ok(t, accounts.SetOnline(ctx, "bad", true))
	if got := must[[]string](t)(accounts.BannedOnline(ctx)); len(got) != 1 || got[0] != "bad" {
		t.Fatalf("待斷線名單 %v", got)
	}
	ok(t, accounts.SetBanned(ctx, "bad", false))
	if got := must[[]string](t)(accounts.BannedOnline(ctx)); len(got) != 0 {
		t.Fatalf("解除後的名單 %v", got)
	}
}

// 分兩段升級的結果要停在指定版本，之後能繼續升到最新。
func TestMigrateTo(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	latest := must[int64](t)(LatestMigration())
	version := func() (v int64) {
		t.Helper()
		if err := db.Pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := version(); got != latest {
		t.Fatalf("RunMigrations 後版本 %d，應為 %d", got, latest)
	}
	// 重建成空的 schema，只升到一半
	for _, sql := range []string{`DROP SCHEMA ` + testSchema + ` CASCADE`, `CREATE SCHEMA ` + testSchema} {
		if _, err := db.Pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []int64{30, latest} {
		ok(t, MigrateTo(ctx, db.Pool, want))
		if got := version(); got != want {
			t.Fatalf("版本 %d，應為 %d", got, want)
		}
	}
	// 已經更新的不會降級
	ok(t, MigrateTo(ctx, db.Pool, 30))
	if got := version(); got != latest {
		t.Fatalf("不可降級，版本 %d", got)
	}
}

// 連線池關閉後，每個操作都要把錯誤往上回報，不可吞掉。
func TestRepositoriesReportErrors(t *testing.T) {
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("未設定 L1JGO_TEST_DSN")
	}
	ctx := t.Context()
	db, err := NewDB(ctx, config.DatabaseConfig{DSN: dsn, MaxOpenConns: 1}, zap.NewNop())
	if err != nil {
		t.Fatal("連線失敗")
	}
	db.Close()

	drop := func(_ any, err error) error { return err }
	accounts, chars, items, pets := NewAccountRepo(db), NewCharacterRepo(db), NewItemRepo(db), NewPetRepo(db)
	quests, buffs, buddies, excludes := NewQuestRepo(db), NewBuffRepo(db), NewBuddyRepo(db), NewExcludeRepo(db)
	clans, board, mail, race := NewClanRepo(db), NewBoardRepo(db), NewMailRepo(db), NewRaceRepo(db)
	houses, castles, auctions, inn := NewHouseRepo(db), NewCastleRepo(db), NewAuctionRepo(db), NewInnRepo(db)
	wh, wal := NewWarehouseRepo(db), NewWALRepo(db)
	now := time.Now()

	_, _, loadAll := clans.LoadAll(ctx)
	_, _, _, _, offline := clans.LoadOfflineCharClan(ctx, "x")
	for i, err := range []error{
		drop(accounts.Load(ctx, "x")), drop(accounts.Create(ctx, "x", "y", "", "")), accounts.SetOnline(ctx, "x", true), drop(accounts.MarkOnline(ctx, "x", "")),
		drop(chars.LoadByAccount(ctx, "x")), drop(chars.LoadByName(ctx, "x")), drop(chars.NameExists(ctx, "x")),
		drop(chars.CountByAccount(ctx, "x")), drop(chars.CleanExpiredDeletions(ctx, "x")), drop(chars.LoadBookmarks(ctx, "x")),
		drop(chars.LoadKnownSpells(ctx, "x")), drop(chars.LoadCharConfig(ctx, 1)), drop(chars.LoadMapTimes(ctx, "x")),
		chars.SaveBookmarks(ctx, "x", nil), chars.SaveKnownSpells(ctx, "x", nil), chars.SaveMapTimes(ctx, "x", nil),
		drop(items.LoadByCharID(ctx, 1)), items.AddNewItems(ctx, 1, nil), drop(items.MaxObjID(ctx)),
		items.SaveInventory(ctx, 1, world.NewInventory(), &world.Equipment{}),
		drop(pets.LoadByItemObjID(ctx, 1)), pets.Save(ctx, &PetRow{}), drop(quests.LoadAll(ctx, 1)), quests.SetStep(ctx, 1, 1, 255),
		drop(buffs.LoadByCharID(ctx, 1)), buffs.SaveBuffs(ctx, 1, nil), drop(buddies.LoadByCharID(ctx, 1)), drop(excludes.LoadByCharID(ctx, 1)),
		loadAll, offline, drop(clans.CreateClan(ctx, 1, "a", "b", 0)), clans.AddMember(ctx, 1, "a", 1, "b", 1),
		clans.RemoveMember(ctx, 1, 1), clans.DissolveClan(ctx, 1), clans.UpdateMemberRank(ctx, 1, 1, 1), drop(clans.MaxEmblemID(ctx)),
		drop(board.ListPage(ctx, 0, 1)), drop(board.GetByID(ctx, 1)), drop(board.Write(ctx, "", "", "", "")),
		drop(mail.LoadByInbox(ctx, 1, 1)), drop(mail.GetByID(ctx, 1)), drop(mail.Write(ctx, &MailRow{})), drop(mail.CountByInbox(ctx, 1, 1)),
		drop(race.LoadAll(ctx)), race.Start(ctx, 1), drop(houses.LoadAll(ctx)), houses.UpdateName(ctx, 1, ""),
		drop(castles.LoadAll(ctx)), castles.UpdateWarTime(ctx, 1, now), drop(auctions.LoadAll(ctx)), auctions.DeleteAuction(ctx, 1),
		drop(inn.LoadAll(ctx)), inn.EnsureRooms(ctx, 1),
		drop(wh.Load(ctx, "x", 3)), drop(wh.LoadByCharName(ctx, "x", 3)), wh.Move(ctx, &WarehouseVisit{Snap: nobody}),
		drop(wh.LoadClanWarehouseHistory(ctx, 1)),
		wal.WriteWAL(ctx, nil), drop(wal.RecoverWAL(ctx)), wal.MarkProcessed(ctx), RunMigrations(ctx, db.Pool),
	} {
		if err == nil {
			t.Errorf("第 %d 個操作沒有回報錯誤", i+1)
		}
	}
}

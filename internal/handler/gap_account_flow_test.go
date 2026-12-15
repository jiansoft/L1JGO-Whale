package handler_test

// 登入與建角在資料庫故障下的結果。

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
)

func TestLoginAndCreateSurviveDatabaseFailures(t *testing.T) {
	deps := accountDeps(t)
	db := newFlowDB(t)
	deps.AccountRepo, deps.CharRepo = persist.NewAccountRepo(db), persist.NewCharacterRepo(db)
	deps.ItemRepo, deps.BuffRepo = persist.NewItemRepo(db), persist.NewBuffRepo(db)
	deps.Config.Character.AutoCreateAccounts = true

	restore := failOn(t, db, "accounts", "INSERT")
	if s := login(t, deps, 1, "new", "pw-123456"); s.State() == packet.StateAuthenticated {
		t.Fatal("帳號建立失敗不可登入")
	}
	restore()
	restore = failOn(t, db, "accounts", "UPDATE")
	if s := login(t, deps, 2, "new", "pw-123456"); s.AccountName != "new" {
		t.Fatal("上線狀態寫入失敗仍應讓玩家登入")
	}
	restore()

	if _, err := db.Pool.Exec(t.Context(), "UPDATE accounts SET banned = TRUE, online = FALSE"); err != nil {
		t.Fatal(err)
	}
	if s := login(t, deps, 3, "new", "pw-123456"); s.AccountName != "" {
		t.Fatal("封鎖帳號不可登入")
	}
	if _, err := db.Pool.Exec(t.Context(), "UPDATE accounts SET banned = FALSE"); err != nil {
		t.Fatal(err)
	}
	sess := login(t, deps, 4, "new", "pw-123456")

	count := func() (n int) {
		t.Helper()
		if err := db.Pool.QueryRow(t.Context(), "SELECT count(*) FROM characters").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	restore = failOn(t, db, "characters", "INSERT")
	createHero(t, deps, sess, "甲")
	restore()
	if count() != 0 {
		t.Fatal("角色寫入失敗不可留下資料")
	}
	// 初始道具或魔法寫入失敗時，角色本身仍建立
	restore = failOn(t, db, "character_items", "INSERT")
	createHero(t, deps, sess, "乙")
	restore()
	restore = failOn(t, db, "characters", "UPDATE")
	createHero(t, deps, sess, "丙")
	restore()
	if count() != 2 {
		t.Fatalf("角色數=%d", count())
	}

	deps.AccountRepo = persist.NewAccountRepo(closedDB(t))
	if s := login(t, deps, 5, "new", "pw-123456"); s.AccountName != "" {
		t.Fatal("帳號讀取失敗不可登入")
	}
}

// 佈告欄寫入失敗時不可收發文費；資料庫故障時各操作不可當機。
func TestBoardFeeOnlyChargedWhenPostSaved(t *testing.T) {
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.BoardRepo = persist.NewBoardRepo(db)
	deps.NpcSvc = system.NewNpcServiceSystem(deps)
	deps.Config.Gameplay.BoardPostCost, deps.Config.Gameplay.BoardPageSize = 300, 8
	p, sess := newPlayer(t, deps, 1, "甲")
	other, osess := newPlayer(t, deps, 2, "乙")
	_ = other
	npcID := int32(0)
	for id := int32(1); id < 100000 && npcID == 0; id++ {
		if handler.IsBoardNpc(id) {
			npcID = id
		}
	}
	const board = int32(600)
	deps.World.AddNpc(&world.NpcInfo{ID: board, NpcID: npcID, MapID: 4, X: p.X, Y: p.Y})
	give(t, deps, p, world.AdenaItemID, 1000)

	restore := failOn(t, db, "server_board", "INSERT")
	handler.HandleBoardWrite(sess, request(board, "標題", "內容"), deps)
	restore()
	if total(p, world.AdenaItemID) != 1000 {
		t.Fatalf("寫入失敗不可收費：%d", total(p, world.AdenaItemID))
	}
	handler.HandleBoardWrite(sess, request(board, "標題", "內容"), deps)
	if total(p, world.AdenaItemID) != 700 {
		t.Fatalf("成功寫入應收費：%d", total(p, world.AdenaItemID))
	}
	var id int32
	if err := db.Pool.QueryRow(t.Context(), "SELECT max(id) FROM server_board").Scan(&id); err != nil {
		t.Fatal(err)
	}

	deps.BoardRepo = persist.NewBoardRepo(closedDB(t))
	handler.HandleBoardOrPlate(sess, request(board), deps)
	handler.HandleBoardBack(sess, request(board, id), deps)
	handler.HandleBoardRead(sess, request(board, id), deps)
	handler.HandleBoardDelete(sess, request(board, id), deps)
	handler.HandleBoardWrite(sess, request(board, "標題", "內容"), deps)
	if total(p, world.AdenaItemID) != 700 {
		t.Fatal("資料庫故障時不可收費")
	}

	// 刪除失敗與非作者的刪除
	deps.BoardRepo = persist.NewBoardRepo(db)
	restore = failOn(t, db, "server_board", "DELETE")
	handler.HandleBoardDelete(sess, request(board, id), deps)
	restore()
	handler.HandleBoardDelete(osess, request(board, id), deps)
	deps.BoardRepo = nil
	handler.HandleBoardOrPlate(sess, request(board), deps)
	handler.HandleBoardBack(sess, request(board, id), deps)
	handler.HandleBoardRead(sess, request(board, id), deps)
	handler.HandleBoardDelete(sess, request(board, id), deps)
	handler.HandleBoardWrite(sess, request(board, "標題", "內容"), deps)
	if total(p, world.AdenaItemID) != 700 {
		t.Fatal("沒有佈告欄時不可收費")
	}
}

// 戒指欄位開通：進度寫入失敗時不可收費，也不可只在記憶體開通。
func TestRingSlotNotChargedWhenQuestWriteFails(t *testing.T) {
	deps := newServerDeps(t)
	deps.QuestRepo = persist.NewQuestRepo(closedDB(t))
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Level = 90
	give(t, deps, p, world.AdenaItemID, 100_000_000)
	p.PendingYesNoType, p.PendingYesNoData = 3312, 76
	handler.HandleAttr(sess, request(uint16(3312), byte(1)), deps)
	drain(sess)
	if total(p, world.AdenaItemID) != 100_000_000 || p.IsQuestDone(79) {
		t.Fatalf("寫入失敗不可收費或開通：金幣=%d 開通=%v", total(p, world.AdenaItemID), p.IsQuestDone(79))
	}
}

// 倉庫密碼、好友與盟屋改名寫入失敗時只記錄，不可當機，記憶體狀態維持一致。
func TestPersistenceFailuresDoNotBreakSession(t *testing.T) {
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.AccountRepo = persist.NewAccountRepo(db)
	deps.BuddyRepo = persist.NewBuddyRepo(db)
	deps.HouseRepo = persist.NewHouseRepo(db)
	deps.Warehouse = &warehouseSpy{}
	if _, err := deps.AccountRepo.Create(t.Context(), "甲", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	p, sess := newPlayer(t, deps, 1, "甲")
	friend, _ := newPlayer(t, deps, 2, "乙")
	_ = friend

	p.Buddies = append(p.Buddies, world.BuddyEntry{CharID: friend.CharID, Name: friend.Name})
	restore := failOn(t, db, "character_buddys", "DELETE")
	handler.HandleRemoveBuddy(sess, request("乙"), deps)
	restore()
	if len(p.Buddies) != 0 {
		t.Fatal("寫入失敗仍應從記憶體移除，避免畫面與伺服器不一致")
	}
	handler.HandleRemoveBuddy(sess, request("乙"), deps)

	restore = failOn(t, db, "accounts", "UPDATE")
	for _, pw := range [][2]int32{{-1, 123456}, {123456, 654321}} {
		handler.HandleWarehousePassword(sess, request(append(append([]any{byte(0)}, password(pw[0])...), password(pw[1])...)...), deps)
		drain(sess)
	}
	restore()
	if p.WarehousePassword != 654321 {
		t.Fatalf("密碼=%d", p.WarehousePassword)
	}

	restore = failOn(t, db, "houses", "UPDATE")
	handler.HandleHouseRename(sess, p, 262145, "新名", deps)
	restore()
}

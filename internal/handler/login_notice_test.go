package handler_test

import (
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// besieged 是正在攻城的城堡：任何人在範圍內上線都要換地方。
type besieged struct{ handler.CastleManager }

func (besieged) LoginExit(_, _, _ int32, _ int16) (x, y int32, mapID int16, ok bool) {
	return 33050, 33060, 4, true
}

// 上線時通知線上的盟員與伴侶；攻城時不能在別人的城堡裡上線。
func TestLoginTellsClanAndPartner(t *testing.T) {
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.CharRepo, deps.AccountRepo, deps.ItemRepo = persist.NewCharacterRepo(db), persist.NewAccountRepo(db), persist.NewItemRepo(db)
	deps.ClanRepo, deps.BuffRepo = persist.NewClanRepo(db), persist.NewBuffRepo(db)
	deps.BuddyRepo, deps.ExcludeRepo = persist.NewBuddyRepo(db), persist.NewExcludeRepo(db)
	deps.Castle = besieged{}
	if _, err := deps.AccountRepo.Create(t.Context(), "acc", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	mate, mateSess := newPlayer(t, deps, 9001, "伴侶")
	stranger, strangerSess := newPlayer(t, deps, 9002, "路人")
	row := &persist.CharacterRow{AccountName: "acc", Name: "新人", Level: 10, HP: 100, MaxHP: 100, X: 33000, Y: 33000, MapID: 4,
		ClanID: 77, ClanName: "好盟", PartnerID: mate.CharID}
	if err := deps.CharRepo.Create(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(t.Context(), `UPDATE characters SET clan_id = 77, clan_name = '好盟', partner_id = $1 WHERE id = $2`, mate.CharID, row.ID); err != nil {
		t.Fatal(err)
	}
	mate.PartnerID, mate.ClanID = row.ID, 77
	clan := &world.ClanInfo{ClanID: 77, ClanName: "好盟", Members: map[int32]*world.ClanMember{}}
	deps.World.Clans.AddClan(clan)
	for _, id := range []int32{mate.CharID, row.ID} {
		deps.World.Clans.AddMember(77, &world.ClanMember{CharID: id})
	}
	drain(mateSess)
	drain(strangerSess)

	sess := newSession(t, 5)
	sess.AccountName = "acc"
	handler.HandleEnterWorld(sess, request("新人"), deps)
	p := deps.World.GetBySession(sess.ID)
	if p == nil {
		t.Fatal("應進入世界")
	}
	if p.X != 33050 || p.Y != 33060 {
		t.Errorf("攻城時應改從城堡外開始：(%d,%d)", p.X, p.Y)
	}
	told, self := drain(mateSess), drain(sess)
	if !hasMsg(told, 843) || !hasMsg(told, 549) || !hasMsg(self, 548) || hasMsg(self, 843) {
		t.Errorf("盟員收到上線=%v 伴侶收到=%v 自己收到伴侶在線=%v", hasMsg(told, 843), hasMsg(told, 549), hasMsg(self, 548))
	}
	if out := drain(strangerSess); hasMsg(out, 843) || hasMsg(out, 549) {
		t.Errorf("%s 不是盟員也不是伴侶", stranger.Name)
	}

	// 好友重複、盟屋名稱太長
	p.Buddies = []world.BuddyEntry{{CharID: 1, Name: "老友"}}
	handler.HandleAddBuddy(sess, request("老友"), deps)
	if !hasMsg(drain(sess), 1052) || len(p.Buddies) != 1 {
		t.Error("重複的好友要告訴他")
	}
	deps.HouseRepo = persist.NewHouseRepo(db)
	for name, tooLong := range map[string]bool{strings.Repeat("家", 16): false, strings.Repeat("家", 17): true} {
		handler.HandleHouseRename(sess, p, 262145, name, deps)
		if hasMsg(drain(sess), 513) != tooLong {
			t.Errorf("%d 個字的盟屋名稱", len([]rune(name)))
		}
	}
}

// 帳號有 GM 權限的人攻城時在城堡裡重新登入，不用換地方；一般帳號要。
func TestGMLogsInDuringSiege(t *testing.T) {
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.CharRepo, deps.AccountRepo, deps.ItemRepo = persist.NewCharacterRepo(db), persist.NewAccountRepo(db), persist.NewItemRepo(db)
	deps.ClanRepo, deps.BuffRepo = persist.NewClanRepo(db), persist.NewBuffRepo(db)
	deps.BuddyRepo, deps.ExcludeRepo = persist.NewBuddyRepo(db), persist.NewExcludeRepo(db)
	deps.Castle = besieged{}
	for i, tt := range []struct {
		account string
		level   int16
		x       int32
	}{{"gm", 200, 33000}, {"normal", 0, 33050}} {
		if _, err := deps.AccountRepo.Create(t.Context(), tt.account, "pw-123456", "", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool.Exec(t.Context(), `UPDATE accounts SET access_level = $1, warehouse_password = 4321 WHERE name = $2`, tt.level, tt.account); err != nil {
			t.Fatal(err)
		}
		row := &persist.CharacterRow{AccountName: tt.account, Name: tt.account + "角色", Level: 10, HP: 100, MaxHP: 100, X: 33000, Y: 33060, MapID: 4}
		if err := deps.CharRepo.Create(t.Context(), row); err != nil {
			t.Fatal(err)
		}
		sess := newSession(t, uint64(i+5))
		sess.AccountName = tt.account
		handler.HandleEnterWorld(sess, request(row.Name), deps)
		p := deps.World.GetBySession(sess.ID)
		if p == nil {
			t.Fatalf("%s 應進入世界", tt.account)
		}
		if p.X != tt.x || p.AccessLevel != tt.level || p.WarehousePassword != 4321 {
			t.Errorf("%s：在 X %d（應該是 %d），權限 %d，倉庫密碼讀到了 %v", tt.account, p.X, tt.x, p.AccessLevel, p.WarehousePassword == 4321)
		}
	}
}

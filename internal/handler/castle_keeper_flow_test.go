package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 城堡管理員：城主才能開寶庫與城門指令；修門只在非攻城戰，內城門只在攻城戰開關；存提款金幣要守恆。
func TestCastleKeeperVaultAndGates(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Str, p.Con = 35, 35
	castle := deps.Castle.GetCastle(1)
	if castle == nil {
		t.Fatal("沒有城堡 1")
	}
	cfg := deps.Castles.Get(1)
	keeper := addNpc(t, deps, 70030, p.X+1, p.Y)
	act := func(action string) {
		handler.HandleNpcAction(sess, request(keeper.ID, action), deps)
		drain(sess)
	}
	door := &world.DoorInfo{ID: world.NextNpcID(), DoorID: 1, MapID: cfg.InnerMap, X: 1, Y: 1, OpenStatus: world.DoorActionClose}
	deps.World.AddDoor(door)
	actions := []string{"inex", "tax", "withdrawal", "cdeposit", "castlegate", "openigate", "closeigate"}

	for _, a := range actions { // 沒有城堡的人什麼都不能做
		act(a)
	}
	castle.OwnerClanID, p.ClanID, p.ClanRank = 7, 7, world.ClanRankPrince
	for _, war := range []bool{false, true} {
		castle.IsWar = war
		for _, a := range actions {
			act(a)
		}
	}
	castle.IsWar = true
	act("openigate")
	if door.OpenStatus != world.DoorActionOpen {
		t.Error("攻城戰中城主應能打開內城門")
	}
	act("closeigate")
	if door.OpenStatus != world.DoorActionClose {
		t.Error("應能關閉內城門")
	}
	castle.IsWar = false
	act("openigate")
	if door.OpenStatus != world.DoorActionClose {
		t.Error("非攻城戰不可開內城門")
	}

	give(t, deps, p, world.AdenaItemID, 1000)
	castle.PublicMoney = 0
	money := func() int64 { return int64(total(p, world.AdenaItemID)) + castle.PublicMoney }
	move := func(h func(), want int64, why string) {
		t.Helper()
		h()
		drain(sess)
		if castle.PublicMoney != want || money() != 1000 {
			t.Errorf("%s：寶庫=%d 身上=%d", why, castle.PublicMoney, total(p, world.AdenaItemID))
		}
	}
	deposit := func(id, amount int32) func() {
		return func() { handler.HandleCastleDeposit(sess, request(id, amount), deps) }
	}
	withdraw := func(id, amount int32) func() {
		return func() { handler.HandleCastleWithdraw(sess, request(id, amount), deps) }
	}
	move(deposit(p.CharID, -5), 0, "負數")
	move(deposit(p.CharID, 2000), 0, "超過身上金幣")
	move(deposit(p.CharID, 600), 600, "存入")
	move(withdraw(p.CharID, -1), 600, "負數")
	move(withdraw(p.CharID, 5000), 0, "超過寶庫時領出全部")
	p.ClanID = 8
	move(deposit(p.CharID, 100), 0, "非城主")
	move(withdraw(p.CharID, 100), 0, "非城主")
}

package handler_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 城堡管理員：城主才能開寶庫與城門指令；修門只在非攻城戰；存提款金幣要守恆。
func TestCastleKeeperVaultAndGates(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Str, p.Con = 35, 35
	castle := deps.Castle.GetCastle(1)
	if castle == nil {
		t.Fatal("沒有城堡 1")
	}
	cfg := deps.Castles.Get(1)
	if cfg == nil {
		t.Fatal("沒有城堡 1 的設定")
	}
	keeper := addNpc(t, deps, 70030, p.X+1, p.Y)
	act := func(action string) {
		handler.HandleNpcAction(sess, request(keeper.ID, action), deps)
		drain(sess)
	}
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
	castle.IsWar, castle.PublicMoney = false, 12345
	handler.HandleNpcAction(sess, request(keeper.ID, "inex"), deps)
	if !slices.ContainsFunc(drain(sess), func(pkt []byte) bool { return bytes.HasSuffix(bytes.TrimRight(pkt, "\x00"), []byte("\x0012345")) }) {
		t.Error("查金庫要說是哪座城、有多少錢")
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

// 守門人只管自己的門：有城主時只聽城主血盟的，沒有城主時誰都能請他開；攻城時打得壞的城門不能開關。
func TestGateKeeperOpensOwnGate(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	castle, area := deps.Castle.GetCastle(1), deps.Castles.Get(1).WarArea
	const gateman, other = 70549, 70985
	keeper := addNpc(t, deps, gateman, p.X+1, p.Y)
	keeper.MapID = area.Map
	add := func(keeperID, x, hp int32) *world.DoorInfo {
		door := &world.DoorInfo{
			ID: world.NextDoorID(), KeeperID: keeperID, MapID: area.Map, X: x, Y: area.Y1 + 1,
			HP: hp, MaxHP: hp, OpenStatus: world.DoorActionClose,
		}
		deps.World.AddDoor(door)
		return door
	}
	gate, solid, foreign := add(gateman, area.X1+1, 10000), add(gateman, area.X1+3, 0), add(other, area.X1+5, 10000)
	for _, tt := range []struct {
		name            string
		owner, clan     int32
		war             bool
		gateOK, solidOK bool
	}{
		{"沒有城主", 0, 0, false, true, true},
		{"別的血盟", 7, 8, false, false, false},
		{"城主血盟", 7, 7, false, true, true},
		{"攻城中只能開關打不壞的門", 7, 7, true, false, true},
	} {
		castle.OwnerClanID, p.ClanID, castle.IsWar = tt.owner, tt.clan, tt.war
		handler.HandleNpcAction(sess, request(keeper.ID, "openigate"), deps)
		if gate.IsPassable() != tt.gateOK || solid.IsPassable() != tt.solidOK || foreign.IsPassable() {
			t.Errorf("%s：城門開著=%v 打不壞的門開著=%v 別人管的門開著=%v", tt.name, gate.IsPassable(), solid.IsPassable(), foreign.IsPassable())
		}
		handler.HandleNpcAction(sess, request(keeper.ID, "closeigate"), deps)
		if gate.IsPassable() || solid.IsPassable() {
			t.Errorf("%s：門應該都關上了", tt.name)
		}
		drain(sess)
	}
	// 自己開著的城門，開戰後守門人關不起來
	gate.Open()
	castle.OwnerClanID, p.ClanID, castle.IsWar = 7, 7, true
	if handler.HandleNpcAction(sess, request(keeper.ID, "closeigate"), deps); !gate.IsPassable() {
		t.Error("攻城中不能關打得壞的城門")
	}
}

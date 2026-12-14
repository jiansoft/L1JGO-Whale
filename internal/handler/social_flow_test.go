package handler_test

// 城堡管理、同盟、決鬥與善惡值的處理層流程。

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func TestCastleTreasuryAccess(t *testing.T) {
	deps, leader, member, outsider := clanFixture(t)
	ci := deps.Castle.GetCastle(1)
	if ci == nil {
		t.Skip("沒有城堡資料")
	}
	ci.OwnerClanID, ci.PublicMoney, ci.TaxRate = leader.ClanID, 5000, 10
	leader.Inv = world.NewInventory()
	give(t, deps, leader, world.AdenaItemID, 1000)

	// 盟員與外人都不能動寶庫
	for _, p := range []*world.PlayerInfo{member, outsider} {
		give(t, deps, p, world.AdenaItemID, 100)
		handler.HandleCastleWithdraw(p.Session, request(p.CharID, int32(1000)), deps)
		handler.HandleCastleDeposit(p.Session, request(p.CharID, int32(100)), deps)
		handler.HandleTaxRate(p.Session, request(p.CharID, byte(50)), deps)
	}
	if ci.PublicMoney != 5000 || ci.TaxRate != 10 || total(member, world.AdenaItemID) != 100 {
		t.Fatalf("寶庫 %d 稅率 %d", ci.PublicMoney, ci.TaxRate)
	}

	handler.HandleCastleDeposit(leader.Session, request(leader.CharID, int32(400)), deps)
	handler.HandleCastleDeposit(leader.Session, request(leader.CharID, int32(-400)), deps)
	handler.HandleCastleDeposit(leader.Session, request(leader.CharID, int32(10_000)), deps)
	if ci.PublicMoney != 5400 || total(leader, world.AdenaItemID) != 600 {
		t.Fatalf("存入後 寶庫 %d 身上 %d", ci.PublicMoney, total(leader, world.AdenaItemID))
	}
	handler.HandleCastleWithdraw(leader.Session, request(leader.CharID, int32(-1)), deps)
	handler.HandleCastleWithdraw(leader.Session, request(leader.CharID, int32(1_000_000)), deps)
	if ci.PublicMoney != 0 || total(leader, world.AdenaItemID) != 6000 {
		t.Fatalf("提領後 寶庫 %d 身上 %d", ci.PublicMoney, total(leader, world.AdenaItemID))
	}
	handler.HandleTaxRate(leader.Session, request(leader.CharID, byte(99)), deps)
	if ci.TaxRate != 50 {
		t.Fatalf("稅率上限 %d", ci.TaxRate)
	}

	// 城主 NPC 對話動作與宣戰封包
	npc := &world.NpcInfo{ID: 7100, NpcID: 60514, Impl: "L1Merchant", MapID: 4, X: leader.X, Y: leader.Y + 1}
	deps.World.AddNpc(npc)
	for _, p := range []*world.PlayerInfo{leader, outsider} {
		p.X, p.Y = npc.X, npc.Y-1
		for _, action := range []string{"inex", "tax", "withdrawal", "cdeposit", "deposit", "repair", "openinner", "closeinner", "askwartime"} {
			handler.HandleNpcAction(p.Session, request(npc.ID, action), deps)
		}
	}
	for _, warType := range []byte{0, 2, 3, 9} {
		handler.HandleWar(leader.Session, request(warType, "不存在的盟"), deps)
	}
	handler.BroadcastPacketBoxWar(deps.World, 1, 1)
	handler.BroadcastWarPacket(deps.World, 1, "甲盟", "乙盟")
	handler.SendPacketBoxWarToPlayer(leader.Session, 1, 1)
	handler.SendCastleMaster(leader.Session, 1, leader.CharID)
}

func TestAllianceChatAndQuery(t *testing.T) {
	deps, leader, member, outsider := clanFixture(t)
	chat := func(p *world.PlayerInfo, text string) {
		handler.HandleChat(p.Session, request(byte(handler.ChatAlliance), text), deps)
	}
	chat(outsider, "沒有血盟")
	chat(leader, "尚未結盟")
	deps.World.Clans.AddClan(&world.ClanInfo{ClanID: 900, ClanName: "友盟", LeaderID: outsider.CharID,
		Members: map[int32]*world.ClanMember{outsider.CharID: {CharID: outsider.CharID, Rank: world.ClanRankPrince}}})
	outsider.ClanID = 900
	deps.Alliances.AddAlliance(&handler.AllianceInfo{OrderID: 1, ClanIDs: [4]int32{leader.ClanID, 900}})
	if a := deps.Alliances.GetAllianceByClan(900); a == nil || a.ClanCount() != 2 {
		t.Fatal("同盟資料")
	}
	drain(member.Session)
	drain(outsider.Session)
	leader.Invisible = true
	chat(leader, "集合")
	if len(drain(member.Session)) == 0 || len(drain(outsider.Session)) == 0 {
		t.Fatal("同盟頻道應送到兩個血盟")
	}
	deps.Alliances.RemoveAlliance(1)
	if deps.Alliances.GetAllianceByClan(900) != nil {
		t.Fatal("同盟應解除")
	}
}

func TestDuelAndKarma(t *testing.T) {
	deps := newServerDeps(t)
	a, sa := newPlayer(t, deps, 1, "甲")
	b, sb := newPlayer(t, deps, 2, "乙")
	c, sc := newPlayer(t, deps, 3, "丙")
	a.X, a.Y, a.Heading = 33000, 33000, 2
	b.X, b.Y, b.Heading = 33001, 33000, 6
	c.X, c.Y, c.Heading = 33002, 33000, 6

	ask := func() { handler.HandleDuel(sa, request(), deps) }
	answer := func(yes byte) { handler.HandleAttr(sb, request(uint16(630), yes), deps) }

	ask()
	answer(0)
	if a.FightId != 0 || b.FightId != 0 {
		t.Fatal("拒絕後不應在決鬥中")
	}
	ask()
	answer(1)
	if a.FightId != b.CharID || b.FightId != a.CharID {
		t.Fatal("應進入決鬥")
	}
	ask() // 已在決鬥
	c.X, b.X = 33001, 33002
	handler.HandleDuel(sc, request(), deps)
	if !handler.ClearDuelOnDeath(a, deps.World) || b.FightId != 0 || handler.ClearDuelOnDeath(a, deps.World) {
		t.Fatal("死亡應結束決鬥")
	}
	a.FightId, b.FightId = b.CharID, a.CharID
	handler.ClearDuelOnDisconnect(a, deps.World)
	if a.FightId != 0 || b.FightId != 0 {
		t.Fatal("斷線應結束決鬥")
	}
	handler.HandleDuelResponse(sa, a, 999999, true, deps)

	handler.HandleCheckPK(sa, request(), deps)
	handler.SendPinkName(sa, a.CharID, 30)
	handler.SendLawful(sa, a.CharID, 100)
	handler.SendKarma(sa, 5)
	handler.SendRedMessage(sa, 1, "x")
	for in, want := range map[int32]int32{40000: 32767, -40000: -32768, 5: 5} {
		v := in
		handler.ClampLawful(&v)
		if v != want {
			t.Fatalf("善惡值夾限 %d→%d", in, v)
		}
	}
}

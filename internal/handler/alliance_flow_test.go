package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func TestAllianceInviteAndLeaveFlow(t *testing.T) {
	ws := world.NewState()
	ws.Clans.AddClan(&world.ClanInfo{ClanID: 1, ClanName: "Alpha", LeaderID: 10})
	ws.Clans.AddClan(&world.ClanInfo{ClanID: 2, ClanName: "Beta", LeaderID: 20})
	alliances := NewAllianceManager()
	deps := &Deps{World: ws, Alliances: alliances, Log: zap.NewNop()}

	s1 := newHandlerTestSession(t, 101)
	s2 := newHandlerTestSession(t, 102)
	p1 := &world.PlayerInfo{
		SessionID: s1.ID, Session: s1, CharID: 10, Name: "LeaderA",
		ClanID: 1, X: 33000, Y: 33000, MapID: 4, Heading: 0, Inv: world.NewInventory(),
	}
	p2 := &world.PlayerInfo{
		SessionID: s2.ID, Session: s2, CharID: 20, Name: "LeaderB",
		ClanID: 2, X: 33000, Y: 32999, MapID: 4, Heading: 4, Inv: world.NewInventory(),
	}
	ws.AddPlayer(p1)
	ws.AddPlayer(p2)

	// 面對面邀請對方盟主
	handleAllianceInvite(s1, p1, deps)
	if p2.PendingYesNoType != 223 || p2.PendingYesNoData != 1 {
		t.Fatalf("應設定 PendingYesNoType=223, Data=1，got type=%d data=%d", p2.PendingYesNoType, p2.PendingYesNoData)
	}

	// 對方透過 C_Attr case 223 同意加入聯盟
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_ATTR)
	w.WriteH(223)
	w.WriteC(1)
	HandleAttr(s2, packet.NewReader(w.RawBytes()), deps)

	a := alliances.GetAllianceByClan(1)
	if a == nil || !a.Contains(2) || a.ClanCount() != 2 {
		t.Fatalf("聯盟應同時包含血盟 1 與 2，got=%+v", a)
	}

	// 盟主 2 提出退出聯盟 → S_Message_YN(1210)
	handleAllianceLeave(s2, p2, deps)
	if p2.PendingYesNoType != 1210 {
		t.Fatalf("應設定 PendingYesNoType=1210，got=%d", p2.PendingYesNoType)
	}

	// 確認退出後僅剩 1 個血盟，聯盟應移除
	wl := packet.NewWriterWithOpcode(packet.C_OPCODE_ATTR)
	wl.WriteH(1210)
	wl.WriteC(1)
	HandleAttr(s2, packet.NewReader(wl.RawBytes()), deps)

	if alliances.GetAllianceByClan(1) != nil || alliances.GetAllianceByClan(2) != nil {
		t.Fatalf("僅剩 1 個血盟時應解散聯盟")
	}
}

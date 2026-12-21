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

func TestAllianceEdgeBranchesAndGuards(t *testing.T) {
	ws := world.NewState()
	ws.Clans.AddClan(&world.ClanInfo{ClanID: 1, ClanName: "C1", LeaderID: 10})
	ws.Clans.AddClan(&world.ClanInfo{ClanID: 2, ClanName: "C2", LeaderID: 20})
	ws.Clans.AddClan(&world.ClanInfo{ClanID: 3, ClanName: "C3", LeaderID: 30})
	ws.Clans.AddClan(&world.ClanInfo{ClanID: 4, ClanName: "C4", LeaderID: 40})
	ws.Clans.AddClan(&world.ClanInfo{ClanID: 5, ClanName: "C5", LeaderID: 50})
	alliances := NewAllianceManager()
	deps := &Deps{World: ws, Alliances: alliances, Log: zap.NewNop()}

	// AddClan / RemoveClan 邊界
	a := &AllianceInfo{OrderID: alliances.NextOrderID()}
	if a.AddClan(0) {
		t.Fatal("clanID=0 不可加入")
	}
	for _, id := range []int32{1, 2, 3, 4} {
		if !a.AddClan(id) {
			t.Fatalf("加入 %d 應成功", id)
		}
	}
	if !a.AddClan(1) {
		t.Fatal("重複加入應回 true")
	}
	if a.AddClan(5) {
		t.Fatal("超過 4 個血盟應回 false")
	}
	if a.RemoveClan(99) || !a.RemoveClan(4) {
		t.Fatal("RemoveClan 回傳錯誤")
	}
	alliances.AddAlliance(a)

	s1 := newHandlerTestSession(t, 201)
	s5 := newHandlerTestSession(t, 205)
	p1 := &world.PlayerInfo{SessionID: s1.ID, Session: s1, CharID: 10, ClanID: 1, X: 33000, Y: 33000, MapID: 4, Heading: 0, Inv: world.NewInventory()}
	p5 := &world.PlayerInfo{SessionID: s5.ID, Session: s5, CharID: 50, ClanID: 5, X: 33000, Y: 32999, MapID: 4, Heading: 4, Inv: world.NewInventory()}
	ws.AddPlayer(p1)
	ws.AddPlayer(p5)

	// 無血盟 / 非盟主 / 無聯盟
	noClan := &world.PlayerInfo{SessionID: 999, Session: s1, CharID: 999, ClanID: 0}
	member := &world.PlayerInfo{SessionID: 998, Session: s1, CharID: 998, ClanID: 1}
	handleAllianceInvite(s1, noClan, deps)
	handleAllianceInvite(s1, member, deps)
	handleAllianceLeave(s1, noClan, deps)
	handleAllianceLeave(s1, member, deps)
	handleAllianceLeave(s5, p5, deps) // 血盟 5 不在聯盟內
	handleAllianceLeave(s5, p5, &Deps{World: ws, Log: zap.NewNop()})

	// 面對面無玩家
	p5.Y = 33010
	handleAllianceInvite(s1, p1, deps)

	// 對方無血盟 / 同血盟 / 非盟主 / 已在聯盟 / 自己聯盟已滿
	p5.Y = 32999
	p5.ClanID = 0
	handleAllianceInvite(s1, p1, deps)
	p5.ClanID = 1
	handleAllianceInvite(s1, p1, deps)
	p5.ClanID = 5
	p5.CharID = 9999
	handleAllianceInvite(s1, p1, deps)
	p5.CharID = 50
	a.AddClan(4) // 塞滿 4 個血盟
	handleAllianceInvite(s1, p1, deps)
	handleAllianceInvite(s5, p1, &Deps{World: ws, Alliances: alliances, Log: zap.NewNop()})
	// 對方已有聯盟
	p2 := &world.PlayerInfo{SessionID: 202, Session: s5, CharID: 20, ClanID: 2, X: 33000, Y: 32999, MapID: 4, Heading: 4}
	ws.AddPlayer(p2)
	p5.X = 33010
	handleAllianceInvite(s1, p1, deps)
	p5.X = 33000
	ws.RemovePlayer(p2.SessionID)
	// 對方已有 PendingYesNoType
	a.RemoveClan(4)
	p5.PendingYesNoType = 97
	handleAllianceInvite(s1, p1, deps)
	p5.PendingYesNoType = 0

	// InviteResponse 拒絕與各防呆分支
	handleAllianceInviteResponse(s5, p5, 1, false, deps)
	handleAllianceInviteResponse(s5, p5, 5, true, deps)
	handleAllianceInviteResponse(s5, p5, 999, true, deps)
	// 對方已在聯盟
	a.AddClan(5)
	handleAllianceInviteResponse(s5, p5, 1, true, deps)
	a.RemoveClan(5)
	// 滿員時加入失敗
	a.AddClan(4)
	handleAllianceInviteResponse(s5, p5, 1, true, deps)

	// LeaveResponse 拒絕與各防呆分支
	handleAllianceLeaveResponse(s5, p5, a.OrderID, false, deps)
	handleAllianceLeaveResponse(s1, member, a.OrderID, true, deps)
	handleAllianceLeaveResponse(s5, p5, a.OrderID, true, deps) // 不在聯盟內
}

func TestDialogBridgeDungeonLookupAndTeleportFallback(t *testing.T) {
	a := &dialogEffectAdapter{}
	a.Teleport(nil, 4, 100, 200, 0)
	p := &world.PlayerInfo{MapID: 0, X: 1, Y: 2}
	a.Teleport(p, 4, 100, 200, 3)
	if p.MapID != 4 || p.X != 100 || p.Y != 200 || p.Heading != 3 || !p.Dirty {
		t.Fatalf("無 session 時 Teleport 應直接更新座標")
	}

	ws := world.NewState()
	deps := &Deps{World: ws, Log: zap.NewNop()}
	wireDialogDungeonLookup(nil)
	wireDialogDungeonLookup(deps)
}

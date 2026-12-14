package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

type partyFlow struct {
	s    *PartySystem
	deps *handler.Deps
	p    []*world.PlayerInfo
	sess []*l1net.Session
}

// newPartyFlow 建立 n 個站在一起的玩家。
func newPartyFlow(t *testing.T, n int) *partyFlow {
	t.Helper()
	deps := newFlowDeps(t)
	f := &partyFlow{s: NewPartySystem(deps), deps: deps}
	for i := range n {
		p, sess := newFlowPlayer(t, deps, int32(i+1), string(rune('A'+i)))
		p.X, p.Y = 33000, 33000
		deps.World.UpdatePosition(p.SessionID, 33000, 33000, 4, 0)
		f.p, f.sess = append(f.p, p), append(f.sess, sess)
	}
	return f
}

// join 讓 i 邀請 j 並同意。
func (f *partyFlow) join(i, j int) {
	f.s.Invite(f.sess[i], f.p[i], f.p[j].CharID, 0)
	f.s.InviteResponse(f.p[j], f.p[i].CharID, true)
}

func (f *partyFlow) members(i int) int {
	party := f.deps.World.Parties.GetParty(f.p[i].CharID)
	if party == nil {
		return 0
	}
	return len(party.Members)
}

func TestPartyLifecycle(t *testing.T) {
	f := newPartyFlow(t, world.MaxPartySize+1)
	a, b, c := f.p[0], f.p[1], f.p[2]

	f.s.Invite(f.sess[0], a, a.CharID, 0)
	f.s.Invite(f.sess[0], a, 999999, 0)
	f.s.Invite(f.sess[0], a, b.CharID, 0)
	f.s.InviteResponse(b, a.CharID, false)
	if f.members(0) != 0 {
		t.Fatal("拒絕不應組隊")
	}
	f.join(0, 1)
	f.s.Invite(f.sess[1], b, c.CharID, 0) // 非隊長不能邀請
	f.s.Invite(f.sess[2], c, b.CharID, 0) // 對方已有隊伍
	if f.members(0) != 2 || !a.PartyLeader || b.PartyID != a.PartyID || c.PendingYesNoData == b.CharID {
		t.Fatalf("人數=%d", f.members(0))
	}
	for j := 2; j <= world.MaxPartySize; j++ {
		f.join(0, j)
	}
	if f.members(0) != world.MaxPartySize || f.p[world.MaxPartySize].PartyID != 0 {
		t.Fatalf("隊伍上限 人數=%d", f.members(0))
	}

	f.s.ShowPartyInfo(f.sess[0], a)
	f.s.RefreshPositions(a)
	f.s.UpdateMiniHP(a)
	f.s.TransferLeader(f.sess[1], b, c.CharID) // 非隊長
	f.s.TransferLeader(f.sess[0], a, a.CharID)
	f.s.TransferLeader(f.sess[0], a, f.p[world.MaxPartySize].CharID) // 不在隊伍
	f.s.TransferLeader(f.sess[0], a, b.CharID)
	if !b.PartyLeader || a.PartyLeader || !f.deps.World.Parties.IsLeader(b.CharID) {
		t.Fatal("隊長應移交給 B")
	}

	f.s.BanishMember(f.sess[0], a, "C") // 已非隊長
	f.s.BanishMember(f.sess[1], b, "不存在")
	f.s.BanishMember(f.sess[1], b, "c")
	if c.PartyID != 0 || f.members(1) != world.MaxPartySize-1 {
		t.Fatalf("踢除後人數=%d", f.members(1))
	}
	f.s.Leave(a)
	if a.PartyID != 0 || f.members(1) != world.MaxPartySize-2 {
		t.Fatalf("退隊後人數=%d", f.members(1))
	}
	f.s.Leave(b) // 隊長離開即解散
	for i, p := range f.p {
		if p.PartyID != 0 || p.PartyLeader || f.members(i) != 0 {
			t.Fatalf("解散後 %s 仍有隊伍狀態", p.Name)
		}
	}
}

func TestPartyOfTwoBreaksUp(t *testing.T) {
	for name, act := range map[string]func(*partyFlow){
		"隊員離開": func(f *partyFlow) { f.s.Leave(f.p[1]) },
		"隊長踢人": func(f *partyFlow) { f.s.BanishMember(f.sess[0], f.p[0], "B") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newPartyFlow(t, 2)
			f.join(0, 1)
			act(f)
			if f.members(0) != 0 || f.members(1) != 0 || f.p[0].PartyID != 0 || f.p[1].PartyID != 0 {
				t.Fatal("只剩一人時應解散")
			}
		})
	}
}

func TestChatParty(t *testing.T) {
	f := newPartyFlow(t, 4)
	chat := f.deps.World.ChatParties
	join := func(i, j int) {
		f.s.ChatInvite(f.sess[i], f.p[i], f.p[j].Name)
		f.s.ChatInviteResponse(f.p[j], f.p[i].CharID, true)
	}
	f.s.ChatInvite(f.sess[0], f.p[0], "不存在")
	f.s.ChatInvite(f.sess[0], f.p[0], "A")
	f.s.ChatInviteResponse(f.p[1], f.p[0].CharID, false)
	f.s.ShowChatPartyInfo(f.sess[0], f.p[0])
	f.s.ChatKick(f.sess[0], f.p[0], "B")
	join(0, 1)
	join(0, 2)
	join(0, 3)
	f.s.ChatInvite(f.sess[1], f.p[1], "D") // 非隊長且對方已在隊伍
	f.s.ShowChatPartyInfo(f.sess[0], f.p[0])
	f.s.ChatKick(f.sess[1], f.p[1], "C")
	f.s.ChatKick(f.sess[0], f.p[0], "A")
	f.s.ChatKick(f.sess[0], f.p[0], "不存在")
	f.s.ChatKick(f.sess[0], f.p[0], "D")
	if chat.IsInParty(f.p[3].CharID) || !chat.IsInParty(f.p[2].CharID) {
		t.Fatal("D 應被踢出")
	}
	f.s.ChatLeave(f.p[2])
	if chat.IsInParty(f.p[2].CharID) {
		t.Fatal("C 應已離開")
	}
	f.s.ChatLeave(f.p[1]) // 只剩兩人時隊員離開即解散
	if chat.IsInParty(f.p[0].CharID) || chat.IsInParty(f.p[1].CharID) {
		t.Fatal("應解散")
	}
	join(0, 1)
	f.s.ChatKick(f.sess[0], f.p[0], "B")
	join(0, 1)
	join(0, 2)
	f.s.ChatLeave(f.p[0]) // 隊長離開即解散
	if chat.IsInParty(f.p[1].CharID) || chat.IsInParty(f.p[2].CharID) {
		t.Fatal("應解散")
	}
}

// 回歸測試

func TestPartyStaleInviteCannotJoinSecondParty(t *testing.T) {
	f := newPartyFlow(t, 3)
	f.s.Invite(f.sess[0], f.p[0], f.p[2].CharID, 0) // A 邀 C，C 尚未回應
	f.join(2, 1)                                    // C 先和 B 組隊
	f.s.InviteResponse(f.p[2], f.p[0].CharID, true) // C 再同意 A
	b := f.deps.World.Parties.GetParty(f.p[1].CharID)
	c := f.deps.World.Parties.GetParty(f.p[2].CharID)
	if b != c {
		t.Fatalf("B 仍與 C 同隊=%+v，C 卻屬於另一隊=%+v", b, c)
	}
}

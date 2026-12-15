package system

// 聊天隊伍的邀請/踢除條件、隊長轉移距離與血盟稱號門檻。

import (
	"testing"
	"unicode/utf8"

	"github.com/l1jgo/server/internal/world"
)

func TestChatPartyInviteKickAndTransferRules(t *testing.T) {
	w := newFullWorld(t)
	var ps []*world.PlayerInfo
	for i, name := range []string{"甲", "乙", "丙", "丁"} {
		ps = append(ps, w.player(t, int32(i+1), name))
	}
	a, b, c, d := ps[0], ps[1], ps[2], ps[3]
	s := NewPartySystem(w.deps)
	chats := w.deps.World.ChatParties
	invite := func(from, to *world.PlayerInfo) {
		to.PendingYesNoType = 0
		s.ChatInvite(from.Session, from, to.Name)
	}
	accept := func(who, inviter *world.PlayerInfo) { s.ChatInviteResponse(who, inviter.CharID, true) }

	s.ChatInvite(a.Session, a, "沒有")
	s.ChatInvite(a.Session, a, a.Name)
	s.ChatKick(a.Session, a, b.Name)
	invite(a, b)
	accept(b, a)
	invite(a, c)
	accept(c, a)
	if !chats.IsInParty(b.CharID) || !chats.IsInParty(c.CharID) {
		t.Fatal("應組成聊天隊伍")
	}
	invite(b, d)
	if d.PendingYesNoType != 0 {
		t.Fatal("非隊長不可邀請")
	}
	invite(d, b)
	if b.PendingYesNoType != 0 {
		t.Fatal("不可邀請已在隊伍中的人")
	}
	accept(b, d)
	s.ChatInviteResponse(d, 999999, true)
	s.ChatInviteResponse(d, a.CharID, false)
	s.ChatInviteResponse(d, 999999, false)
	if chats.IsInParty(d.CharID) {
		t.Fatal("拒絕後不應入隊")
	}
	for _, target := range []string{b.Name, "沒有"} {
		s.ChatKick(b.Session, b, target)
	}
	s.ChatKick(a.Session, a, "沒有")
	s.ChatKick(a.Session, a, a.Name)
	s.ChatKick(a.Session, a, d.Name)
	if len(chats.GetParty(a.CharID).Members) != 3 {
		t.Fatal("無效的踢除不可改變隊伍")
	}
	s.ShowChatPartyInfo(d.Session, d)
	s.ShowChatPartyInfo(a.Session, a)
	s.ChatLeave(c)
	s.ChatLeave(b)
	s.ChatLeave(b)
	if chats.IsInParty(a.CharID) {
		t.Fatal("剩一人應解散")
	}

	// 一般隊伍
	s.TransferLeader(a.Session, a, b.CharID)
	s.Invite(a.Session, a, b.CharID, 1)
	s.InviteResponse(b, a.CharID, true)
	s.TransferLeader(b.Session, b, a.CharID)
	s.TransferLeader(a.Session, a, 999999)
	s.TransferLeader(a.Session, a, d.CharID)
	b.X += 40
	s.TransferLeader(a.Session, a, b.CharID)
	if !w.deps.World.Parties.IsLeader(a.CharID) {
		t.Fatal("超出畫面不可轉移")
	}
	s.BanishMember(a.Session, a, "沒有")
	s.BanishMember(b.Session, b, a.Name)
	s.ShowPartyInfo(d.Session, d)
}

func TestClanTitleLevelGateAndLength(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	s := NewClanSystem(w.deps)
	long := "一二三四五六七八九十一二三四五六七八九十"
	for _, self := range []bool{false, true} {
		w.deps.Config.Character.ChangeTitleByOneself = self
		for _, level := range []int16{1, 20, 60} {
			p.Level, p.Title = level, ""
			s.SetTitle(p.Session, p, p.Name, long)
			if utf8.RuneCountInString(p.Title) > 16 || !utf8.ValidString(p.Title) {
				t.Fatalf("稱號=%q", p.Title)
			}
			if level < 10 && p.Title != "" {
				t.Fatal("等級不足不可設定")
			}
			s.SetTitle(p.Session, p, "沒有", "x")
		}
	}
}

// 加入血盟只會詢問 3 格內最近的盟主或守護騎士；一般盟員、太遠的盟主都不算。
func TestClanJoinRequestPicksNearestLeader(t *testing.T) {
	f := newClanFlow(t)
	far, sf := f.member(t, "遠王", 0)
	near, sn := f.member(t, "近王", 0)
	farClan := f.found(t, far, sf, "遠盟")
	f.found(t, near, sn, "近盟")
	rookie, sr := f.member(t, "新人", 1)
	joiner, sj := f.member(t, "申請", 1)
	f.deps.World.UpdatePosition(far.SessionID, 33000, 33000, 4, 0)
	f.deps.World.UpdatePosition(near.SessionID, 33001, 33001, 4, 0)
	// 一般盟員站最近也不能收申請
	farClan.Members[rookie.CharID] = &world.ClanMember{CharID: rookie.CharID, CharName: "新人", Rank: world.ClanRankPublic}
	rookie.ClanID = far.ClanID
	f.deps.World.UpdatePosition(rookie.SessionID, 32999, 33000, 4, 0)
	_ = sr
	// 一個不存在於血盟成員表的玩家與無血盟玩家都被略過
	ghost, _ := f.member(t, "幽靈", 1)
	ghost.ClanID = far.ClanID
	f.deps.World.UpdatePosition(ghost.SessionID, 32999, 33001, 4, 0)

	f.deps.World.UpdatePosition(joiner.SessionID, 32999, 32997, 4, 0) // dx=-1、dy=-3 → 距離取 dy
	f.s.JoinRequest(sj, joiner)
	if near.PendingYesNoType != 0 || far.PendingYesNoType != 97 {
		t.Fatalf("距離 %d 與 %d：遠王=%d 近王=%d", chebyshevDist(joiner.X, joiner.Y, far.X, far.Y), chebyshevDist(joiner.X, joiner.Y, near.X, near.Y), far.PendingYesNoType, near.PendingYesNoType)
	}
	far.PendingYesNoType = 0
	f.deps.World.UpdatePosition(joiner.SessionID, 33002, 33001, 4, 0) // 兩位盟主都在 3 格內，取較近的
	f.s.JoinRequest(sj, joiner)
	if near.PendingYesNoType != 97 || far.PendingYesNoType != 0 {
		t.Fatalf("應詢問較近的盟主：遠王=%d 近王=%d", far.PendingYesNoType, near.PendingYesNoType)
	}
	near.PendingYesNoType = 0
	f.deps.World.UpdatePosition(joiner.SessionID, 33010, 33010, 4, 0)
	f.s.JoinRequest(sj, joiner)
	if near.PendingYesNoType != 0 || far.PendingYesNoType != 0 {
		t.Fatal("超過 3 格不應詢問")
	}
}

// 隊長離線或已不在隊伍裡時，隊伍資訊、踢除與邀請都要安靜地結束。
func TestPartyOperationsWithMissingMembers(t *testing.T) {
	w := newFullWorld(t)
	var ps []*world.PlayerInfo
	for i, name := range []string{"甲", "乙", "丙", "丁", "戊"} {
		ps = append(ps, w.player(t, int32(i+1), name))
	}
	a, b, c, d, e := ps[0], ps[1], ps[2], ps[3], ps[4]
	s := NewPartySystem(w.deps)
	ws := w.deps.World

	// 沒加入隊伍的人被踢除不會出事
	s.partyKickMember(d)
	s.chatPartyKickMember(d)

	// 一般隊伍：隊長下線後顯示隊伍資訊
	s.Invite(a.Session, a, b.CharID, 1)
	s.InviteResponse(b, a.CharID, true)
	s.Invite(a.Session, a, c.CharID, 1)
	s.InviteResponse(c, a.CharID, true)
	if !ws.Parties.IsInParty(c.CharID) {
		t.Fatal("應組成隊伍")
	}
	s.BanishMember(a.Session, a, d.Name) // 目標不在隊伍
	s.ShowPartyInfo(b.Session, b)
	ws.RemovePlayer(a.SessionID)
	s.ShowPartyInfo(b.Session, b)

	// 聊天隊伍：邀請已滿的隊伍、踢除不在隊伍裡的人
	chats := ws.ChatParties
	party := chats.CreateParty(b.CharID, c.CharID)
	for id := int32(100); len(party.Members) < world.MaxPartySize; id++ {
		chats.AddMember(party.LeaderID, id)
	}
	s.ChatInvite(b.Session, b, e.Name)
	s.ChatInviteResponse(e, b.CharID, true)
	s.ChatKick(b.Session, b, e.Name)
	s.ShowChatPartyInfo(b.Session, b)
	ws.RemovePlayer(b.SessionID)
	s.ShowChatPartyInfo(c.Session, c)
	w.drain()
}

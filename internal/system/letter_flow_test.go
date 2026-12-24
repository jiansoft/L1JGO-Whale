package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

const letterPaper int32 = 40310

// 用信紙寄信不收金幣，寄出才消耗一張，信件進到對方的信箱。
func TestLetterPaper(t *testing.T) {
	s, deps := newMailFlow(t)
	a, sa := newFlowPlayer(t, deps, 1, "甲")
	b, _ := newFlowPlayer(t, deps, 2, "乙")
	paper := give(t, deps, a, letterPaper, 3)
	send := func(to string, wantMsg uint16, wantPaper int32) {
		t.Helper()
		drainSkillTestPackets(sa)
		s.SendLetter(sa, a, paper, to, mailText)
		if got := drainSkillTestPackets(sa); !hasServerMessage(got, wantMsg) || total(a, letterPaper) != wantPaper {
			t.Fatalf("寄給 %s：應有訊息 %d、剩 %d 張，實得 %d 張 %v", to, wantMsg, wantPaper, total(a, letterPaper), got)
		}
	}
	send("乙", 1239, 2)
	if got := inbox(t, deps, b, handler.MailTypeNormal); len(got) != 1 || got[0].Sender != "甲" || string(got[0].Content) != "yo" {
		t.Fatalf("乙應收到信：%+v", got)
	}
	send("查無此人", 109, 2)
	send("乙", 1239, 1)
	send("乙", 1261, 1) // 對方信箱上限 2 封

	repo := deps.MailRepo
	deps.MailRepo = persist.NewMailRepo(closedDB(t))
	send("乙", 3082, 1)
	deps.MailRepo = repo
	newFlowPlayer(t, deps, 3, "丙")
	send("丙", 1239, 0)
}

// 血盟的信紙寄給指定血盟的全體盟員，不限自己的血盟。
func TestClanLetterPaper(t *testing.T) {
	s, deps := newMailFlow(t)
	a, sa := newFlowPlayer(t, deps, 1, "甲")
	b, _ := newFlowPlayer(t, deps, 2, "乙")
	deps.World.Clans.AddClan(&world.ClanInfo{ClanID: 9, ClanName: "月光", Members: map[int32]*world.ClanMember{
		2: {CharID: 2, CharName: "乙"}, 3: {CharID: 3, CharName: "離線丙"},
	}})
	paper := give(t, deps, a, handler.ClanLetterPaper, 1)
	s.SendLetter(sa, a, paper, "不存在", mailText)
	if got := drainSkillTestPackets(sa); !hasServerMessage(got, 434) || total(a, handler.ClanLetterPaper) != 1 {
		t.Fatalf("沒有這個血盟：%v", got)
	}
	s.SendLetter(sa, a, paper, "月光", mailText)
	if got := drainSkillTestPackets(sa); !hasServerMessage(got, 1239) || total(a, handler.ClanLetterPaper) != 0 {
		t.Fatalf("應寄出並消耗信紙：%v", got)
	}
	for _, p := range []*world.PlayerInfo{b, {CharID: 3}} {
		if got := inbox(t, deps, p, handler.MailTypeClan); len(got) != 1 {
			t.Errorf("%d 號盟員應收到 1 封：%+v", p.CharID, got)
		}
	}
}

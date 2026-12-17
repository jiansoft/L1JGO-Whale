package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 血盟信件：寄給全體盟員（含離線）、收件箱滿 50 封的略過、沒有血盟或血盟名稱不符不寄、金幣不足不寄。
func TestClanMail(t *testing.T) {
	s, deps := newMailFlow(t)
	a, sa := newFlowPlayer(t, deps, 1, "甲")
	b, _ := newFlowPlayer(t, deps, 2, "乙")
	outsider, so := newFlowPlayer(t, deps, 4, "外人")
	give(t, deps, a, world.AdenaItemID, 120)

	deps.World.Clans.AddClan(&world.ClanInfo{
		ClanID: 9, ClanName: "月光", LeaderID: 1, Members: map[int32]*world.ClanMember{
			1: {CharID: 1, CharName: "甲", Rank: world.ClanRankPrince},
			2: {CharID: 2, CharName: "乙", Rank: world.ClanRankPublic},
			3: {CharID: 3, CharName: "離線丙", Rank: world.ClanRankPublic},
		},
	})
	a.ClanID, b.ClanID = 9, 9

	s.SendClanMail(so, outsider, "月光", mailText)
	if len(inbox(t, deps, b, handler.MailTypeClan)) != 0 {
		t.Fatal("沒有血盟的人不能寄血盟信")
	}
	s.SendClanMail(sa, a, "別的血盟", mailText)
	if len(inbox(t, deps, b, handler.MailTypeClan)) != 0 || total(a, world.AdenaItemID) != 120 {
		t.Fatal("血盟名稱不符不該寄、不該扣款")
	}

	s.SendClanMail(sa, a, "月光", mailText)
	offline := &world.PlayerInfo{CharID: 3}
	for _, p := range []*world.PlayerInfo{a, b, offline} {
		if got := inbox(t, deps, p, handler.MailTypeClan); len(got) != 1 || got[0].Sender != "甲" {
			t.Fatalf("%d 號盟員應收到 1 封血盟信：%+v", p.CharID, got)
		}
	}
	if len(inbox(t, deps, b, handler.MailTypeNormal)) != 0 {
		t.Fatal("血盟信不該進一般信箱")
	}
	if total(a, world.AdenaItemID) != 70 {
		t.Fatalf("寄信費 50：金幣=%d", total(a, world.AdenaItemID))
	}

	// 收件箱滿了的盟員略過，其他人照收
	for range clanMailMaxPerBox {
		if _, err := deps.MailRepo.Write(t.Context(), &persist.MailRow{
			Type: handler.MailTypeClan, Sender: "甲", Receiver: "乙", InboxID: 2, Subject: []byte{0, 0}, Content: []byte{0},
		}); err != nil {
			t.Fatal(err)
		}
	}
	s.SendClanMail(sa, a, "月光", mailText)
	if got := len(inbox(t, deps, offline, handler.MailTypeClan)); got != 2 {
		t.Fatalf("離線盟員應再收到 1 封，共 2 封：%d", got)
	}
	if got := len(inbox(t, deps, b, handler.MailTypeClan)); got != clanMailMaxPerBox+1 {
		t.Fatalf("乙的血盟信箱已滿不該再增加：%d", got)
	}

	// 金幣不足
	for total(a, world.AdenaItemID) >= 50 {
		chargeMailFee(sa, a, 50)
	}
	before := len(inbox(t, deps, offline, handler.MailTypeClan))
	s.SendClanMail(sa, a, "月光", mailText)
	if len(inbox(t, deps, offline, handler.MailTypeClan)) != before {
		t.Fatal("金幣不足不該寄出")
	}
}

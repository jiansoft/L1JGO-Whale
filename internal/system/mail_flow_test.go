package system

import (
	"context"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

func newMailFlow(t *testing.T) (*MailSystem, *handler.Deps) {
	t.Helper()
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.MailRepo = persist.NewMailRepo(db)
	deps.CharRepo = persist.NewCharacterRepo(db)
	deps.Config.Gameplay.MailSendCost = 50
	deps.Config.Gameplay.MailMaxPerBox = 2
	return NewMailSystem(deps), deps
}

func inbox(t *testing.T, deps *handler.Deps, p *world.PlayerInfo, mailType int16) []persist.MailRow {
	t.Helper()
	mails, err := deps.MailRepo.LoadByInbox(context.Background(), p.CharID, mailType)
	if err != nil {
		t.Fatal(err)
	}
	return mails
}

var mailText = []byte{'h', 'i', 0, 0, 'y', 'o', 0, 0}

func TestMailSendReadStoreDelete(t *testing.T) {
	s, deps := newMailFlow(t)
	a, sa := newFlowPlayer(t, deps, 1, "甲")
	b, sb := newFlowPlayer(t, deps, 2, "乙")
	give(t, deps, a, world.AdenaItemID, 130)

	s.SendMail(sa, a, "乙", mailText)
	s.SendMail(sa, a, "乙", mailText)
	got := inbox(t, deps, b, handler.MailTypeNormal)
	if total(a, world.AdenaItemID) != 30 || len(got) != 2 || len(inbox(t, deps, a, handler.MailTypeNormal)) != 2 {
		t.Fatalf("金=%d 收件=%d", total(a, world.AdenaItemID), len(got))
	}
	s.SendMail(sa, a, "乙", mailText) // 金幣不足
	if len(inbox(t, deps, b, handler.MailTypeNormal)) != 2 || total(a, world.AdenaItemID) != 30 {
		t.Fatal("付不起不可寄出")
	}

	id := got[0].ID
	s.ReadMail(sa, a, id, handler.MailTypeNormal) // 別人的信
	s.DeleteMail(sa, a, id, 0x30)
	s.MoveToStorage(sa, a, id, 0x40)
	s.BulkDelete(sa, a, 0x60, []int32{id, 999999})
	s.ReadMail(sa, a, 999999, handler.MailTypeNormal)
	s.DeleteMail(sa, a, 999999, 0x30)
	s.MoveToStorage(sa, a, 999999, 0x40)
	if got := inbox(t, deps, b, handler.MailTypeNormal); len(got) != 2 || got[0].ReadStatus != 0 {
		t.Fatalf("不可操作他人信件 %+v", got)
	}

	s.ReadMail(sb, b, id, handler.MailTypeNormal)
	if m, err := deps.MailRepo.GetByID(context.Background(), id); err != nil || m.ReadStatus == 0 {
		t.Fatalf("應標記已讀 err=%v", err)
	}
	s.MoveToStorage(sb, b, id, 0x40)
	s.OpenMailbox(sb, b, handler.MailTypeStorage)
	if len(inbox(t, deps, b, handler.MailTypeStorage)) != 1 {
		t.Fatal("應移到保管箱")
	}
	rest := inbox(t, deps, b, handler.MailTypeNormal)
	s.BulkDelete(sb, b, 0x60, []int32{rest[0].ID})
	s.DeleteMail(sb, b, id, 0x32)
	if len(inbox(t, deps, b, handler.MailTypeNormal))+len(inbox(t, deps, b, handler.MailTypeStorage)) != 0 {
		t.Fatal("應全部刪除")
	}
}

func TestMailRecipientChecksAndLimits(t *testing.T) {
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.MailRepo = persist.NewMailRepo(db)
	deps.CharRepo = persist.NewCharacterRepo(db)
	deps.Config.Gameplay.MailSendCost = 50
	deps.Config.Gameplay.MailMaxPerBox = 1
	s := NewMailSystem(deps)
	a, sa := newFlowPlayer(t, deps, 1001, "甲")
	give(t, deps, a, world.AdenaItemID, 1000)

	// 離線收件人從資料庫查
	if _, err := persist.NewAccountRepo(db).Create(context.Background(), "off", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	offline := &persist.CharacterRow{AccountName: "off", Name: "離線者", Level: 1}
	if err := deps.CharRepo.Create(context.Background(), offline); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		n, err := deps.MailRepo.CountByInbox(context.Background(), offline.ID, handler.MailTypeNormal)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	s.SendMail(sa, a, "離線者", mailText)
	s.SendMail(sa, a, "離線者", mailText) // 收件箱已滿
	s.SendMail(sa, a, "查無此人", mailText)
	if count() != 1 {
		t.Fatalf("離線收件=%d", count())
	}
	// 保管箱已滿時不再搬移
	sent := inbox(t, deps, a, handler.MailTypeNormal)
	s.MoveToStorage(sa, a, sent[0].ID, 0x40)
	newFlowPlayer(t, deps, 1002, "乙")
	s.SendMail(sa, a, "乙", mailText)
	sent = inbox(t, deps, a, handler.MailTypeNormal)
	s.MoveToStorage(sa, a, sent[0].ID, 0x40)
	if got := len(inbox(t, deps, a, handler.MailTypeStorage)); got != 1 {
		t.Fatalf("保管箱上限 1，實得 %d", got)
	}
}

func TestParseMailText(t *testing.T) {
	cases := []struct {
		name             string
		raw              []byte
		subject, content string
	}{
		{"完整", mailText, "hi\x00\x00", "yo"},
		{"沒有分隔符", []byte("abcd"), "abcd", ""},
		{"只有主旨分隔", []byte{'a', 'b', 0, 0, 'c', 'd'}, "ab\x00\x00", "cd"},
		{"沒有內文", []byte{'a', 'b', 0, 0}, "ab\x00\x00", "\x00"},
	}
	for _, c := range cases {
		subject, content := parseMailText(c.raw)
		if string(subject) != c.subject || string(content) != c.content {
			t.Errorf("%s: subject=%q content=%q", c.name, subject, content)
		}
	}
}

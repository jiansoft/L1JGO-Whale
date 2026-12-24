package handler_test

import (
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
)

// clientText 把文字轉成客戶端編碼。
func clientText(s string) []byte {
	w := packet.NewWriterWithOpcode(0)
	w.WriteS(s)
	b := w.RawBytes()
	return b[1 : len(b)-1]
}

// 信紙與節慶卡片的封包後面接樣式、收件人與內容；沒有收件人時說明怎麼寫信。
func TestUseLetterPaper(t *testing.T) {
	deps := newServerDeps(t)
	mail := &mailSpy{}
	deps.Mail = mail
	p, sess := newPlayer(t, deps, 1, "甲")
	for _, itemID := range []int32{40310, handler.ClanLetterPaper, 40730, 40731, 40732} {
		paper := give(t, deps, p, itemID, 1)
		handler.HandleUseItem(sess, request(paper.ObjectID, uint16(3), "乙", byte('h'), byte(0), byte(0)), deps)
	}
	if got := strings.Join(mail.calls, ","); got != strings.TrimSuffix(strings.Repeat("letter:乙:3,", 5), ",") {
		t.Fatalf("寄信=%s", got)
	}
	drain(sess)
	paper := give(t, deps, p, 40310, 1)
	drain(sess)
	handler.HandleUseItem(sess, request(paper.ObjectID), deps)
	if pk := drain(sess); len(mail.calls) != 5 || !contains(pk, packet.S_OPCODE_MESSAGE, clientText("/信紙")) {
		t.Fatalf("沒有收件人時應說明：%v", pk)
	}
	deps.Mail = nil
	handler.HandleUseItem(sess, request(paper.ObjectID, uint16(3), "乙"), deps)
}

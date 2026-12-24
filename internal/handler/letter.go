package handler

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ClanLetterPaper 是血盟的信紙，寄給指定血盟的全體盟員。
const ClanLetterPaper int32 = 40311

// isLetterPaper 判斷是否為可以寫信的信紙與節慶卡片。
func isLetterPaper(itemID int32) bool {
	switch itemID {
	case 40310, ClanLetterPaper, 40730, 40731, 40732:
		return true
	}
	return false
}

// useLetterPaper 處理使用信紙，道具編號後面接 [H 樣式][S 收件人][信件內容]（Java: C_ItemUSe）。
func useLetterPaper(sess *net.Session, r *packet.Reader, player *world.PlayerInfo, paper *world.InvItem, deps *Deps) {
	if deps.Mail == nil {
		return
	}
	_ = r.ReadH() // 信紙樣式，信箱沒有對應的顯示方式
	receiver := r.ReadS()
	if receiver == "" {
		SendSystemMessage(sess, "請填寫收件人。沒有出現寫信視窗時，請輸入「/信紙」打開信箱寫信。")
		return
	}
	deps.Mail.SendLetter(sess, player, paper, receiver, r.ReadBytes(r.Remaining()))
}

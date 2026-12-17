package system

import (
	"context"
	"fmt"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// MailSystem 負責信件業務邏輯（讀取/寫入/刪除/搬移、金幣扣除、線上通知）。
// 實作 handler.MailManager 介面。
type MailSystem struct {
	deps *handler.Deps
}

// NewMailSystem 建立信件系統。
func NewMailSystem(deps *handler.Deps) *MailSystem {
	return &MailSystem{deps: deps}
}

// OpenMailbox 從 DB 載入信件並發送列表封包。
func (s *MailSystem) OpenMailbox(sess *net.Session, player *world.PlayerInfo, mailType int16) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	mails, err := s.deps.MailRepo.LoadByInbox(ctx, player.CharID, mailType)
	if err != nil {
		s.deps.Log.Error("讀取信箱失敗", zap.Error(err))
		return
	}

	handler.SendMailList(sess, player, mails, mailType)
}

// ReadMail 讀取信件內容並標記已讀。
func (s *MailSystem) ReadMail(sess *net.Session, player *world.PlayerInfo, mailID int32, mailType int16) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	mail, err := s.deps.MailRepo.GetByID(ctx, mailID)
	if err != nil {
		s.deps.Log.Error("讀取信件失敗", zap.Error(err))
		return
	}
	if mail == nil {
		return
	}

	// 只有信箱擁有者可以讀取
	if mail.InboxID != player.CharID {
		return
	}

	// 標記已讀
	if mail.ReadStatus == 0 {
		if err := s.deps.MailRepo.SetReadStatus(ctx, mailID); err != nil {
			s.deps.Log.Error("標記信件已讀失敗", zap.Error(err))
		}
	}

	// 發送內容
	readType := byte(0x10) + byte(mailType)
	handler.SendMailContent(sess, mailID, readType, mail.Content)
}

// SendMail 寄出一封一般信件。
func (s *MailSystem) SendMail(sess *net.Session, player *world.PlayerInfo, receiverName string, rawText []byte) {
	// 解析主旨與內文
	subject, content := parseMailText(rawText)

	// 寄信費在信件寫入成功後才收，伺服器端故障不讓玩家損失金幣。
	// Java C_Mail 是先扣款再查收件人，查無此人與信箱已滿照樣收費，這裡保留。
	cost := int32(s.deps.Config.Gameplay.MailSendCost)
	if player.Inv.GetAdena() < cost {
		handler.SendServerMessage(sess, 189) // "金幣不足。"
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 查詢收件人 — 先找線上，再查 DB
	receiver := s.deps.World.GetByName(receiverName)
	var receiverCharID int32

	if receiver != nil {
		receiverCharID = receiver.CharID
	} else {
		// 離線：從 DB 查詢
		charRow, err := s.deps.CharRepo.LoadByName(ctx, receiverName)
		if err != nil {
			s.deps.Log.Error("查詢收件人失敗", zap.Error(err))
			handler.SendMailResult(sess, 0x20, false)
			return
		}
		if charRow == nil {
			chargeMailFee(sess, player, cost)
			handler.SendServerMessage(sess, 109) // "沒有這個人。"
			return
		}
		receiverCharID = charRow.ID
	}

	// 檢查收件箱上限
	count, err := s.deps.MailRepo.CountByInbox(ctx, receiverCharID, handler.MailTypeNormal)
	if err != nil {
		s.deps.Log.Error("查詢收件箱數量失敗", zap.Error(err))
		handler.SendMailResult(sess, 0x20, false)
		return
	}
	if count >= s.deps.Config.Gameplay.MailMaxPerBox {
		chargeMailFee(sess, player, cost)
		handler.SendMailResult(sess, 0x20, false)
		return
	}

	now := time.Now()

	// 寫入寄件備份
	senderMail := &persist.MailRow{
		Type:       handler.MailTypeNormal,
		Sender:     player.Name,
		Receiver:   receiverName,
		Date:       now,
		ReadStatus: 0,
		InboxID:    player.CharID,
		Subject:    subject,
		Content:    content,
	}
	senderMailID, err := s.deps.MailRepo.Write(ctx, senderMail)
	if err != nil {
		s.deps.Log.Error("寫入寄件備份失敗", zap.Error(err))
		handler.SendMailResult(sess, 0x20, false)
		return
	}

	// 寫入收件信
	receiverMail := &persist.MailRow{
		Type:       handler.MailTypeNormal,
		Sender:     player.Name,
		Receiver:   receiverName,
		Date:       now,
		ReadStatus: 0,
		InboxID:    receiverCharID,
		Subject:    subject,
		Content:    content,
	}
	receiverMailID, err := s.deps.MailRepo.Write(ctx, receiverMail)
	if err != nil {
		s.deps.Log.Error("寫入收件信失敗", zap.Error(err))
		handler.SendMailResult(sess, 0x20, false)
		return
	}

	chargeMailFee(sess, player, cost)

	// 通知寄件者（備份）
	handler.SendMailNotify(sess, player.Name, senderMailID, true, subject)

	// 通知收件者（若線上）
	if receiver != nil {
		handler.SendMailNotify(receiver.Session, player.Name, receiverMailID, false, subject)
		// 音效通知（skill sound 1091）
		handler.SendMailSound(receiver.Session, receiver.CharID)
	}

	s.deps.Log.Info(fmt.Sprintf("信件寄出  寄件=%s  收件=%s  senderID=%d  receiverID=%d",
		player.Name, receiverName, senderMailID, receiverMailID))

	handler.SendMailResult(sess, 0x20, true)
}

// DeleteMail 刪除單封信件。
func (s *MailSystem) DeleteMail(sess *net.Session, player *world.PlayerInfo, mailID int32, subtype byte) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// 驗證所有權
	mail, err := s.deps.MailRepo.GetByID(ctx, mailID)
	if err != nil {
		s.deps.Log.Error("查詢信件失敗", zap.Error(err))
		return
	}
	if mail == nil || mail.InboxID != player.CharID {
		return
	}

	if err := s.deps.MailRepo.Delete(ctx, mailID); err != nil {
		s.deps.Log.Error("刪除信件失敗", zap.Error(err))
		return
	}

	handler.SendMailAck(sess, mailID, subtype)
}

// MoveToStorage 搬移信件至保管箱。
func (s *MailSystem) MoveToStorage(sess *net.Session, player *world.PlayerInfo, mailID int32, subtype byte) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// 驗證所有權
	mail, err := s.deps.MailRepo.GetByID(ctx, mailID)
	if err != nil {
		s.deps.Log.Error("查詢信件失敗", zap.Error(err))
		return
	}
	if mail == nil || mail.InboxID != player.CharID {
		return
	}

	// 檢查保管箱上限
	count, err := s.deps.MailRepo.CountByInbox(ctx, player.CharID, handler.MailTypeStorage)
	if err != nil {
		s.deps.Log.Error("查詢保管箱數量失敗", zap.Error(err))
		return
	}
	if count >= s.deps.Config.Gameplay.MailMaxPerBox {
		return
	}

	if err := s.deps.MailRepo.SetType(ctx, mailID, handler.MailTypeStorage); err != nil {
		s.deps.Log.Error("移動信件至保管箱失敗", zap.Error(err))
		return
	}

	handler.SendMailAck(sess, mailID, 0x40)
}

// BulkDelete 批次刪除信件。
func (s *MailSystem) BulkDelete(sess *net.Session, player *world.PlayerInfo, subtype byte, mailIDs []int32) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// subtype 對應刪除確認類型：0x60→0x30, 0x61→0x31, 0x62→0x32
	deleteAckType := subtype - 0x30

	for _, mailID := range mailIDs {
		// 驗證所有權
		mail, err := s.deps.MailRepo.GetByID(ctx, mailID)
		if err != nil {
			s.deps.Log.Error("批次刪除查詢失敗", zap.Error(err))
			continue
		}
		if mail == nil || mail.InboxID != player.CharID {
			continue
		}

		if err := s.deps.MailRepo.Delete(ctx, mailID); err != nil {
			s.deps.Log.Error("批次刪除信件失敗", zap.Error(err))
			continue
		}

		handler.SendMailAck(sess, mailID, deleteAckType)
	}
}

// --- 輔助函式 ---

// chargeMailFee 扣除寄信費，金幣用完時移除整疊。
func chargeMailFee(sess *net.Session, player *world.PlayerInfo, cost int32) {
	adena := player.Inv.FindByItemID(world.AdenaItemID)
	if adena == nil || cost <= 0 {
		return
	}
	player.Dirty = true
	if adena.Count <= cost {
		player.Inv.RemoveItem(adena.ObjectID, adena.Count)
		handler.SendRemoveInventoryItem(sess, adena.ObjectID)
		return
	}
	adena.Count -= cost
	handler.SendItemCountUpdate(sess, adena)
}

// parseMailText 拆分原始信件 bytes 為主旨和內文。
// 客戶端格式: [subject bytes][0x00 0x00][content bytes][0x00 0x00]
// 回傳主旨（含尾部 0x0000）和內文 bytes。
func parseMailText(raw []byte) (subject, content []byte) {
	sp1 := -1
	sp2 := -1

	// 以 2-byte 邊界掃描雙 null 分隔符
	for i := 0; i+1 < len(raw); i += 2 {
		if raw[i] == 0 && raw[i+1] == 0 {
			if sp1 < 0 {
				sp1 = i
			} else if sp2 < 0 {
				sp2 = i
				break
			}
		}
	}

	if sp1 < 0 {
		// 找不到分隔符：整段視為主旨
		return raw, nil
	}

	// 主旨包含分隔符（sp1 + 2 bytes）
	subject = raw[:sp1+2]

	if sp2 > sp1 {
		content = raw[sp1+2 : sp2]
	} else if sp1+2 < len(raw) {
		content = raw[sp1+2:]
	} else {
		content = []byte{0}
	}

	return subject, content
}

// clanMailMaxPerBox 是每位盟員血盟信箱的上限（Java C_Mail：血盟信 50 封、一般信 40 封）。
const clanMailMaxPerBox = 50

// SendClanMail 寄出血盟信件給全體盟員（含離線）。
// Java: C_Mail type 0x21 — 沒有血盟回覆 1262；收件箱滿 50 封的盟員略過；線上盟員收到新的信箱列表與音效。
// 寄信費與一般信件相同，伺服器端故障或沒有任何人收到時不收費。
func (s *MailSystem) SendClanMail(sess *net.Session, player *world.PlayerInfo, clanName string, rawText []byte) {
	if player.ClanID == 0 {
		handler.SendServerMessage(sess, 1262) // 沒有加入血盟
		return
	}
	clan := s.deps.World.Clans.GetClan(player.ClanID)
	// Java 直接拿客戶端給的血盟名稱查血盟；這裡只允許寄給自己的血盟。
	if clan == nil || clan.ClanName != clanName {
		return
	}
	cost := int32(s.deps.Config.Gameplay.MailSendCost)
	if player.Inv.GetAdena() < cost {
		handler.SendServerMessage(sess, 189) // 金幣不足
		return
	}

	subject, content := parseMailText(rawText)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	now := time.Now()
	sent := 0
	for _, m := range clan.Members {
		count, err := s.deps.MailRepo.CountByInbox(ctx, m.CharID, handler.MailTypeClan)
		if err != nil {
			s.deps.Log.Error("查詢血盟信箱數量失敗", zap.Error(err))
			continue
		}
		if count >= clanMailMaxPerBox {
			continue
		}
		_, err = s.deps.MailRepo.Write(ctx, &persist.MailRow{
			Type: handler.MailTypeClan, Sender: player.Name, Receiver: m.CharName,
			Date: now, InboxID: m.CharID, Subject: subject, Content: content,
		})
		if err != nil {
			s.deps.Log.Error("寫入血盟信件失敗", zap.Error(err))
			continue
		}
		sent++
		if online := s.deps.World.GetByCharID(m.CharID); online != nil {
			s.OpenMailbox(online.Session, online, handler.MailTypeClan)
			handler.SendMailSound(online.Session, online.CharID)
		}
	}
	if sent > 0 {
		chargeMailFee(sess, player, cost)
	}
	s.deps.Log.Info(fmt.Sprintf("血盟信件寄出  寄件=%s  血盟=%s  收件人數=%d", player.Name, clanName, sent))
}

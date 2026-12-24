package handler

import (
	"context"
	"fmt"
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// --- 聯盟系統（Alliance） ---
// Java: L1Alliance, ClanAllianceTable, S_ChatClanAlliance
// 最多 4 個血盟組成聯盟；聯盟聊天 chatType=15

// ChatAlliance 聯盟聊天 type（Java: chatType_15）
const ChatAlliance = 15

// AllianceInfo 聯盟記憶體結構。
type AllianceInfo struct {
	OrderID int32    // character_alliance.order_id
	ClanIDs [4]int32 // 最多 4 個血盟 ID（0 表示空位）
}

// ClanCount 回傳聯盟中的血盟數量。
func (a *AllianceInfo) ClanCount() int {
	n := 0
	for _, id := range a.ClanIDs {
		if id != 0 {
			n++
		}
	}
	return n
}

// Contains 檢查聯盟是否包含指定血盟。
func (a *AllianceInfo) Contains(clanID int32) bool {
	for _, id := range a.ClanIDs {
		if id == clanID {
			return true
		}
	}
	return false
}

// AddClan 將血盟加入聯盟（最多 4 個）。已存在回傳 true；已滿回傳 false。
func (a *AllianceInfo) AddClan(clanID int32) bool {
	if clanID == 0 {
		return false
	}
	if a.Contains(clanID) {
		return true
	}
	for i, id := range a.ClanIDs {
		if id == 0 {
			a.ClanIDs[i] = clanID
			return true
		}
	}
	return false
}

// RemoveClan 從聯盟移除指定血盟。
func (a *AllianceInfo) RemoveClan(clanID int32) bool {
	for i, id := range a.ClanIDs {
		if id == clanID {
			a.ClanIDs[i] = 0
			return true
		}
	}
	return false
}

// AllianceManager 管理所有聯盟的記憶體快取。
type AllianceManager struct {
	alliances   map[int32]*AllianceInfo // orderID → alliance
	nextOrderID int32
}

// NewAllianceManager 建構聯盟管理器。
func NewAllianceManager() *AllianceManager {
	return &AllianceManager{
		alliances:   make(map[int32]*AllianceInfo),
		nextOrderID: 1,
	}
}

// AddAlliance 加入聯盟到管理器。
func (m *AllianceManager) AddAlliance(a *AllianceInfo) {
	m.alliances[a.OrderID] = a
	if a.OrderID >= m.nextOrderID {
		m.nextOrderID = a.OrderID + 1
	}
}

// NextOrderID 配置新的聯盟 orderID。
func (m *AllianceManager) NextOrderID() int32 {
	id := m.nextOrderID
	m.nextOrderID++
	return id
}

// GetAllianceByClan 查找血盟所屬的聯盟。
func (m *AllianceManager) GetAllianceByClan(clanID int32) *AllianceInfo {
	for _, a := range m.alliances {
		if a.Contains(clanID) {
			return a
		}
	}
	return nil
}

// RemoveAlliance 移除聯盟。
func (m *AllianceManager) RemoveAlliance(orderID int32) {
	delete(m.alliances, orderID)
}

// handleAllianceChat 處理聯盟聊天（chatType=15）。
// Java: C_Chat.chatType_15() → S_ChatClanAlliance → 發送給聯盟全體成員
func handleAllianceChat(sess *net.Session, player *world.PlayerInfo, text string, deps *Deps) {
	if player.ClanID == 0 {
		return
	}

	if deps.Alliances == nil {
		return
	}

	alliance := deps.Alliances.GetAllianceByClan(player.ClanID)
	if alliance == nil {
		SendServerMessage(sess, 1233) // "你的血盟沒有參加聯盟"
		return
	}

	// 聊天內容格式（Java: S_ChatClanAlliance）
	clan := deps.World.Clans.GetClan(player.ClanID)
	clanName := ""
	if clan != nil {
		clanName = clan.ClanName
	}
	msg := fmt.Sprintf("[%s][%s] %s", clanName, player.Name, text)

	// 建構封包：S_SAY (opcode 81) type 15
	// Java: S_ChatClanAlliance — writeC(opcode) + writeC(0x0f) + writeD(id) + writeS(msg)
	senderID := player.CharID
	if player.Invisible {
		senderID = 0
	}

	// 發送給聯盟中所有血盟的線上成員（排除發送者）
	for _, clanID := range alliance.ClanIDs {
		if clanID == 0 {
			continue
		}
		allianceClan := deps.World.Clans.GetClan(clanID)
		if allianceClan == nil {
			continue
		}
		for charID := range allianceClan.Members {
			member := deps.World.GetByCharID(charID)
			if member != nil && member.CharID != player.CharID {
				sendAllianceChat(member.Session, senderID, msg)
			}
		}
	}
	deps.logChat(player, ChatAlliance, "", text)

	// 也發送給自己
	sendAllianceChat(sess, senderID, msg)
}

// sendAllianceChat 發送聯盟聊天封包。
// Java: S_ChatClanAlliance → S_OPCODE_NORMALCHAT + type=15
func sendAllianceChat(sess *net.Session, senderID int32, msg string) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_SAY)
	w.WriteC(ChatAlliance) // chatType = 15
	w.WriteD(senderID)
	w.WriteS(msg)
	sess.Send(w.Bytes())
}

// handleAllianceQuery 處理聯盟查詢（C_Rank data=2）。
// Java: C_Rank case 2 → S_PacketBox(PLEDGE_UNION, nameString)
func handleAllianceQuery(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if player.ClanID == 0 {
		SendServerMessage(sess, 1233) // "你的血盟沒有參加聯盟"
		return
	}

	if deps.Alliances == nil {
		SendServerMessage(sess, 1233)
		return
	}

	alliance := deps.Alliances.GetAllianceByClan(player.ClanID)
	if alliance == nil {
		SendServerMessage(sess, 1233)
		return
	}

	// 組合聯盟中其他血盟的名稱
	var names string
	for _, clanID := range alliance.ClanIDs {
		if clanID == 0 || clanID == player.ClanID {
			continue
		}
		c := deps.World.Clans.GetClan(clanID)
		if c != nil {
			if names != "" {
				names += " "
			}
			names += c.ClanName
		}
	}

	// Java: S_PacketBox(S_PacketBox.CYCLOPEDIA_ALLY = 0x61, names)
	// S_OPCODE_EVENT(250) + type 0x61(97) + writeS(names)
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteH(97) // CYCLOPEDIA_ALLY / PLEDGE_UNION
	w.WriteS(names)
	sess.Send(w.Bytes())
}

// handleAllianceInvite 處理聯盟邀請（C_Rank data=3）。
// 面對面找對方盟主，送出 S_Message_YN(223) 等待對方回應。
func handleAllianceInvite(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if player.ClanID == 0 || deps.Alliances == nil {
		return
	}
	clan := deps.World.Clans.GetClan(player.ClanID)
	if clan == nil || clan.LeaderID != player.CharID {
		SendServerMessage(sess, 518) // "只有君主可以使用此功能"
		return
	}

	target := findFaceToFace(player, deps)
	if target == nil || target.Session == nil {
		SendServerMessage(sess, 93) // "那裡沒有人"
		return
	}
	if target.ClanID == 0 || target.ClanID == player.ClanID {
		return
	}
	targetClan := deps.World.Clans.GetClan(target.ClanID)
	if targetClan == nil || targetClan.LeaderID != target.CharID {
		SendServerMessage(sess, 93)
		return
	}
	if deps.Alliances.GetAllianceByClan(target.ClanID) != nil {
		SendServerMessage(sess, 1201) // 對方已參加聯盟
		return
	}
	if existing := deps.Alliances.GetAllianceByClan(player.ClanID); existing != nil && existing.ClanCount() >= 4 {
		SendServerMessage(sess, 1202) // 聯盟血盟數已達上限
		return
	}
	if target.PendingYesNoType != 0 {
		return
	}

	target.PendingYesNoType = 223
	target.PendingYesNoData = player.ClanID
	sendYesNoDialog(target.Session, 223, clan.ClanName)
}

// handleAllianceInviteResponse 處理聯盟邀請的 Y/N 回應（C_Attr case 223）。
func handleAllianceInviteResponse(sess *net.Session, player *world.PlayerInfo, inviterClanID int32, accepted bool, deps *Deps) {
	if !accepted || inviterClanID == 0 || deps.Alliances == nil || player.ClanID == 0 {
		return
	}
	if player.ClanID == inviterClanID {
		return
	}
	inviterClan := deps.World.Clans.GetClan(inviterClanID)
	targetClan := deps.World.Clans.GetClan(player.ClanID)
	if inviterClan == nil || targetClan == nil || targetClan.LeaderID != player.CharID {
		return
	}
	if deps.Alliances.GetAllianceByClan(player.ClanID) != nil {
		SendServerMessage(sess, 1201)
		return
	}

	alliance := deps.Alliances.GetAllianceByClan(inviterClanID)
	isNew := alliance == nil
	if isNew {
		var clanIDs [4]int32
		clanIDs[0] = inviterClanID
		clanIDs[1] = player.ClanID
		orderID := deps.Alliances.NextOrderID()
		if deps.AllianceRepo != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			dbID, err := deps.AllianceRepo.Create(ctx, clanIDs)
			cancel()
			if err != nil {
				if deps.Log != nil {
					deps.Log.Error("建立聯盟寫入資料庫失敗", zap.Error(err))
				}
				return
			}
			orderID = dbID
		}
		alliance = &AllianceInfo{
			OrderID: orderID,
			ClanIDs: clanIDs,
		}
		deps.Alliances.AddAlliance(alliance)
		SendServerMessage(sess, 1200) // 成功加入聯盟
		return
	}
	nextIDs := alliance.ClanIDs
	added := false
	for i, id := range nextIDs {
		if id == 0 {
			nextIDs[i] = player.ClanID
			added = true
			break
		}
	}
	if !added {
		SendServerMessage(sess, 1202)
		return
	}
	if deps.AllianceRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := deps.AllianceRepo.Update(ctx, alliance.OrderID, nextIDs)
		cancel()
		if err != nil {
			if deps.Log != nil {
				deps.Log.Error("加入聯盟更新資料庫失敗", zap.Int32("order_id", alliance.OrderID), zap.Error(err))
			}
			return
		}
	}
	alliance.ClanIDs = nextIDs
	SendServerMessage(sess, 1200) // 成功加入聯盟
}

// handleAllianceLeave 處理退出聯盟（C_Rank data=4）。
// 送出 S_Message_YN(1210) 確認後由 handleAllianceLeaveResponse 移除。
func handleAllianceLeave(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if player.ClanID == 0 {
		return
	}
	clan := deps.World.Clans.GetClan(player.ClanID)
	if clan == nil || clan.LeaderID != player.CharID {
		SendServerMessage(sess, 518) // "只有君主可以使用此功能"
		return
	}

	if deps.Alliances == nil {
		return
	}

	alliance := deps.Alliances.GetAllianceByClan(player.ClanID)
	if alliance == nil {
		SendServerMessage(sess, 1233) // "你的血盟沒有參加聯盟"
		return
	}

	player.PendingYesNoType = 1210
	player.PendingYesNoData = alliance.OrderID
	sendYesNoDialog(sess, 1210)
}

// handleAllianceLeaveResponse 處理退出聯盟的 Y/N 回應（C_Attr case 1210）。
func handleAllianceLeaveResponse(sess *net.Session, player *world.PlayerInfo, _ int32, accepted bool, deps *Deps) {
	if !accepted || deps.Alliances == nil || player.ClanID == 0 {
		return
	}
	clan := deps.World.Clans.GetClan(player.ClanID)
	if clan == nil || clan.LeaderID != player.CharID {
		SendServerMessage(sess, 518)
		return
	}
	alliance := deps.Alliances.GetAllianceByClan(player.ClanID)
	if alliance == nil {
		return
	}
	nextIDs := alliance.ClanIDs
	count := 0
	for i, id := range nextIDs {
		if id == player.ClanID {
			nextIDs[i] = 0
		} else if id != 0 {
			count++
		}
	}
	if deps.AllianceRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var err error
		if count <= 1 {
			err = deps.AllianceRepo.Delete(ctx, alliance.OrderID)
		} else {
			err = deps.AllianceRepo.Update(ctx, alliance.OrderID, nextIDs)
		}
		cancel()
		if err != nil {
			if deps.Log != nil {
				deps.Log.Error("退出聯盟更新資料庫失敗", zap.Int32("order_id", alliance.OrderID), zap.Error(err))
			}
			return
		}
	}
	alliance.ClanIDs = nextIDs
	if count <= 1 {
		deps.Alliances.RemoveAlliance(alliance.OrderID)
	}
	SendServerMessage(sess, 1204) // 已退出聯盟
}

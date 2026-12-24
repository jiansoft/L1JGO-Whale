package handler

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"go.uber.org/zap"
)

// HandleChangeChar processes C_REQUEST_ROLL (opcode 7).
// Returns the player to the character select screen and resends the character list.
// Java: C_NewCharSelect — 先發送 UI 清理封包，再登出，最後發送 LOGOUT 封包。
func HandleChangeChar(sess *net.Session, _ *packet.Reader, deps *Deps) {
	player := deps.World.GetBySession(sess.ID)
	// Java C_NewCharSelect: 先發送 UI 清理封包再登出
	if player != nil {
		SendChangeName(sess, player.CharID, player.Name)
		sendUpdateER(sess, 0)
		sendDodgeIcon(sess, byte(max(0, player.Dodge)))
	}

	// Java: quitGame() 先清理 + 儲存，最後才發送 LOGOUT。
	// 與斷線共用同一套收拾流程：同伴、交易、隊伍、副本、倉庫鎖與存檔。
	if deps.WorldLeaver != nil {
		deps.WorldLeaver.LeaveWorld(sess)
	} else if player != nil {
		deps.Log.Error("未設定 WorldLeaver，切換角色無法存檔", zap.String("name", player.Name))
		deps.World.RemovePlayer(sess.ID)
	}

	// Java: quitGame() 完成後才發送 LOGOUT 封包（S_PacketBoxSelect）
	sendPacketBoxLogout(sess)

	sess.CharName = ""
	sess.SetState(packet.StateAuthenticated)
	// 注意：不主動推送角色列表。
	// Java 在此等待客戶端收到 LOGOUT 後自動發送 C_CommonClick (opcode 16)，
	// 再由 HandleCommonClick 回應角色列表。
}

// sendPacketBoxLogout sends S_PacketBoxSelect (opcode 250) subcode 42 — 告知客戶端返回選角畫面。
// Java: S_PacketBoxSelect — writeC(opcode) + writeC(42) + 6×writeC(0)。
func sendPacketBoxLogout(sess *net.Session) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(42) // subcode: LOGOUT
	w.WriteC(0)
	w.WriteC(0)
	w.WriteC(0)
	w.WriteC(0)
	w.WriteC(0)
	w.WriteC(0)
	sess.Send(w.Bytes())
}

// SendChangeName sends S_ChangeName (opcode 46) — 重設角色名稱顯示。
// Java C_NewCharSelect: S_ChangeName(pc, false) — 清理 UI 狀態。
func SendChangeName(sess *net.Session, charID int32, name string) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CHANGENAME)
	w.WriteD(charID)
	w.WriteS(name)
	sess.Send(w.Bytes())
}

// sendUpdateER sends S_PacketBox(UPDATE_ER) (opcode 250, subcode 132) — 更新迴避率。
// Java C_NewCharSelect: S_PacketBox(UPDATE_ER, pc.getEr())。
func sendUpdateER(sess *net.Session, er int16) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(132) // UPDATE_ER
	w.WriteH(uint16(er))
	sess.Send(w.Bytes())
}

// sendDodgeIcon sends S_PacketBoxIcon1(true, dodge) (opcode 250, subcode 0x58) — 閃避率圖示。
// Java C_NewCharSelect: S_PacketBoxIcon1(true, pc.get_dodge())。
func sendDodgeIcon(sess *net.Session, dodge byte) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(0x58) // _dodge_up
	w.WriteC(dodge)
	sess.Send(w.Bytes())
}

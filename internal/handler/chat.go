package handler

import (
	"fmt"
	"strings"
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// Chat type constants matching Java C_Chat.
const (
	ChatNormal  = 0
	ChatWhisper = 1 // 只用在聊天紀錄，密語走 C_TELL
	ChatShout   = 2
	ChatWorld   = 3
	ChatClan    = 4
	ChatParty   = 11
	ChatTrade   = 12
	ChatBuddy   = 14 // 聊天組隊
	// ChatOfficer 是聯合血盟的幹部頻道，ChatClanNotice 是盟主對全盟的公告。
	ChatOfficer    = 13
	ChatClanNotice = 17
	// ChatAlliance 定義在 alliance.go（= 15）
)

// HandleChat processes C_CHAT (opcode 40) — multi-channel chat.
func HandleChat(sess *net.Session, r *packet.Reader, deps *Deps) {
	chatType := r.ReadC()
	text := r.ReadS()

	if text == "" {
		return
	}

	player := deps.World.GetBySession(sess.ID)
	if player == nil {
		return
	}

	// GM commands: intercept "." prefix in normal chat
	if chatType == ChatNormal && HandleGMCommand(sess, player, text, deps) {
		return
	}

	// 一般頻道打 $ 開頭是在交易頻道說話（Java: C_Chat，客戶端不會自己換頻道）
	if chatType == ChatNormal && strings.HasPrefix(text, "$") {
		if chatType, text = ChatTrade, text[1:]; text == "" {
			return
		}
	}

	// 浮動傷害數字開關（Java: C_Chat 攔截 "dmg" / "DMG" 切換 is_attack_view）
	if chatType == ChatNormal && (text == "dmg" || text == "DMG") {
		if !damageNumbersEnabled(deps) {
			SendSystemMessage(sess, "伺服器已關閉傷害數字")
			return
		}
		player.AttackView = !player.AttackView
		if player.AttackView {
			SendSystemMessage(sess, "傷害數字：開啟")
		} else {
			SendSystemMessage(sess, "傷害數字：關閉")
		}
		return
	}

	if player.Silenced { // 沉默中什麼頻道都不能說話，密語不受影響
		return
	}
	if refuseBanned(sess, player) {
		return
	}
	defer checkFlood(sess, player, time.Now())

	deps.Log.Debug("C_Chat",
		zap.String("player", player.Name),
		zap.Uint8("type", chatType),
		zap.String("text", text),
	)

	switch chatType {
	case ChatNormal:
		// Normal chat: broadcast to nearby players via S_SAY (opcode 81)
		msg := fmt.Sprintf("%s: %s", player.Name, text)
		sendNormalChat(sess, speakerID(player), msg)
		nearby := deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, sess.ID, player.ShowID)
		for _, other := range nearby {
			if !IsExcluded(other, player.Name) {
				sendNormalChat(other.Session, speakerID(player), msg)
			}
		}
		mimicsRepeat(player, text, ChatNormal, deps)
		deps.logChat(player, ChatNormal, "", text)

	case ChatShout:
		// Shout: wider range chat via S_SAY (opcode 81) type 2
		msg := fmt.Sprintf("<%s> %s", player.Name, text)
		sendShoutChat(sess, speakerID(player), msg, player.X, player.Y)
		nearby := deps.World.GetNearbyPlayersInShowRange(player.X, player.Y, player.MapID, sess.ID, player.ShowID, 50)
		for _, other := range nearby {
			if !IsExcluded(other, player.Name) {
				sendShoutChat(other.Session, speakerID(player), msg, player.X, player.Y)
			}
		}
		mimicsRepeat(player, text, ChatShout, deps)
		deps.logChat(player, ChatShout, "", text)

	case ChatWorld:
		if !payGlobalChat(sess, player, deps) {
			return
		}

		// World/Global chat: all players via S_MESSAGE (opcode 243)
		msg := fmt.Sprintf("[%s] %s", player.Name, text)
		sendGlobalChat(sess, ChatWorld, msg)
		deps.World.AllPlayers(func(other *world.PlayerInfo) {
			if other.SessionID != sess.ID && listens(other, player, other.ChannelsOff.World) {
				sendGlobalChat(other.Session, ChatWorld, msg)
			}
		})
		deps.logChat(player, ChatWorld, "", text)

	case ChatTrade:
		if !payGlobalChat(sess, player, deps) {
			return
		}
		// Trade chat: all players via S_MESSAGE (opcode 243)
		msg := fmt.Sprintf("[%s] %s", player.Name, text)
		sendGlobalChat(sess, ChatTrade, msg)
		deps.World.AllPlayers(func(other *world.PlayerInfo) {
			if other.SessionID != sess.ID && listens(other, player, other.ChannelsOff.Trade) {
				sendGlobalChat(other.Session, ChatTrade, msg)
			}
		})
		deps.logChat(player, ChatTrade, "", text)

	case ChatClan:
		// Clan chat: send to all online clan members
		if sendToClan(player, fmt.Sprintf("{%s} %s", player.Name, text), ChatClan, deps, func(m *world.PlayerInfo) bool {
			return listens(m, player, m.ChannelsOff.Clan)
		}) {
			deps.logChat(player, ChatClan, "", text)
		}

	case ChatOfficer:
		// 幹部頻道：聯合血盟的幹部與守護騎士互通，用血盟頻道的顏色顯示（Java C_Chat 13）。
		// 一般血盟的君主不在內，與 l1j-tw 相同。
		if !hearsOfficerChat(player.ClanRank) {
			return
		}
		if sendToClan(player, fmt.Sprintf("{{%s}} %s", player.Name, text), ChatClan, deps, func(m *world.PlayerInfo) bool {
			return hearsOfficerChat(m.ClanRank) && !IsExcluded(m, player.Name)
		}) {
			deps.logChat(player, ChatOfficer, "", text)
		}

	case ChatClanNotice:
		// 盟主公告：全盟都收得到，封鎖名單也擋不住（Java C_Chat 17）
		if !world.IsClanLord(player.ClanRank) {
			return
		}
		if sendToClan(player, fmt.Sprintf("{%s}%s", player.Name, text), ChatClanNotice, deps, nil) {
			deps.logChat(player, ChatClanNotice, "", text)
		}

	case ChatParty:
		// Party chat: send to all party members
		party := deps.World.Parties.GetParty(player.CharID)
		if party == nil {
			return
		}
		msg := fmt.Sprintf("((%s)) %s", player.Name, text)
		for _, memberID := range party.Members {
			member := deps.World.GetByCharID(memberID)
			if member != nil && listens(member, player, member.ChannelsOff.Party) {
				sendGlobalChat(member.Session, ChatParty, msg)
			}
		}
		deps.logChat(player, ChatParty, "", text)

	case ChatBuddy:
		party := deps.World.ChatParties.GetParty(player.CharID)
		if party == nil {
			return
		}
		msg := fmt.Sprintf("(%s) %s", player.Name, text)
		for _, memberID := range party.Members {
			if member := deps.World.GetByCharID(memberID); member != nil && !IsExcluded(member, player.Name) {
				sendBuddyChat(member.Session, speakerID(player), msg)
			}
		}
		deps.logChat(player, ChatBuddy, "", text)

	case ChatAlliance:
		// 聯盟聊天：發送給聯盟中所有血盟的線上成員
		handleAllianceChat(sess, player, text, deps)

	default:
		deps.Log.Debug("unhandled chat type", zap.Uint8("type", chatType))
	}
}

// hearsOfficerChat 判斷能不能使用與收聽聯合血盟的幹部頻道。
func hearsOfficerChat(rank int16) bool {
	return rank != world.ClanRankPrince && world.IsClanOfficer(rank)
}

// sendToClan 把訊息送給同血盟的線上成員；accept 不是 nil 時只送給符合的人。
// 沒有血盟時不送並回傳 false。
func sendToClan(player *world.PlayerInfo, msg string, chatType byte, deps *Deps, accept func(*world.PlayerInfo) bool) bool {
	clan := deps.World.Clans.GetClan(player.ClanID)
	if clan == nil {
		return false
	}
	for charID := range clan.Members {
		member := deps.World.GetByCharID(charID)
		if member != nil && (accept == nil || accept(member)) {
			sendGlobalChat(member.Session, chatType, msg)
		}
	}
	return true
}

// HandleSay processes C_SAY (opcode 136).
// Java maps both C_SAY(136) and C_CHAT(40) to the same handler (C_Chat).
// Packet format is identical: [chatType:1byte][text:string].
func HandleSay(sess *net.Session, r *packet.Reader, deps *Deps) {
	// Same format as C_CHAT — read chatType first, then text
	HandleChat(sess, r, deps)
}

// HandleWhisper processes C_TELL (opcode 184) — private whisper.
func HandleWhisper(sess *net.Session, r *packet.Reader, deps *Deps) {
	targetName := r.ReadS()
	text := r.ReadS()

	if targetName == "" || text == "" {
		return
	}

	player := deps.World.GetBySession(sess.ID)
	if player == nil {
		return
	}

	if refuseBanned(sess, player) || refuseLowLevel(sess, player, deps.Config.Gameplay.WhisperMinLevel, 404) {
		return
	}

	target := deps.World.GetByName(targetName)
	if target == nil {
		sendServerMessageArgs(sess, 73, targetName) // %0 不在線上。
		return
	}

	// Exclude check: target has blocked sender
	if IsExcluded(target, player.Name) {
		SendServerMessageStr(sess, 117, target.Name) // "%0 斷絕你的密語。"
		return
	}

	if target.ChannelsOff.Whisper {
		SendServerMessageStr(sess, 205, target.Name) // %0 目前關閉悄悄話。
		return
	}

	// Send to receiver: S_TELL (opcode 67)
	sendWhisperReceive(target.Session, player.Name, text)

	// Send confirmation to sender: S_MESSAGE (opcode 243) type 9
	outMsg := fmt.Sprintf("-> (%s) %s", targetName, text)
	sendGlobalChat(sess, 9, outMsg)
	deps.logChat(player, ChatWhisper, target.Name, text)
}

// --- Chat packet builders ---

// sendNormalChat sends S_SAY (opcode 81) type 0 — normal chat.
func sendNormalChat(sess *net.Session, senderID int32, msg string) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_SAY)
	w.WriteC(ChatNormal)
	w.WriteD(senderID)
	w.WriteS(msg)
	sess.Send(w.Bytes())
}

// sendBuddyChat 送出聊天組隊的發言（Java: S_ChatPacket type 14）。
func sendBuddyChat(sess *net.Session, senderID int32, msg string) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_SAY)
	w.WriteC(ChatBuddy)
	w.WriteD(senderID)
	w.WriteS(msg)
	sess.Send(w.Bytes())
}

// SendNormalChat 發送 S_ServerMessage(String) 相同格式的 normal chat 文字。
func SendNormalChat(sess *net.Session, senderID int32, msg string) {
	sendNormalChat(sess, senderID, msg)
}

// sendShoutChat sends S_SAY (opcode 81) type 2 — shout.
func sendShoutChat(sess *net.Session, senderID int32, msg string, x, y int32) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_SAY)
	w.WriteC(ChatShout)
	w.WriteD(senderID)
	w.WriteS(msg)
	w.WriteH(uint16(x))
	w.WriteH(uint16(y))
	sess.Send(w.Bytes())
}

// sendGlobalChat sends S_MESSAGE (opcode 243) — global/clan/trade/whisper-confirm.
func sendGlobalChat(sess *net.Session, chatType byte, msg string) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_MESSAGE)
	w.WriteC(chatType)
	w.WriteS(msg)
	sess.Send(w.Bytes())
}

// SendGlobalChat 匯出 sendGlobalChat — 供 system 套件發送全域聊天訊息。
func SendGlobalChat(sess *net.Session, chatType byte, msg string) {
	sendGlobalChat(sess, chatType, msg)
}

// sendWhisperReceive sends S_TELL (opcode 67) — incoming whisper.
func sendWhisperReceive(sess *net.Session, senderName, text string) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_TELL)
	w.WriteS(senderName)
	w.WriteS(text)
	sess.Send(w.Bytes())
}

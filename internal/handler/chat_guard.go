package handler

import (
	"strconv"
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const (
	chatBanIcon       = 36   // 禁言圖示（Java: S_SkillIconGFX 36）
	maxChatBanMinutes = 1000 // 圖示的秒數欄位只有 16 位元

	floodWindow  = 2 * time.Second
	floodLines   = 4 // 時間內說到第幾句算洗頻
	floodMinutes = 2 // 洗頻禁言多久

	msgChatBanned    = 242 // 你從現在被禁止閒談。
	msgFloodBan      = 153 // 因洗畫面的關係，2分鐘之內無法聊天。
	msgBannedByGM    = 286 // 因你不正當的行為而 %0分鐘之內無法交談。
	msgChatAllowed   = 288 // 你現在已經可以交談了。
	msgWorldChatShut = 510 // 管理者有非常重要的事項公告，請見諒。
)

// banChat 讓玩家在 minutes 分鐘內不能說話；和其他狀態一起存檔，重新登入後繼續計算。
func banChat(p *world.PlayerInfo, minutes int) {
	seconds := minutes * 60
	p.AddBuff(&world.ActiveBuff{SkillID: SkillStatusChatBan, TicksLeft: seconds * 5})
	sendIconGfx(p.Session, chatBanIcon, uint16(seconds))
}

// SendChatAllowed 在禁言結束時通知玩家。
func SendChatAllowed(sess *net.Session) { SendServerMessage(sess, msgChatAllowed) }

// refuseBanned 在玩家被禁言時送出訊息並回傳 true。
func refuseBanned(sess *net.Session, player *world.PlayerInfo) bool {
	if !player.HasBuff(SkillStatusChatBan) {
		return false
	}
	SendServerMessage(sess, msgChatBanned)
	return true
}

// refuseWorldClosed 在 GM 關閉全體聊天時送出訊息並回傳 true；GM 不受限制。
func refuseWorldClosed(sess *net.Session, player *world.PlayerInfo, deps *Deps) bool {
	if !deps.World.WorldChatOff || player.AccessLevel >= gmAccessLevel {
		return false
	}
	SendServerMessage(sess, msgWorldChatShut)
	return true
}

// checkFlood 計算發言次數，短時間內說太多句就禁言（Java: L1PcInstance.checkChatInterval）。
func checkFlood(sess *net.Session, player *world.PlayerInfo, now time.Time) {
	if player.AccessLevel >= gmAccessLevel {
		return
	}
	if player.ChatLines == 0 {
		player.ChatLines, player.ChatSince = 1, now
		return
	}
	if now.Sub(player.ChatSince) > floodWindow {
		player.ChatLines = 0 // 與 l1j-tw 相同：這一句不算，下一句重新開始
		return
	}
	if player.ChatLines++; player.ChatLines < floodLines {
		return
	}
	player.ChatLines = 0
	banChat(player, floodMinutes)
	SendServerMessage(sess, msgFloodBan)
}

// logChat 記錄已經送出的發言；target 是密語的對象。
func (d *Deps) logChat(player *world.PlayerInfo, channel byte, target, text string) {
	if d.ChatLog == nil {
		return
	}
	d.ChatLog.Record(persist.ChatLogRow{
		At: time.Now(), Account: player.Session.AccountName, CharID: player.CharID, CharName: player.Name, ClanName: player.ClanName,
		Channel: int16(channel), Target: target, MapID: int32(player.MapID), X: player.X, Y: player.Y, Text: text,
	})
}

// gmChatBan 讓線上玩家不能說話；0 分鐘代表解除（Java: L1ChatNG）。
func gmChatBan(sess *net.Session, gm *world.PlayerInfo, args []string, deps *Deps) {
	minutes := -1
	if len(args) == 2 {
		if n, err := strconv.Atoi(args[1]); err == nil {
			minutes = n
		}
	}
	if minutes < 0 || minutes > maxChatBanMinutes {
		gmMsgf(sess, "\\f3用法: .chatng <玩家名> <分鐘 1~%d>  (0=解除)", maxChatBanMinutes)
		return
	}
	target := deps.World.GetByName(args[0])
	switch {
	case target == nil:
		gmMsgf(sess, "\\f3找不到玩家: %s", args[0])
		return
	case target.AccessLevel >= gmAccessLevel:
		gmMsg(sess, "\\f3不能對 GM 使用")
		return
	}
	deps.Log.Info("GM 禁言", zap.String("gm", gm.Name), zap.String("player", target.Name), zap.Int("minutes", minutes))
	if minutes == 0 {
		if target.RemoveBuff(SkillStatusChatBan) == nil {
			gmMsgf(sess, "%s 沒有被禁言", target.Name)
			return
		}
		sendIconGfx(target.Session, chatBanIcon, 0)
		SendChatAllowed(target.Session)
		gmMsgf(sess, "已解除 %s 的禁言", target.Name)
		return
	}
	banChat(target, minutes)
	sendServerMessageArgs(target.Session, msgBannedByGM, strconv.Itoa(minutes))
	gmMsgf(sess, "已禁言 %s %d 分鐘", target.Name, minutes)
}

// gmWorldChat 開關全體聊天（世界與交易頻道）；沒有參數時顯示目前狀態（Java: L1Chat）。
func gmWorldChat(sess *net.Session, gm *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) == 1 && (args[0] == "on" || args[0] == "off") {
		deps.World.WorldChatOff = args[0] == "off"
		deps.Log.Info("GM 切換全體聊天", zap.String("gm", gm.Name), zap.Bool("open", !deps.World.WorldChatOff))
	} else if len(args) > 0 {
		gmMsg(sess, "\\f3用法: .chat on|off")
		return
	}
	state := "開啟"
	if deps.World.WorldChatOff {
		state = "關閉"
	}
	gmMsgf(sess, "全體聊天（世界與交易頻道）目前%s。用 .chat on|off 切換", state)
}

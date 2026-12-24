package handler

import (
	"strconv"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// HandleChatSwitch 處理聊天頻道的開關（Java C_LoginToServerOK）：[C 頻道][C 開關]。
func HandleChatSwitch(sess *net.Session, r *packet.Reader, deps *Deps) {
	player := deps.World.GetBySession(sess.ID)
	if player == nil {
		return
	}
	channel, value := r.ReadC(), r.ReadC()
	off := &player.ChannelsOff
	switch channel {
	case 255:
		// 全體與密語一起設定：位元 0 是全體、位元 2 是密語；其餘位元固定是 0x5a，0x20 有沒有都可以
		if value&^0x25 == 0x5a {
			off.World, off.Whisper = value&1 == 0, value&4 == 0
		}
	case 0:
		off.World = value == 0
	case 2:
		off.Whisper = value == 0
	case 6:
		off.Trade = value == 0
	case 9:
		off.Clan = value == 1 // 血盟頻道的值和其他頻道相反
	case 10:
		off.Party = value == 0
	}
}

// listens 判斷 listener 收不收得到 speaker 在頻道上說的話；off 是 listener 有沒有關掉這個頻道。
// 自己說的話一定看得到，GM 說的話不受頻道開關影響。
func listens(listener, speaker *world.PlayerInfo, off bool) bool {
	if off && listener != speaker && speaker.AccessLevel < 200 {
		return false
	}
	return !IsExcluded(listener, speaker.Name)
}

// refuseLowLevel 在玩家等級不足時送出訊息並回傳 true；GM 不受限制。
func refuseLowLevel(sess *net.Session, player *world.PlayerInfo, minLevel int, msg uint16) bool {
	if int(player.Level) >= minLevel || player.AccessLevel >= 200 {
		return false
	}
	sendServerMessageArgs(sess, msg, strconv.Itoa(minLevel))
	return true
}
